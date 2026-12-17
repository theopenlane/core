package vulnintel

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/theopenlane/logx"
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

// seed copies every ecosystem's records into the mirror, at most maxPerRun records per cycle, then sets the delta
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

	for written < s.maxPerRun {
		ecosystem, ok := seed.next()
		if !ok {
			logx.FromContext(ctx).Info().Int("ecosystems", len(seed.Ecosystems)).Msg("vulnintel: osv seed finished")

			return written, s.mirror.putMarker(ctx, seed.StartedAt)
		}

		count, cursor, finished, err := s.seedEcosystem(ctx, ecosystem, seed.Cursor, s.maxPerRun-written)
		written += count

		if finished {
			seed.Done = append(seed.Done, ecosystem)
			seed.Cursor = ""
		} else {
			seed.Cursor = cursor
		}

		if putErr := s.mirror.putSeed(ctx, seed); putErr != nil {
			return written, putErr
		}

		if err != nil {
			return written, err
		}

		if !finished {
			break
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
	archive, err := s.downloadArchive(ctx, ecosystem)
	if err != nil {
		if errors.Is(err, ErrOSVObjectNotFound) {
			return 0, cursor, true, nil
		}

		return 0, cursor, false, err
	}

	defer os.Remove(archive)

	reader, err := zip.OpenReader(archive)
	if err != nil {
		return 0, cursor, false, fmt.Errorf("%w: %s archive: %w", ErrOSVRecordInvalid, ecosystem, err)
	}

	defer reader.Close()

	files := reader.File
	slices.SortFunc(files, compareArchiveFiles)

	aliases := map[string][]string{}
	written := 0

	for _, file := range files {
		if file.Name <= cursor || !strings.HasSuffix(file.Name, jsonSuffix) {
			continue
		}

		if written >= limit {
			return written, cursor, false, s.mirror.addAliases(ctx, aliases)
		}

		if err := ctx.Err(); err != nil {
			return written, cursor, false, errors.Join(err, s.mirror.addAliases(ctx, aliases))
		}

		stored, err := s.seedFile(ctx, file, aliases)
		if err != nil {
			return written, cursor, false, errors.Join(err, s.mirror.addAliases(ctx, aliases))
		}

		if stored {
			written++
		}

		cursor = file.Name
	}

	return written, cursor, true, s.mirror.addAliases(ctx, aliases)
}

// seedFile stores one archive record, false when the record is invalid and skipped
func (s *osvSyncer) seedFile(ctx context.Context, file *zip.File, aliases map[string][]string) (bool, error) {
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

// downloadArchive saves the ecosystem's archive to a temporary file, since a zip is read from its end
func (s *osvSyncer) downloadArchive(ctx context.Context, ecosystem string) (string, error) {
	body, err := s.get(ctx, ecosystem+"/"+osvEcosystemArchive)
	if err != nil {
		return "", err
	}

	defer body.Close()

	file, err := os.CreateTemp("", "osv-*.zip")
	if err != nil {
		return "", fmt.Errorf("%w: %s archive: %w", ErrOSVArchive, ecosystem, err)
	}

	if _, err := io.Copy(file, body); err != nil {
		file.Close()
		os.Remove(file.Name())

		return "", fmt.Errorf("%w: %s archive: %w", ErrOSVBucketRequest, ecosystem, err)
	}

	if err := file.Close(); err != nil {
		os.Remove(file.Name())

		return "", fmt.Errorf("%w: %s archive: %w", ErrOSVArchive, ecosystem, err)
	}

	return file.Name(), nil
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

	return readRecord(body, file.Name, ErrOSVRecordInvalid)
}
