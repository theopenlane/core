package vulnintel

import (
	"context"
	"encoding/json"
	"slices"
	"time"
)

const (
	// mirrorPrefix is the bucket prefix of the OSV mirror
	mirrorPrefix = "vulnintel/osv/mirror/"
	// mirrorRecordsPrefix holds one full OSV record per OSV id, exactly as OSV publishes it
	mirrorRecordsPrefix = mirrorPrefix + "records/"
	// mirrorAliasesPrefix holds the OSV ids of the records listing an id, such as a CVE id, among their aliases
	mirrorAliasesPrefix = mirrorPrefix + "aliases/"
	// mirrorMarkerKey holds the newest OSV modified time the sync has applied, present once the seed finished
	mirrorMarkerKey = mirrorPrefix + "last_modified.json"
	// mirrorSeedKey holds the progress of the initial seed
	mirrorSeedKey = mirrorPrefix + "seed.json"
	// jsonSuffix ends every mirror object name
	jsonSuffix = ".json"
)

// mirrorAlias lists the OSV ids of the records an id is an alias of
type mirrorAlias struct {
	// IDs are the OSV ids, in the order they were added
	IDs []string `json:"ids"`
}

// mirrorMarker is the delta sync position
type mirrorMarker struct {
	// LastModified is the newest OSV modified time the sync has applied
	LastModified time.Time `json:"last_modified"`
}

// mirrorSeed is the progress of the initial seed, which copies every ecosystem's records before delta sync starts
type mirrorSeed struct {
	// StartedAt is the newest OSV modified time when the seed started, where delta sync begins once the seed finishes
	StartedAt time.Time `json:"started_at"`
	// Ecosystems are the bucket directories to seed
	Ecosystems []string `json:"ecosystems"`
	// Done are the ecosystems already seeded
	Done []string `json:"done,omitempty"`
	// Cursor is the last record file seeded from the current ecosystem
	Cursor string `json:"cursor,omitempty"`
}

// next returns the first ecosystem not seeded yet, false once every ecosystem is done
func (s mirrorSeed) next() (string, bool) {
	for _, ecosystem := range s.Ecosystems {
		if !slices.Contains(s.Done, ecosystem) {
			return ecosystem, true
		}
	}

	return "", false
}

// osvMirror keeps a copy of the OSV database in the objectstore runtime bucket, seeded once and then kept current from
// OSV's modified index by the sync operation
type osvMirror struct {
	// store reads and writes the mirror objects
	store bucketStore
}

// recordDocument returns the mirrored record for the looked up id, following its alias to the first OSV id the mirror
// holds when it is not an OSV id
func (m osvMirror) recordDocument(ctx context.Context, key string) (json.RawMessage, bool, error) {
	document, found, err := m.store.Read(ctx, mirrorRecordsPrefix+key+jsonSuffix)
	if err != nil || found {
		return document, found, err
	}

	aliasDoc, found, err := m.store.Read(ctx, mirrorAliasesPrefix+key+jsonSuffix)
	if err != nil || !found {
		return nil, false, err
	}

	var alias mirrorAlias
	if err := json.Unmarshal(aliasDoc, &alias); err != nil {
		return nil, false, nil
	}

	for _, id := range alias.IDs {
		document, found, err := m.store.Read(ctx, mirrorRecordsPrefix+id+jsonSuffix)
		if err != nil || found {
			return document, found, err
		}
	}

	return nil, false, nil
}

// putRecord stores the record under its OSV id
func (m osvMirror) putRecord(ctx context.Context, id string, document json.RawMessage) error {
	return m.store.Write(ctx, mirrorRecordsPrefix+id+jsonSuffix, document)
}

// addAliases points each alias at the OSV ids, keeping the ids it already lists
func (m osvMirror) addAliases(ctx context.Context, aliases map[string][]string) error {
	for alias, ids := range aliases {
		key := mirrorAliasesPrefix + alias + jsonSuffix

		var current mirrorAlias

		document, found, err := m.store.Read(ctx, key)
		if err != nil {
			return err
		}

		if found {
			_ = json.Unmarshal(document, &current)
		}

		changed := false

		for _, id := range ids {
			if !slices.Contains(current.IDs, id) {
				current.IDs = append(current.IDs, id)
				changed = true
			}
		}

		if !changed {
			continue
		}

		if err := m.store.Write(ctx, key, current); err != nil {
			return err
		}
	}

	return nil
}

// marker returns the delta sync position, false until the seed finished
func (m osvMirror) marker(ctx context.Context) (time.Time, bool, error) {
	doc, found, err := m.store.Read(ctx, mirrorMarkerKey)
	if err != nil || !found {
		return time.Time{}, false, err
	}

	var marker mirrorMarker
	if err := json.Unmarshal(doc, &marker); err != nil || marker.LastModified.IsZero() {
		return time.Time{}, false, nil
	}

	return marker.LastModified, true, nil
}

// putMarker stores the delta sync position
func (m osvMirror) putMarker(ctx context.Context, lastModified time.Time) error {
	return m.store.Write(ctx, mirrorMarkerKey, mirrorMarker{LastModified: lastModified.UTC()})
}

// seed returns the seed progress, false before the seed started
func (m osvMirror) seed(ctx context.Context) (mirrorSeed, bool, error) {
	doc, found, err := m.store.Read(ctx, mirrorSeedKey)
	if err != nil || !found {
		return mirrorSeed{}, false, err
	}

	var seed mirrorSeed
	if err := json.Unmarshal(doc, &seed); err != nil || seed.StartedAt.IsZero() {
		return mirrorSeed{}, false, nil
	}

	return seed, true, nil
}

// putSeed stores the seed progress
func (m osvMirror) putSeed(ctx context.Context, seed mirrorSeed) error {
	return m.store.Write(ctx, mirrorSeedKey, seed)
}

// aliasesOf maps each valid alias of a record to its OSV id
func aliasesOf(id string, aliases []string, into map[string][]string) {
	for _, raw := range aliases {
		alias, ok := advisoryID(raw)
		if !ok || alias == id || slices.Contains(into[alias], id) {
			continue
		}

		into[alias] = append(into[alias], id)
	}
}
