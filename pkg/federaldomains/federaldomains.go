package federaldomains

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"strings"
	"sync"

	"github.com/samber/lo"
)

// TODO: refresh the list on a schedule from https://github.com/FedRAMP/marketplace-fedramp-gov-data/blob/main/fedramp-agencies.json, fedramp-agencies.json is a one time copy of it

//go:embed fedramp-agencies.json
var agenciesJSON []byte

// websitePrefix is the host label dropped from an agency website to get the domain its addresses use
const websitePrefix = "www."

// rootPath is the path of a website that is the home page of its host
const rootPath = "/"

// nonAgencyIDs are the entries of the list that stand in for something other than an agency
var nonAgencyIDs = []string{"22-000", "22-001"}

// Agency is the federal agency a domain belongs to
type Agency struct {
	// Name is the name of the agency
	Name string `json:"agency"`
	// SubAgency is the organization within the agency that holds the domain, empty when the agency holds it itself
	SubAgency string `json:"subAgency,omitempty"`
}

// agencyList is the list of agencies FedRAMP publishes
type agencyList struct {
	// Data holds the entries of the list
	Data struct {
		// Agencies are the agencies and the organizations within them
		Agencies []agencyEntry `json:"agencies"`
	} `json:"data"`
}

// agencyEntry is an agency, or an organization within one, in the list FedRAMP publishes
type agencyEntry struct {
	// ID is the identifier FedRAMP assigned the entry
	ID string `json:"id"`
	// ParentAgencyName is the name of the agency
	ParentAgencyName string `json:"parent_agency_name"`
	// SubAgencyName is the name of the organization within the agency, empty for the agency itself
	SubAgencyName string `json:"sub_agency_name"`
	// Website is the address of the website of the entry
	Website string `json:"website"`
}

// registered holds the agency of every website host in the embedded list, read on first use
var registered = sync.OnceValue(func() map[string]Agency {
	var list agencyList

	lo.Must0(json.Unmarshal(agenciesJSON, &list))

	domains := map[string]Agency{}
	homePages := map[string]bool{}

	for _, entry := range list.Data.Agencies {
		if lo.Contains(nonAgencyIDs, entry.ID) {
			continue
		}

		website, err := url.Parse(entry.Website)
		if err != nil || website.Hostname() == "" {
			continue
		}

		host := strings.TrimPrefix(strings.ToLower(website.Hostname()), websitePrefix)
		homePage := website.Path == "" || website.Path == rootPath
		existing, seen := domains[host]

		switch {
		case !seen:
			domains[host] = Agency{Name: entry.ParentAgencyName, SubAgency: entry.SubAgencyName}
			homePages[host] = homePage
		case homePages[host]:
			// the entry whose website is the home page of the host holds the domain
		case homePage:
			domains[host] = Agency{Name: entry.ParentAgencyName, SubAgency: entry.SubAgencyName}
			homePages[host] = true
		default:
			// organizations that share a host by path cannot be told apart by an address, so only the agency is kept
			domains[host] = Agency{Name: existing.Name}
		}
	}

	return domains
})

// Lookup returns the agency a domain or one of its parent domains belongs to
func Lookup(domain string) (Agency, bool) {
	domains := registered()

	for domain = strings.ToLower(domain); strings.Contains(domain, "."); _, domain, _ = strings.Cut(domain, ".") {
		if agency, ok := domains[domain]; ok {
			return agency, true
		}
	}

	return Agency{}, false
}
