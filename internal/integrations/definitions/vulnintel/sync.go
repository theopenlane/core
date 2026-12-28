package vulnintel

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/httpsling/httpclient"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/jsonx"

	"github.com/theopenlane/core/v2/pkg/urlx"
)

const (
	// osvBucketURL is the public HTTPS root of the OSV data bucket
	osvBucketURL = "https://storage.googleapis.com/osv-vulnerabilities/"
	// osvModifiedIndex lists every record as modified time and path, newest first
	osvModifiedIndex = "modified_id.csv"
	// defaultMaxRecords caps the records one sync cycle writes, the rest are picked up by the next cycle
	defaultMaxRecords = 5000
	// maxRecordBytes bounds one OSV record read from the bucket
	maxRecordBytes = 4 << 20
)

// skippedEcosystems are the OSV ecosystems the mirror leaves out, whose data is licensed
var skippedEcosystems = []string{"Chainguard", "Wolfi"}

// osvChange is one row of the OSV modified index
type osvChange struct {
	// modified is when OSV last modified the record
	modified time.Time
	// ecosystem is the bucket directory holding the record
	ecosystem string
	// id is the OSV id of the record
	id string
}

// osvRecordHeader is the part of an OSV record the mirror indexes
type osvRecordHeader struct {
	// ID is the OSV id
	ID string `json:"id"`
	// Aliases are the other ids of the record, such as CVE ids
	Aliases []string `json:"aliases"`
}

// osvSyncer seeds the mirror with every OSV record once, then applies the records OSV modified since the last cycle
type osvSyncer struct {
	// mirror holds the mirrored records and the sync position
	mirror osvMirror
	// requester requests the OSV bucket, bounded by the operation context
	requester *httpsling.Requester
	// baseURL is the OSV bucket root, overridden in tests
	baseURL string
	// maxRecords caps the records one cycle writes
	maxRecords int
}

// newOSVSyncer returns a syncer reading the public OSV bucket, with opts applied to its requester
func newOSVSyncer(mirror osvMirror, maxRecords int, opts ...httpsling.Option) (*osvSyncer, error) {
	if maxRecords <= 0 {
		maxRecords = defaultMaxRecords
	}

	// archive downloads outlast any fixed timeout, so only the operation context bounds them
	client, err := urlx.NewHTTPClient(httpclient.Timeout(0))
	if err != nil {
		return nil, err
	}

	requester, err := urlx.NewRequester(append([]httpsling.Option{httpsling.WithDoer(client)}, opts...)...)
	if err != nil {
		return nil, err
	}

	return &osvSyncer{
		mirror:     mirror,
		requester:  requester,
		baseURL:    osvBucketURL,
		maxRecords: maxRecords,
	}, nil
}

// run runs one sync cycle, seeding until the seed finishes and applying the modified index after, and returns the
// records it wrote
func (s *osvSyncer) run(ctx context.Context) (int, error) {
	since, synced, err := s.mirror.marker(ctx)
	if err != nil {
		return 0, err
	}

	if !synced {
		return s.seed(ctx)
	}

	return s.applyChanges(ctx, since)
}

// applyChanges applies the records OSV modified after the position, oldest first, moving the position past each fully
// applied modified time so a failed or capped cycle resumes where it stopped
func (s *osvSyncer) applyChanges(ctx context.Context, since time.Time) (int, error) {
	changes, err := s.changesSince(ctx, since)
	if err != nil {
		return 0, err
	}

	// the index is newest first, apply oldest first so the position only moves past applied changes
	slices.Reverse(changes)

	changes = capChanges(changes, s.maxRecords)

	written := 0
	position := since

	for i, change := range changes {
		updated, err := s.refresh(ctx, change)
		if err != nil {
			if !errors.Is(err, ErrOSVRecordInvalid) {
				logx.FromContext(ctx).Warn().Err(err).Str("id", change.id).Msg("vulnintel: osv sync stopped, the next cycle resumes here")

				break
			}

			logx.FromContext(ctx).Warn().Err(err).Str("id", change.id).Msg("vulnintel: skipping invalid osv record")
		}

		if updated {
			written++
		}

		if i == len(changes)-1 || changes[i+1].modified.After(change.modified) {
			position = change.modified
		}
	}

	if position.After(since) {
		if err := s.mirror.putMarker(ctx, position); err != nil {
			return written, err
		}
	}

	return written, nil
}

// capChanges keeps the first limit changes, extended to the end of the last kept modified time so the position can
// always move past it
func capChanges(changes []osvChange, limit int) []osvChange {
	if len(changes) <= limit {
		return changes
	}

	end := limit
	for end < len(changes) && changes[end].modified.Equal(changes[limit-1].modified) {
		end++
	}

	return changes[:end]
}

