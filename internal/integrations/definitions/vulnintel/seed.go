package vulnintel

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/v2/pkg/objects"
)

// osvEcosystemArchive is the archive of every record of one ecosystem
const osvEcosystemArchive = "all.zip"

// seedFirstEcosystems are seeded in this order before the rest, which follow alphabetically
var seedFirstEcosystems = []string{"Go", "PyPI", "npm", "Linux", "Maven", "NuGet", "RubyGems", "crates.io", "Packagist", "Pub", "Hex", "GitHub Actions", "SwiftURL"}

// compareSeedOrder orders the seedFirstEcosystems first, then the rest alphabetically
func compareSeedOrder(a, b string) int {
	ai, bi := slices.Index(seedFirstEcosystems, a), slices.Index(seedFirstEcosystems, b)

	switch {
	case ai >= 0 && bi >= 0:
		return ai - bi
	case ai >= 0:
		return -1
	case bi >= 0:
		return 1
	default:
		return strings.Compare(a, b)
	}
}

// seed copies every ecosystem's records into the mirror, at most maxRecords records per cycle, then sets the delta
// position to the newest modified time when the seed started so changes made during the seed are applied after it
func (s *osvSyncer) seed(ctx context.Context) (int, error) {
	seed, started, err := s.mirror.seed(ctx)
	if err != nil {
		return 0, err
	}

	if !started {
		if seed, err = s.startSeed(ctx); err != nil {
			return 0, err
		}
	}

	written := 0

	for written < s.maxRecords {
		ecosystem, ok := seed.next()
		if !ok {
			logx.FromContext(ctx).Info().Int("ecosystems", len(seed.Ecosystems)).Msg("vulnintel: osv seed finished")

			return written, s.mirror.putMarker(ctx, seed.StartedAt)
		}

		count, cursor, finished, err := s.seedEcosystem(ctx, ecosystem, seed.Cursor, s.maxRecords-written)
		written += count
		seed.Cursor = cursor

		if finished {
			seed.Done = append(seed.Done, ecosystem)
			seed.Cursor = ""
		}

		if putErr := s.mirror.putSeed(ctx, seed); putErr != nil {
			return written, putErr
		}

		if err != nil {
			return written, err
		}
	}

	return written, nil
}

// startSeed records the newest modified time and every ecosystem in the modified index as the seed to run
func (s *osvSyncer) startSeed(ctx context.Context) (mirrorSeed, error) {
	seed := &mirrorSeed{}

	if err := s.scanIndex(ctx, seed.add); err != nil {
		return mirrorSeed{}, err
	}

	if seed.StartedAt.IsZero() {
		return mirrorSeed{}, fmt.Errorf("%w: empty modified index", ErrOSVBucketRequest)
	}

	slices.SortFunc(seed.Ecosystems, compareSeedOrder)

	logx.FromContext(ctx).Info().Int("ecosystems", len(seed.Ecosystems)).Time("started_at", seed.StartedAt).Msg("vulnintel: osv seed started")

	return *seed, s.mirror.putSeed(ctx, *seed)
}

// add records the newest modified time and the change's ecosystem, visiting the whole index
func (s *mirrorSeed) add(change osvChange) bool {
	if s.StartedAt.IsZero() {
		s.StartedAt = change.modified
	}

	if !slices.Contains(s.Ecosystems, change.ecosystem) {
		s.Ecosystems = append(s.Ecosystems, change.ecosystem)
	}

	return true
}

// seedEcosystem stores up to limit records of the ecosystem after the cursor in file name order, returning how many it
// stored, the new cursor, and whether the ecosystem is finished
// an invalid record is skipped, any other failure stops before the record so the next cycle retries it
func (s *osvSyncer) seedEcosystem(ctx context.Context, ecosystem, cursor string, limit int) (int, string, bool, error) {
	archive, size, err := s.downloadArchive(ctx, ecosystem)
	if err != nil {
		if errors.Is(err, ErrOSVObjectNotFound) {
			return 0, cursor, true, nil
		}

		return 0, cursor, false, err
	}

	defer objects.ReleaseSeeker(archive)

	reader, err := zip.NewReader(archive, size)
	if err != nil {
		logx.FromContext(ctx).Warn().Err(err).Str("ecosystem", ecosystem).Msg("vulnintel: skipping invalid osv archive")

		return 0, cursor, true, nil
	}

	files := reader.File
	slices.SortFunc(files, compareArchiveFiles)

	aliases := map[string][]string{}
	written := 0
	capped := false
	next := cursor

	for _, file := range files {
		if file.Name <= cursor || !strings.HasSuffix(file.Name, jsonSuffix) {
			continue
		}

		if capped = written >= limit; capped {
			break
		}

		var stored bool
		if stored, err = s.seedFile(ctx, file, aliases); err != nil {
			break
		}

		if stored {
			written++
		}

		next = file.Name
	}

	// keep the old cursor when the aliases fail to save, so the next cycle stores these records and their aliases again
	if aliasErr := s.mirror.addAliases(ctx, aliases); aliasErr != nil {
		return written, cursor, false, errors.Join(err, aliasErr)
	}

	return written, next, !capped && err == nil, err
}

// seedFile stores one archive record, false when the record is invalid and skipped
func (s *osvSyncer) seedFile(ctx context.Context, file *zip.File, aliases map[string][]string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}

	document, err := readArchiveFile(file)
	if err == nil {
		_, err = s.storeRecord(ctx, strings.TrimSuffix(file.Name, jsonSuffix), document, aliases)
	}

	if err == nil {
		return true, nil
	}

	if !errors.Is(err, ErrOSVRecordInvalid) {
		return false, err
	}

	logx.FromContext(ctx).Warn().Err(err).Str("file", file.Name).Msg("vulnintel: skipping invalid osv record")

	return false, nil
}

// downloadArchive buffers the ecosystem's archive for random access, since a zip is read from its end
// release it with objects.ReleaseSeeker
func (s *osvSyncer) downloadArchive(ctx context.Context, ecosystem string) (objects.ReadSeekerAt, int64, error) {
	resp, err := s.get(ctx, objectPath(ecosystem, osvEcosystemArchive))
	if err != nil {
		return nil, 0, err
	}

	defer resp.Body.Close()

	archive, size, err := objects.ReaderToReaderAt(resp.Body)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %s archive: %w", ErrOSVArchive, ecosystem, err)
	}

	return archive, size, nil
}

// compareArchiveFiles orders archive files by name
func compareArchiveFiles(a, b *zip.File) int {
	return strings.Compare(a.Name, b.Name)
}

// readArchiveFile reads one record from an ecosystem archive
func readArchiveFile(file *zip.File) ([]byte, error) {
	body, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrOSVRecordInvalid, file.Name, err)
	}

	defer body.Close()

	document, err := io.ReadAll(io.LimitReader(body, maxRecordBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrOSVRecordInvalid, file.Name, err)
	}

	if len(document) > maxRecordBytes {
		return nil, fmt.Errorf("%w: %s exceeds %d bytes", ErrOSVRecordInvalid, file.Name, maxRecordBytes)
	}

	return document, nil
}
