package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/pkg/federaldomains"
)

const testRegistry = `Domain name,Domain type,Agency,Organization name,City,State,Security contact email
FAI.GOV,Federal - Executive,General Services Administration,Federal Acquisition Institute,Washington,DC,
ORPHAN.GOV,Federal - Executive,Unlisted Agency,Unlisted Office,Washington,DC,
`

const testAgencies = `{"data":{"agencies":[
{"id":"22-000","parent_agency_name":"Not An Agency","website":"https://notagency.gov"},
{"id":"1","parent_agency_id":"1","parent_agency_name":"General Services Administration","abbreviation":"GSA","omb_agency_code":"023","omb_bureau_code":"00","logo":"https://logos.example/gsa.svg","website":"https://www.gsa.gov/","is_cfo_act_agency":true},
{"id":"2","parent_agency_name":"Department of Defense","abbreviation":"DOD","website":"https://www.defense.gov"},
{"id":"3","parent_agency_id":"2","sub_agency_id":"3","parent_agency_name":"Department of Defense","sub_agency_name":"United States Army","website":"https://www.army.mil/"},
{"id":"4","parent_agency_name":"Department of Defense","sub_agency_name":"Army Corps","website":"https://www.army.mil/corps"},
{"id":"5","parent_agency_name":"Department of Defense","sub_agency_name":"Unit One","website":"https://www.shared.mil/one"},
{"id":"6","parent_agency_name":"Department of Defense","sub_agency_name":"Unit Two","website":"https://www.shared.mil/two"},
{"id":"7","parent_agency_name":"Department of Defense","sub_agency_name":"Late Home Unit","website":"https://late.mil/unit"},
{"id":"8","parent_agency_name":"Department of Defense","sub_agency_name":"Late Home","website":"https://late.mil"},
{"id":"9","parent_agency_name":"Unlisted Parent","sub_agency_name":"Office A","website":"https://unlisted.gov/a"},
{"id":"10","parent_agency_name":"Unlisted Parent","sub_agency_name":"Office B","website":"https://unlisted.gov/b"},
{"id":"11","parent_agency_name":"Department of Defense","sub_agency_name":"No Website"},
{"id":"12","parent_agency_name":"Department of Defense","sub_agency_name":"Bad Website","website":"://bad"}
]}}`

func TestMerge(t *testing.T) {
	domains, err := merge([]byte(testRegistry), []byte(testAgencies))
	assert.NilError(t, err)

	gsa := federaldomains.Agency{
		Name:           "General Services Administration",
		ID:             "1",
		ParentAgencyID: "1",
		Abbreviation:   "GSA",
		OMBAgencyCode:  "023",
		OMBBureauCode:  "00",
		Logo:           "https://logos.example/gsa.svg",
		Website:        "https://www.gsa.gov/",
		CFOActAgency:   true,
	}

	dod := federaldomains.Agency{Name: "Department of Defense", ID: "2", Abbreviation: "DOD", Website: "https://www.defense.gov"}

	registryDomain := gsa
	registryDomain.SubAgency = "Federal Acquisition Institute"

	tests := []struct {
		name     string
		domain   string
		expected federaldomains.Agency
	}{
		{name: "registry domain takes the details of the listed agency", domain: "fai.gov", expected: registryDomain},
		{name: "registry domain of an unlisted agency keeps its names", domain: "orphan.gov", expected: federaldomains.Agency{Name: "Unlisted Agency", SubAgency: "Unlisted Office"}},
		{name: "agency website host", domain: "gsa.gov", expected: gsa},
		{name: "agency website host without a path", domain: "defense.gov", expected: dod},
		{
			name:   "home page entry keeps the host over a later pathed entry",
			domain: "army.mil",
			expected: federaldomains.Agency{
				Name: "Department of Defense", SubAgency: "United States Army", ID: "3", ParentAgencyID: "2", SubAgencyID: "3", Website: "https://www.army.mil/",
			},
		},
		{name: "pathed entries sharing a host fall back to the agency", domain: "shared.mil", expected: dod},
		{
			name:     "later home page entry takes the host from a pathed entry",
			domain:   "late.mil",
			expected: federaldomains.Agency{Name: "Department of Defense", SubAgency: "Late Home", ID: "8", Website: "https://late.mil"},
		},
		{name: "pathed entries of an unlisted agency keep only its name", domain: "unlisted.gov", expected: federaldomains.Agency{Name: "Unlisted Parent"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			agency, ok := domains[tc.domain]
			assert.Assert(t, ok)
			assert.Check(t, is.DeepEqual(tc.expected, agency))
		})
	}

	_, ok := domains["notagency.gov"]
	assert.Check(t, !ok)
	assert.Check(t, is.Len(domains, len(tests)))
}

func TestMergeInvalidInput(t *testing.T) {
	_, err := merge([]byte(`a"b,c`), []byte(testAgencies))
	assert.Check(t, err != nil)

	_, err = merge([]byte(testRegistry), []byte(`{`))
	assert.Check(t, err != nil)
}

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/list" {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		_, _ = w.Write([]byte("body"))
	}))
	defer srv.Close()

	body, err := fetch(t.Context(), srv.URL+"/list")
	assert.NilError(t, err)
	assert.Check(t, is.Equal("body", string(body)))

	_, err = fetch(t.Context(), srv.URL+"/missing")
	assert.Check(t, is.ErrorIs(err, ErrUnexpectedStatus))

	_, err = fetch(t.Context(), "://bad")
	assert.Check(t, err != nil)

	srv.Close()

	_, err = fetch(t.Context(), srv.URL+"/list")
	assert.Check(t, err != nil)
}
