package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/samber/lo"

	"github.com/theopenlane/core/v2/pkg/federaldomains"
)

const (
	// agenciesURL is the agency list FedRAMP publishes
	agenciesURL = "https://raw.githubusercontent.com/FedRAMP/marketplace-fedramp-gov-data/main/fedramp-agencies.json"
	// registryURL is the CISA registry of federal .gov domains
	registryURL = "https://raw.githubusercontent.com/cisagov/dotgov-data/main/current-federal.csv"
	// outputPath is the generated file, relative to the federaldomains package
	outputPath = "domains.json"
	// outputMode is the permission of the generated file
	outputMode = 0o644
	// fetchTimeout bounds the download of both lists
	fetchTimeout = time.Minute
)

// columns of the CISA registry
const (
	registryDomain = iota
	_
	registryAgency
	registrySubAgency
)

// nonAgencyIDs are FedRAMP list entries that are not agencies
var nonAgencyIDs = []string{"22-000", "22-001"}

// agencyList is the FedRAMP agency list
type agencyList struct {
	// Data holds the list entries
	Data struct {
		// Agencies are the list entries
		Agencies []agencyEntry `json:"agencies"`
	} `json:"data"`
}

// agencyEntry is an agency or sub-agency in the FedRAMP list
type agencyEntry struct {
	// ID is the FedRAMP identifier
	ID string `json:"id"`
	// ParentAgencyID is the identifier of the agency
	ParentAgencyID string `json:"parent_agency_id"`
	// SubAgencyID is the identifier of the sub-agency
	SubAgencyID string `json:"sub_agency_id"`
	// ParentAgencyName is the agency name
	ParentAgencyName string `json:"parent_agency_name"`
	// SubAgencyName is the sub-agency name
	SubAgencyName string `json:"sub_agency_name"`
	// Abbreviation is the short name
	Abbreviation string `json:"abbreviation"`
	// OMBAgencyCode is the OMB code of the agency
	OMBAgencyCode string `json:"omb_agency_code"`
	// OMBBureauCode is the OMB code of the bureau
	OMBBureauCode string `json:"omb_bureau_code"`
	// Logo is the address of the logo
	Logo string `json:"logo"`
	// Website is the entry website
	Website string `json:"website"`
	// CFOActAgency is true for an agency named in the CFO Act
	CFOActAgency bool `json:"is_cfo_act_agency"`
}

// agency returns the list entry as an agency
func (e agencyEntry) agency() federaldomains.Agency {
	return federaldomains.Agency{
		Name:           e.ParentAgencyName,
		SubAgency:      e.SubAgencyName,
		ID:             e.ID,
		ParentAgencyID: e.ParentAgencyID,
		SubAgencyID:    e.SubAgencyID,
		Abbreviation:   e.Abbreviation,
		OMBAgencyCode:  e.OMBAgencyCode,
		OMBBureauCode:  e.OMBBureauCode,
		Logo:           e.Logo,
		Website:        e.Website,
		CFOActAgency:   e.CFOActAgency,
	}
}

func main() {
	updated, err := generate()
	if err != nil {
		log.Fatal().Err(err).Msg("failed to generate federal domains")
	}

	log.Info().Bool("updated", updated).Str("path", outputPath).Msg("federal domains generated")
}

// generate rebuilds the domain list from upstream and reports whether the file on disk changed
func generate() (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()

	registry, registryErr := fetch(ctx, registryURL)
	agencies, agenciesErr := fetch(ctx, agenciesURL)

	if err := errors.Join(registryErr, agenciesErr); err != nil {
		log.Warn().Err(err).Msg("upstream unreachable, keeping the federal domains on disk")

		return false, nil
	}

	domains, err := merge(registry, agencies)
	if err != nil {
		return false, err
	}

	out, err := json.MarshalIndent(domains, "", " ")
	if err != nil {
		return false, err
	}

	current, err := os.ReadFile(outputPath)
	if err != nil && !os.IsNotExist(err) {
		return false, err
	}

	if bytes.Equal(current, out) {
		return false, nil
	}

	return true, os.WriteFile(outputPath, out, outputMode)
}

// fetch downloads an upstream list
func fetch(ctx context.Context, source string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s from %s", ErrUnexpectedStatus, resp.Status, source)
	}

	return io.ReadAll(resp.Body)
}

// merge maps every registry domain and agency website host to its agency, the FedRAMP list names the agency where both hold a domain
func merge(registry, agencies []byte) (map[string]federaldomains.Agency, error) {
	rows, err := csv.NewReader(bytes.NewReader(registry)).ReadAll()
	if err != nil {
		return nil, err
	}

	var list agencyList
	if err := json.Unmarshal(agencies, &list); err != nil {
		return nil, err
	}

	entries := lo.Reject(list.Data.Agencies, func(entry agencyEntry, _ int) bool {
		return lo.Contains(nonAgencyIDs, entry.ID)
	})

	parents := lo.FilterSliceToMap(entries, func(entry agencyEntry) (string, federaldomains.Agency, bool) {
		return entry.ParentAgencyName, entry.agency(), entry.SubAgencyName == ""
	})

	// registry domains take the details of the FedRAMP agency of the same name
	domains := lo.SliceToMap(rows[1:], func(row []string) (string, federaldomains.Agency) {
		agency := parents[row[registryAgency]]
		agency.Name, agency.SubAgency = row[registryAgency], row[registrySubAgency]

		return strings.ToLower(row[registryDomain]), agency
	})
	homePages := map[string]bool{}

	for _, entry := range entries {

		website, err := url.Parse(entry.Website)
		if err != nil || website.Hostname() == "" {
			continue
		}

		host := strings.TrimPrefix(strings.ToLower(website.Hostname()), "www.")
		homePage := website.Path == "" || website.Path == "/"
		_, seen := homePages[host]

		switch {
		case !seen:
			domains[host] = entry.agency()
			homePages[host] = homePage
		case homePages[host]:
			// the home page entry keeps the domain
		case homePage:
			domains[host] = entry.agency()
			homePages[host] = true
		default:
			// sub-agencies sharing a host by path are indistinguishable, keep only the agency
			parent, listed := parents[entry.ParentAgencyName]
			domains[host] = lo.Ternary(listed, parent, federaldomains.Agency{Name: entry.ParentAgencyName})
		}
	}

	return domains, nil
}
