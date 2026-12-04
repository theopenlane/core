package enrichment

import (
	"testing"
	"time"

	"gotest.tools/v3/assert"
)

func TestCacheEntryFresh(t *testing.T) {
	opts := Options{}.withDefaults()

	assert.Check(t, cacheEntry[string]{FetchedAt: testNow.Add(-6 * 24 * time.Hour), Found: true}.fresh(testNow, opts))
	assert.Check(t, !cacheEntry[string]{FetchedAt: testNow.Add(-8 * 24 * time.Hour), Found: true}.fresh(testNow, opts))
	assert.Check(t, !cacheEntry[string]{FetchedAt: testNow.Add(-25 * time.Hour)}.fresh(testNow, opts))
}
