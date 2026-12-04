package enrichment

import (
	"context"
	"errors"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

type testRow struct {
	ID    string
	Key   string
	Value string
}

type testEnricher struct {
	rows    []*testRow
	source  map[string]string
	fail    map[string]bool
	lookups []string
}

func (e *testEnricher) Page(_ context.Context, _ string, afterID string, limit int) ([]*testRow, error) {
	var page []*testRow

	for _, row := range e.rows {
		if row.ID > afterID && len(page) < limit {
			page = append(page, row)
		}
	}

	return page, nil
}

func (e *testEnricher) RowID(row *testRow) string { return row.ID }

func (e *testEnricher) Key(row *testRow) (string, bool) {
	return row.Key, row.Key != "" && row.Value == ""
}

func (e *testEnricher) Lookup(_ context.Context, key string) (string, bool, error) {
	e.lookups = append(e.lookups, key)

	if e.fail[key] {
		return "", false, errors.New("source unavailable")
	}

	value, ok := e.source[key]

	return value, ok, nil
}

func (e *testEnricher) Apply(_ context.Context, row *testRow, record string) (bool, error) {
	if row.Value != "" {
		return false, nil
	}

	row.Value = record

	return true, nil
}

func testOptions() Options {
	return Options{Name: "test.enrich", Schema: "Test", PageSize: 2}
}

func TestRunFillsRowsAcrossPages(t *testing.T) {
	enricher := &testEnricher{
		rows: []*testRow{
			{ID: "1", Key: "A"},
			{ID: "2", Key: "A"},
			{ID: "3", Key: "B", Value: "kept"},
			{ID: "4", Key: "C"},
			{ID: "5", Key: "C"},
			{ID: "6"},
		},
		source: map[string]string{"A": "alpha"},
	}

	result, err := Run(context.Background(), enricher, testOptions(), "int-1")
	assert.NilError(t, err)

	assert.Check(t, is.DeepEqual(Result{Considered: 6, Updated: 2, Lookups: 2}, result))
	assert.Check(t, is.DeepEqual([]string{"A", "C"}, enricher.lookups))
	assert.Check(t, is.Equal("alpha", enricher.rows[0].Value))
	assert.Check(t, is.Equal("alpha", enricher.rows[1].Value))
	assert.Check(t, is.Equal("kept", enricher.rows[2].Value))
	assert.Check(t, is.Equal("", enricher.rows[3].Value))
}

func TestRunDefersPastLookupCap(t *testing.T) {
	opts := testOptions()
	opts.MaxLookups = 1

	enricher := &testEnricher{
		rows:   []*testRow{{ID: "1", Key: "A"}, {ID: "2", Key: "B"}, {ID: "3", Key: "C"}},
		source: map[string]string{"A": "alpha", "B": "beta", "C": "gamma"},
	}

	result, err := Run(context.Background(), enricher, opts, "int-1")
	assert.NilError(t, err)
	assert.Check(t, is.DeepEqual(Result{Considered: 3, Updated: 1, Lookups: 1, Deferred: 2}, result))
}

func TestRunStopsLookupsAfterConsecutiveFailures(t *testing.T) {
	opts := testOptions()
	opts.MaxConsecutiveFailures = 2

	enricher := &testEnricher{
		rows: []*testRow{{ID: "1", Key: "A"}, {ID: "2", Key: "B"}, {ID: "3", Key: "C"}},
		fail: map[string]bool{"A": true, "B": true, "C": true},
	}

	result, err := Run(context.Background(), enricher, opts, "int-1")
	assert.NilError(t, err)
	assert.Check(t, is.DeepEqual([]string{"A", "B"}, enricher.lookups))
	assert.Check(t, is.Equal(1, result.Deferred))
}

type localTestEnricher struct {
	*testEnricher
	local map[string]string
}

func (e *localTestEnricher) LookupLocal(_ context.Context, key string) (string, bool, error) {
	value, ok := e.local[key]

	return value, ok, nil
}

func TestRunReadsLocalSourceBeforeCap(t *testing.T) {
	opts := testOptions()
	opts.MaxLookups = 1

	enricher := &localTestEnricher{
		testEnricher: &testEnricher{
			rows:   []*testRow{{ID: "1", Key: "A"}, {ID: "2", Key: "B"}, {ID: "3", Key: "C"}},
			source: map[string]string{"C": "gamma"},
		},
		local: map[string]string{"A": "alpha", "B": "beta"},
	}

	result, err := Run(context.Background(), enricher, opts, "int-1")
	assert.NilError(t, err)
	assert.Check(t, is.DeepEqual([]string{"C"}, enricher.lookups))
	assert.Check(t, is.DeepEqual(Result{Considered: 3, Updated: 3, Lookups: 1}, result))
}
