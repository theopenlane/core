package trustcenterurl

import (
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestAccessRecordURL(t *testing.T) {
	previous := GetConfig()
	t.Cleanup(func() { SetConfig(previous) })

	SetConfig(Config{DefaultTrustCenterDomain: "trust.example.com"})

	tests := []struct {
		name         string
		customDomain string
		slug         string
		expected     string
	}{
		{name: "custom domain", customDomain: "trust.acme.com", slug: "acme", expected: "https://trust.acme.com/access/events"},
		{name: "slug on the default domain", slug: "acme", expected: "https://trust.example.com/acme/access/events"},
		{name: "unresolvable", expected: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Check(t, is.Equal(tc.expected, AccessRecordURL(tc.customDomain, tc.slug)))
		})
	}
}
