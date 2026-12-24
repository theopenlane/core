package vulnintel

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/theopenlane/httpsling"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

type mirrorTestStore struct {
	documents map[string]json.RawMessage
}

func newMirrorTestStore() *mirrorTestStore {
	return &mirrorTestStore{documents: map[string]json.RawMessage{}}
}

func (s *mirrorTestStore) Read(_ context.Context, key string) (json.RawMessage, bool, error) {
	document, ok := s.documents[key]

	return document, ok, nil
}

func (s *mirrorTestStore) Write(_ context.Context, key string, document any) error {
	raw, err := json.Marshal(document)
	if err != nil {
		return err
	}

	s.documents[key] = raw

	return nil
}

type osvBucket struct {
	index    []string
	objects  map[string][]byte
	failing  map[string]bool
	requests []string
}

func (b *osvBucket) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	b.requests = append(b.requests, path)

	switch {
	case path == osvModifiedIndex:
		_, _ = w.Write([]byte(strings.Join(b.index, "\n") + "\n"))
	case b.failing[path]:
		w.WriteHeader(http.StatusInternalServerError)
	case b.objects[path] != nil:
		_, _ = w.Write(b.objects[path])
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (b *osvBucket) server(t *testing.T) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(b)
	t.Cleanup(server.Close)

	return server
}

func testArchive(t *testing.T, records map[string]string) []byte {
	t.Helper()

	var buf bytes.Buffer

	writer := zip.NewWriter(&buf)

	for name, record := range records {
		file, err := writer.Create(name)
		assert.NilError(t, err)

		_, err = file.Write([]byte(record))
		assert.NilError(t, err)
	}

	assert.NilError(t, writer.Close())

	return buf.Bytes()
}

func testSyncer(t *testing.T, bucket *osvBucket, store *mirrorTestStore, maxRecords int) *osvSyncer {
	t.Helper()

	server := bucket.server(t)
	syncer, err := newOSVSyncer(osvMirror{store: store}, maxRecords, httpsling.WithDoer(server.Client()))
	assert.NilError(t, err)

	syncer.baseURL = server.URL + "/"

	return syncer
}

func TestOSVSyncSeedsEveryEcosystemAcrossCycles(t *testing.T) {
	ctx := context.Background()
	store := newMirrorTestStore()
	mirror := osvMirror{store: store}

	bucket := &osvBucket{
		index: []string{
			"2026-12-03T00:00:00Z,npm/GHSA-b",
			"2026-12-02T00:00:00Z,PyPI/PYSEC-1",
			"2026-12-01T00:00:00Z,Wolfi/CGA-1",
			"2026-11-30T00:00:00Z,npm/GHSA-a",
		},
		objects: map[string][]byte{
			"npm/all.zip": testArchive(t, map[string]string{
				"GHSA-a.json": `{"id":"GHSA-a","aliases":["CVE-2026-1"]}`,
				"GHSA-b.json": `{"id":"GHSA-b","aliases":["CVE-2026-2"]}`,
			}),
			"PyPI/all.zip": testArchive(t, map[string]string{
				"PYSEC-1.json": `{"id":"PYSEC-1","aliases":["CVE-2026-1"]}`,
				"PYSEC-2.json": `{"id":"PYSEC-2"}`,
			}),
		},
	}

	syncer := testSyncer(t, bucket, store, 3)

	written, err := syncer.run(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(3, written))

	_, synced, err := mirror.marker(ctx)
	assert.NilError(t, err)
	assert.Check(t, !synced, "the seed is not finished")

	seed, _, err := mirror.seed(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.DeepEqual([]string{"PyPI", "npm"}, seed.Ecosystems), "Wolfi is skipped")
	assert.Check(t, is.DeepEqual([]string{"PyPI"}, seed.Done))

	_, err = syncer.run(ctx)
	assert.NilError(t, err)

	marker, synced, err := mirror.marker(ctx)
	assert.NilError(t, err)
	assert.Check(t, synced)
	assert.Check(t, is.Equal(time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), marker))

	for _, id := range []string{"GHSA-a", "GHSA-b", "PYSEC-1", "PYSEC-2"} {
		_, found, err := mirror.recordDocument(ctx, id)
		assert.NilError(t, err)
		assert.Check(t, found, id)
	}

	var alias mirrorAlias
	assert.NilError(t, json.Unmarshal(store.documents[mirrorAliasesPrefix+"CVE-2026-1.json"], &alias))
	assert.Check(t, is.Len(alias.IDs, 2))

	document, found, err := mirror.recordDocument(ctx, "CVE-2026-1")
	assert.NilError(t, err)
	assert.Check(t, found)
	assert.Check(t, strings.Contains(string(document), alias.IDs[0]))

	for _, path := range bucket.requests {
		assert.Check(t, !strings.HasPrefix(path, "Wolfi/"), path)
	}
}