// changesSince reads the OSV modified index down to the position, returning the changes after it
func (s *osvSyncer) changesSince(ctx context.Context, since time.Time) ([]osvChange, error) {
	collector := &changeCollector{since: since}

	err := s.scanIndex(ctx, collector.visit)

	return collector.changes, err
}

// changeCollector collects the modified index rows after a position
type changeCollector struct {
	// since is the position to collect down to
	since time.Time
	// changes are the rows collected, newest first
	changes []osvChange
}

// visit collects the change, false once the index reaches rows at or before the position
func (c *changeCollector) visit(change osvChange) bool {
	if !change.modified.After(c.since) {
		return false
	}

	c.changes = append(c.changes, change)

	return true
}

// scanIndex calls visit for each mirrored row of the OSV modified index, newest first, until visit returns false
func (s *osvSyncer) scanIndex(ctx context.Context, visit func(osvChange) bool) error {
	resp, err := s.get(ctx, osvModifiedIndex)
	if err != nil {
		return err
	}

	defer resp.Body.Close()

	scanner := bufio.NewScanner(resp.Body)

	for scanner.Scan() {
		change, ok := parseOSVChange(scanner.Text())
		if !ok || slices.Contains(skippedEcosystems, change.ecosystem) {
			continue
		}

		if !visit(change) {
			return nil
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("%w: %w", ErrOSVBucketRequest, err)
	}

	return nil
}

// refresh stores OSV's current record for the change, false when OSV no longer has it
func (s *osvSyncer) refresh(ctx context.Context, change osvChange) (bool, error) {
	resp, err := s.get(ctx, objectPath(change.ecosystem, change.id+jsonSuffix))
	if err != nil {
		if errors.Is(err, ErrOSVObjectNotFound) {
			return false, nil
		}

		return false, err
	}

	defer resp.Body.Close()

	document, err := urlx.ReadBody(resp, urlx.MaxSizeValidator(maxRecordBytes))
	if err != nil {
		if errors.Is(err, urlx.ErrSizeLimitExceeded) {
			return false, fmt.Errorf("%w: %s: %w", ErrOSVRecordInvalid, change.id, err)
		}

		return false, fmt.Errorf("%w: %s: %w", ErrOSVBucketRequest, change.id, err)
	}

	aliases := map[string][]string{}

	if _, err := s.storeRecord(ctx, change.id, document, aliases); err != nil {
		return false, err
	}

	return true, s.mirror.addAliases(ctx, aliases)
}

// storeRecord validates an OSV record, stores it under its OSV id and collects its aliases, returning the id
func (s *osvSyncer) storeRecord(ctx context.Context, fallbackID string, document []byte, aliases map[string][]string) (string, error) {
	header, err := jsonx.Decode[osvRecordHeader](document)
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrOSVRecordInvalid, fallbackID, err)
	}

	if header.ID == "" {
		header.ID = fallbackID
	}

	id, ok := advisoryID(header.ID)
	if !ok {
		return "", fmt.Errorf("%w: invalid id %q", ErrOSVRecordInvalid, header.ID)
	}

	if err := s.mirror.putRecord(ctx, id, document); err != nil {
		return "", err
	}

	aliasesOf(id, header.Aliases, aliases)

	return id, nil
}

// get requests one object from the OSV bucket
func (s *osvSyncer) get(ctx context.Context, path string) (*http.Response, error) {
	resp, err := s.requester.SendWithContext(ctx, httpsling.Get(), httpsling.URL(s.baseURL+path))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOSVBucketRequest, err)
	}

	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}

	resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s", ErrOSVObjectNotFound, path)
	}

	return nil, fmt.Errorf("%w: %s returned %d", ErrOSVBucketRequest, path, resp.StatusCode)
}

// objectPath returns the bucket path of an object in an ecosystem directory
func objectPath(ecosystem, name string) string {
	return url.PathEscape(ecosystem) + "/" + url.PathEscape(name)
}

// parseOSVChange parses one modified index row such as 2024-08-15T00:00:00Z,PyPI/PYSEC-2021-123
func parseOSVChange(line string) (osvChange, bool) {
	rawModified, path, ok := strings.Cut(strings.TrimSpace(line), ",")
	if !ok {
		return osvChange{}, false
	}

	modified, err := time.Parse(time.RFC3339, rawModified)
	if err != nil {
		return osvChange{}, false
	}

	ecosystem, rawID, ok := strings.Cut(path, "/")
	if !ok || ecosystem == "" || ecosystem == "." || ecosystem == ".." {
		return osvChange{}, false
	}

	id, ok := advisoryID(rawID)
	if !ok {
		return osvChange{}, false
	}

	return osvChange{modified: modified, ecosystem: ecosystem, id: id}, true
}
