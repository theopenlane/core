package federaldomains

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"

	"github.com/samber/lo"
)

//go:embed domains.json
var domainsJSON []byte

// Agency is the federal agency a domain belongs to
type Agency struct {
	// Name is the name of the agency
	Name string `json:"agency"`
	// SubAgency is the organization within the agency, empty when the agency holds it
	SubAgency string `json:"subAgency,omitempty"`
	// ID is the FedRAMP identifier of the agency or sub-agency
	ID string `json:"id,omitempty"`
	// ParentAgencyID is the FedRAMP identifier of the agency
	ParentAgencyID string `json:"parentAgencyId,omitempty"`
	// SubAgencyID is the FedRAMP identifier of the sub-agency
	SubAgencyID string `json:"subAgencyId,omitempty"`
	// Abbreviation is the short name of the agency or sub-agency
	Abbreviation string `json:"abbreviation,omitempty"`
	// OMBAgencyCode is the OMB code of the agency
	OMBAgencyCode string `json:"ombAgencyCode,omitempty"`
	// OMBBureauCode is the OMB code of the bureau
	OMBBureauCode string `json:"ombBureauCode,omitempty"`
	// Logo is the address of the logo
	Logo string `json:"logo,omitempty"`
	// Website is the address of the website
	Website string `json:"website,omitempty"`
	// CFOActAgency is true for an agency named in the CFO Act
	CFOActAgency bool `json:"cfoActAgency,omitempty"`
}

// registered maps domains to agencies, read from the generated list on first use
var registered = sync.OnceValue(func() map[string]Agency {
	var domains map[string]Agency

	lo.Must0(json.Unmarshal(domainsJSON, &domains))

	return domains
})

// Lookup returns the agency a domain or its parent domains belong to
func Lookup(domain string) (Agency, bool) {
	domains := registered()

	for domain = strings.ToLower(domain); strings.Contains(domain, "."); _, domain, _ = strings.Cut(domain, ".") {
		if agency, ok := domains[domain]; ok {
			return agency, true
		}
	}

	return Agency{}, false
}
