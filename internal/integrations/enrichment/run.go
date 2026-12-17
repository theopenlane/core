package enrichment

import (
	"context"

	"github.com/theopenlane/logx"
)

// Run enriches the rows the integration wrote, a failed lookup or write skips the row and leaves it for a later run
func Run[Row, Record any](ctx context.Context, enricher Enricher[Row, Record], opts Options, integrationID string) (Result, error) {
	opts = opts.withDefaults()

	r := &run[Row, Record]{
		enricher: enricher,
		opts:     opts,
		records:  map[string]*Record{},
	}

	afterID := ""

	for {
		page, err := enricher.Page(ctx, integrationID, afterID, opts.PageSize)
		if err != nil {
			return r.result, err
		}

		for _, row := range page {
			r.apply(ctx, row)
		}

		if len(page) < opts.PageSize {
			return r.result, nil
		}

		afterID = enricher.RowID(page[len(page)-1])
	}
}

// run is the state of one enrichment pass
type run[Row, Record any] struct {
	// enricher reads, looks up and writes the rows
	enricher Enricher[Row, Record]
	// opts carries the run limits
	opts Options
	// records memoizes this run's records by key, nil when there is none to apply, so a key is looked up at most once
	records map[string]*Record
	// result counts the work done
	result Result
	// failures counts the lookups that failed in a row
	failures int
}

// apply fills one row from its record when one is available
func (r *run[Row, Record]) apply(ctx context.Context, row Row) {
	r.result.Considered++

	key, ok := r.enricher.Key(row)
	if !ok {
		return
	}

	record := r.record(ctx, key)
	if record == nil {
		return
	}

	changed, err := r.enricher.Apply(ctx, row, *record)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("enricher", r.opts.Name).Str("row_id", r.enricher.RowID(row)).Msg("enrichment: failed to apply record")

		return
	}

	if changed {
		r.result.Updated++
	}
}

// record returns the record for the key from this run, the local copy or the source, nil when the source has none, the
// lookup failed, or the run reached its lookup cap or failure limit
func (r *run[Row, Record]) record(ctx context.Context, key string) *Record {
	if key == "" {
		return nil
	}

	if record, ok := r.records[key]; ok {
		return record
	}

	if local, ok := r.enricher.(LocalSource[Record]); ok {
		record, found, err := local.LookupLocal(ctx, key)
		if err != nil {
			logx.FromContext(ctx).Warn().Err(err).Str("enricher", r.opts.Name).Str("key", key).Msg("enrichment: local lookup failed, falling back to the source")
		}

		if found {
			return r.remember(key, &record)
		}

		if err == nil {
			logx.FromContext(ctx).Warn().Str("enricher", r.opts.Name).Str("key", key).Msg("enrichment: key not in local copy")
		}
	}

	if r.result.Lookups >= r.opts.MaxLookups || r.failures >= r.opts.MaxConsecutiveFailures || ctx.Err() != nil {
		r.result.Deferred++

		return r.remember(key, nil)
	}

	r.result.Lookups++

	record, found, err := r.enricher.Lookup(ctx, key)
	if err != nil {
		logx.FromContext(ctx).Warn().Err(err).Str("enricher", r.opts.Name).Str("key", key).Msg("enrichment: lookup failed, skipping key")

		r.failures++

		return r.remember(key, nil)
	}

	r.failures = 0

	if !found {
		return r.remember(key, nil)
	}

	return r.remember(key, &record)
}

// remember memoizes the record for the rest of the run and returns it
func (r *run[Row, Record]) remember(key string, record *Record) *Record {
	r.records[key] = record

	return record
}
