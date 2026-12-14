package enrichment

import (
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestOptionsDefaultPageSize(t *testing.T) {
	assert.Check(t, is.Equal(defaultPageSize, Options{}.withDefaults().PageSize))
	assert.Check(t, is.Equal(500, Options{PageSize: 500}.withDefaults().PageSize))
}
