package federaldomains

import (
	"testing"

	"gotest.tools/v3/assert"
)

func TestAccessEmail(t *testing.T) {
	tests := []struct {
		name     string
		email    string
		expected bool
	}{
		{
			name:     "gsa.gov address",
			email:    "user@gsa.gov",
			expected: true,
		},
		{
			name:     "fedramp.gov address",
			email:    "user@fedramp.gov",
			expected: true,
		},
		{
			name:     "subdomain of an access domain",
			email:    "user@mail.gsa.gov",
			expected: true,
		},
		{
			name:     "mixed case address",
			email:    "User@Mail.FedRAMP.gov",
			expected: true,
		},
		{
			name:  "domain ending in an access domain name",
			email: "user@notgsa.gov",
		},
		{
			name:  "access domain as a subdomain of another domain",
			email: "user@gsa.gov.example.com",
		},
		{
			name:  "registered federal domain that is not an access domain",
			email: "user@cisa.gov",
		},
		{
			name:  "domain outside the list",
			email: "user@example.com",
		},
		{
			name:  "no domain",
			email: "gsa.gov",
		},
		{
			name:  "empty email",
			email: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.expected, AccessEmail(tc.email))
		})
	}
}
