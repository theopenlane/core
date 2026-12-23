package domainscan

import (
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestTrustCenterURLs(t *testing.T) {
	tests := []struct {
		name   string
		rawURL string
		want   []string
		wantOK bool
	}{
		{
			name:   "derives one candidate per subdomain prefix",
			rawURL: "example.com",
			want: []string{
				"https://trust.example.com",
				"https://security.example.com",
				"https://compliance.example.com",
			},
			wantOK: true,
		},
		{
			name:   "path and query are stripped",
			rawURL: "https://www.example.com/some/path?x=1",
			want: []string{
				"https://trust.example.com",
				"https://security.example.com",
				"https://compliance.example.com",
			},
			wantOK: true,
		},
		{
			name:   "invalid url fails",
			rawURL: "https://",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := trustCenterURLs(tt.rawURL)

			assert.Check(t, is.Equal(tt.wantOK, ok))
			assert.Check(t, is.DeepEqual(tt.want, got))
		})
	}
}

func TestStatusPageURL(t *testing.T) {
	tests := []struct {
		name   string
		rawURL string
		want   string
		wantOK bool
	}{
		{
			name:   "derives status subdomain of apex",
			rawURL: "example.com",
			want:   "https://status.example.com",
			wantOK: true,
		},
		{
			name:   "path and query are stripped",
			rawURL: "https://www.example.com/some/path?x=1",
			want:   "https://status.example.com",
			wantOK: true,
		},
		{
			name:   "invalid url fails",
			rawURL: "https://",
			wantOK: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := statusPageURL(tt.rawURL)

			assert.Check(t, is.Equal(tt.wantOK, ok))
			assert.Check(t, is.Equal(tt.want, got))
		})
	}
}