func TestOSVSyncAppliesChangesSinceMarker(t *testing.T) {
	ctx := context.Background()
	store := newMirrorTestStore()
	mirror := osvMirror{store: store}

	assert.NilError(t, mirror.putMarker(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)))

	bucket := &osvBucket{
		index: []string{
			"2026-12-04T00:00:00Z,npm/GHSA-new",
			"2026-12-03T00:00:00Z,npm/GHSA-gone",
			"2026-12-02T00:00:00Z,Chainguard/CGA-1",
			"2026-12-01T00:00:00Z,npm/GHSA-at-marker",
			"2026-11-30T00:00:00Z,npm/GHSA-before-marker",
		},
		objects: map[string][]byte{
			"npm/GHSA-new.json":       []byte(`{"id":"GHSA-new","aliases":["CVE-2026-9"]}`),
			"npm/GHSA-at-marker.json": []byte(`{"id":"GHSA-at-marker"}`),
		},
	}

	written, err := testSyncer(t, bucket, store, 0).run(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(1, written))

	assert.Check(t, is.DeepEqual([]string{osvModifiedIndex, "npm/GHSA-gone.json", "npm/GHSA-new.json"}, bucket.requests))

	_, found, err := mirror.recordDocument(ctx, "CVE-2026-9")
	assert.NilError(t, err)
	assert.Check(t, found, "the new record is reachable through its alias")

	marker, _, err := mirror.marker(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC), marker))
}

func TestOSVSyncStopsAtFailureAndResumes(t *testing.T) {
	ctx := context.Background()
	store := newMirrorTestStore()
	mirror := osvMirror{store: store}
	since := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	assert.NilError(t, mirror.putMarker(ctx, since))

	bucket := &osvBucket{
		index: []string{
			"2026-12-03T00:00:00Z,npm/GHSA-b",
			"2026-12-02T00:00:00Z,npm/GHSA-a",
		},
		objects: map[string][]byte{"npm/GHSA-b.json": []byte(`{"id":"GHSA-b"}`)},
		failing: map[string]bool{"npm/GHSA-a.json": true},
	}

	written, err := testSyncer(t, bucket, store, 0).run(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(0, written))

	marker, _, err := mirror.marker(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(since, marker), "the position stays before the failed change")
}

func TestOSVSyncCapsChangesPerCycle(t *testing.T) {
	ctx := context.Background()
	store := newMirrorTestStore()
	mirror := osvMirror{store: store}

	assert.NilError(t, mirror.putMarker(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)))

	bucket := &osvBucket{
		index: []string{
			"2026-12-04T00:00:00Z,npm/GHSA-c",
			"2026-12-03T00:00:00Z,npm/GHSA-b",
			"2026-12-02T00:00:00Z,npm/GHSA-a",
		},
		objects: map[string][]byte{
			"npm/GHSA-a.json": []byte(`{"id":"GHSA-a"}`),
			"npm/GHSA-b.json": []byte(`{"id":"GHSA-b"}`),
			"npm/GHSA-c.json": []byte(`{"id":"GHSA-c"}`),
		},
	}

	written, err := testSyncer(t, bucket, store, 2).run(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(2, written))

	marker, _, err := mirror.marker(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), marker))
}

