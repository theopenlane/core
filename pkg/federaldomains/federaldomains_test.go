package federaldomains

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestLookup(t *testing.T) {
	tests := []struct {
		name     string
		domain   string
		expected Agency
		found    bool
	}{
		{
			name:     "agency website host",
			domain:   "gsa.gov",
			expected: Agency{Name: "General Services Administration"},
			found:    true,
		},
		{
			name:     "sub agency website host",
			domain:   "disa.mil",
			expected: Agency{Name: "Department of Defense", SubAgency: "Defense Information Systems Agency"},
			found:    true,
		},
		{
			name:     "subdomain of a website host",
			domain:   "Mail.GSA.gov",
			expected: Agency{Name: "General Services Administration"},
			found:    true,
		},
		{
			name:     "host whose home page entry wins over a pathed entry",
			domain:   "army.mil",
			expected: Agency{Name: "Department of Defense", SubAgency: "United States Army"},
			found:    true,
		},
		{
			name:     "host shared only by pathed entries keeps the agency alone",
			domain:   "socom.mil",
			expected: Agency{Name: "Department of Defense"},
			found:    true,
		},
		{
			name:     "domain only the registry holds",
			domain:   "fedramp.gov",
			expected: Agency{Name: "General Services Administration", SubAgency: "Federal Acquisition Service"},
			found:    true,
		},
		{
			name:     "subdomain of a domain only the registry holds",
			domain:   "agency.fedramp.gov",
			expected: Agency{Name: "General Services Administration", SubAgency: "Federal Acquisition Service"},
			found:    true,
		},
		{
			name:   "top level domain alone",
			domain: "gov",
		},
		{
			name:   "domain outside the list",
			domain: "example.com",
		},
		{
			name:   "empty domain",
			domain: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agency, found := Lookup(tc.domain)

			assert.Equal(t, tc.found, found)
			assert.Equal(t, tc.expected.Name, agency.Name)
			assert.Equal(t, tc.expected.SubAgency, agency.SubAgency)
		})
	}
}

func TestLookupDetails(t *testing.T) {
	listed, _ := Lookup("gsa.gov")

	assert.Equal(t, "22-019", listed.ID)
	assert.Equal(t, "GSA", listed.Abbreviation)
	assert.NotEmpty(t, listed.Logo)
	assert.Equal(t, "https://www.gsa.gov/", listed.Website)

	registryOnly, _ := Lookup("fedramp.gov")

	assert.Equal(t, "22-019", registryOnly.ID)
	assert.Equal(t, "Federal Acquisition Service", registryOnly.SubAgency)
}
