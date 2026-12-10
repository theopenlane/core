package enrichment

import (
	"context"
)

// Enricher fills the empty fields of one schema's ingested rows from an external source keyed by a value of the row
type Enricher[Row, Record any] interface {
	// Page returns up to limit of the rows the integration wrote with an id after afterID, ordered by id
	Page(ctx context.Context, integrationID, afterID string, limit int) ([]Row, error)
	// RowID returns the id of a row, used to page past it
	RowID(row Row) string
	// Key returns the lookup key of a row, false when the row has no key or already has every field the source fills
	Key(row Row) (string, bool)
	// Lookup fetches the record for a key from the source, found is false when the source has no record for it
	Lookup(ctx context.Context, key string) (record Record, found bool, err error)
	// Apply sets the fields the row does not have yet from the record, reporting whether the row changed
	Apply(ctx context.Context, row Row, record Record) (changed bool, err error)
}

// LocalSource is implemented by enrichers holding a local copy of the source, such as a mirror
// a run reads it before its lookup cap, so local reads never count toward MaxLookups
type LocalSource[Record any] interface {
	// LookupLocal reads the record for a key from the local copy, found is false when the copy does not have it
	LookupLocal(ctx context.Context, key string) (record Record, found bool, err error)
}

const (
	// defaultMaxLookups is the default number of source lookups one run makes
	defaultMaxLookups = 500
	// defaultMaxConsecutiveFailures stops a run's lookups once this many fail in a row
	defaultMaxConsecutiveFailures = 5
	// defaultPageSize is how many rows one run loads per page
	defaultPageSize = 100
)

// Options configures one enricher
type Options struct {
	// Name names the listener and identifies the enricher in logs, such as vulnintel.enrich
	Name string
	// Schema is the ingested schema the enricher handles, runs that do not ingest it are ignored
	Schema string
	// MaxLookups caps the source lookups one run makes, the rest wait for a later run
	MaxLookups int
	// MaxConsecutiveFailures stops a run's lookups once this many fail in a row, leaving the rest for the next run
	MaxConsecutiveFailures int
	// PageSize is how many rows one run loads per page, 100 when unset
	PageSize int
}

// withDefaults fills every unset limit with its default
func (o Options) withDefaults() Options {
	if o.MaxLookups <= 0 {
		o.MaxLookups = defaultMaxLookups
	}

	if o.MaxConsecutiveFailures <= 0 {
		o.MaxConsecutiveFailures = defaultMaxConsecutiveFailures
	}

	if o.PageSize <= 0 {
		o.PageSize = defaultPageSize
	}

	return o
}

// Result counts the work one enrichment run did
type Result struct {
	// Considered counts the rows the run loaded
	Considered int
	// Updated counts the rows that gained a field
	Updated int
	// Lookups counts the source lookups made
	Lookups int
	// Deferred counts the keys left for a later run once the lookup cap or failure limit was reached
	Deferred int
}