func TestOSVSyncSkipsInvalidRecord(t *testing.T) {
	ctx := context.Background()
	store := newMirrorTestStore()
	mirror := osvMirror{store: store}

	assert.NilError(t, mirror.putMarker(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)))

	bucket := &osvBucket{
		index: []string{
			"2026-12-03T00:00:00Z,npm/GHSA-b",
			"2026-12-02T00:00:00Z,npm/GHSA-bad",
		},
		objects: map[string][]byte{
			"npm/GHSA-bad.json": []byte(`not json`),
			"npm/GHSA-b.json":   []byte(`{"id":"GHSA-b"}`),
		},
	}

	written, err := testSyncer(t, bucket, store, 0).run(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(1, written))

	marker, _, err := mirror.marker(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), marker))
}

func TestOSVSyncCapKeepsModifiedTimeTogether(t *testing.T) {
	ctx := context.Background()
	store := newMirrorTestStore()
	mirror := osvMirror{store: store}

	assert.NilError(t, mirror.putMarker(ctx, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)))

	bucket := &osvBucket{
		index: []string{
			"2026-12-03T00:00:00Z,npm/GHSA-d",
			"2026-12-02T00:00:00Z,npm/GHSA-c",
			"2026-12-02T00:00:00Z,npm/GHSA-b",
			"2026-12-02T00:00:00Z,npm/GHSA-a",
		},
		objects: map[string][]byte{
			"npm/GHSA-a.json": []byte(`{"id":"GHSA-a"}`),
			"npm/GHSA-b.json": []byte(`{"id":"GHSA-b"}`),
			"npm/GHSA-c.json": []byte(`{"id":"GHSA-c"}`),
			"npm/GHSA-d.json": []byte(`{"id":"GHSA-d"}`),
		},
	}

	written, err := testSyncer(t, bucket, store, 2).run(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(3, written))

	marker, _, err := mirror.marker(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC), marker))

	written, err = testSyncer(t, bucket, store, 2).run(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(1, written))

	marker, _, err = mirror.marker(ctx)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), marker))
}

func TestMirrorAliasSkipsMissingRecord(t *testing.T) {
	ctx := context.Background()
	store := newMirrorTestStore()
	mirror := osvMirror{store: store}

	assert.NilError(t, mirror.addAliases(ctx, map[string][]string{"CVE-2026-1": {"ALSA-2026:1", "GHSA-a"}}))
	assert.NilError(t, mirror.putRecord(ctx, "GHSA-a", []byte(`{"id":"GHSA-a"}`)))

	document, found, err := mirror.recordDocument(ctx, "CVE-2026-1")
	assert.NilError(t, err)
	assert.Check(t, found)
	assert.Check(t, strings.Contains(string(document), "GHSA-a"))
}

func TestParseOSVChange(t *testing.T) {
	change, ok := parseOSVChange("2024-08-15T00:00:00Z,PyPI/PYSEC-2021-123")
	assert.Check(t, ok)
	assert.Check(t, is.Equal("PyPI", change.ecosystem))
	assert.Check(t, is.Equal("PYSEC-2021-123", change.id))
	assert.Check(t, is.Equal(time.Date(2024, 8, 15, 0, 0, 0, 0, time.UTC), change.modified))

	for _, line := range []string{"", "not a row", "2024-08-15T00:00:00Z,PYSEC-2021-123", "bad,PyPI/PYSEC-1", "2024-08-15T00:00:00Z,PyPI/../x"} {
		_, ok := parseOSVChange(line)
		assert.Check(t, !ok, line)
	}
}
