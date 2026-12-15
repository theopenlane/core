package email

import (
	"encoding/json"

	"github.com/theopenlane/core/common/models"
)

// OrgDefaults is the organization data used to seed new template forms
type OrgDefaults struct {
	// DisplayName is the organization display name
	DisplayName string
	// BillingAddress is the organization billing address
	BillingAddress models.Address
}

// orgDefaultKeys maps a payload key to the organization value that seeds it
var orgDefaultKeys = map[string]func(OrgDefaults) string{
	"companyName":    orgDisplayName,
	"corporation":    orgDisplayName,
	"companyAddress": orgBillingAddress,
	"copyright":      orgCopyright,
}

// orgDisplayName returns the organization display name
func orgDisplayName(org OrgDefaults) string {
	return org.DisplayName
}

// orgBillingAddress returns the organization billing address formatted as a single line
func orgBillingAddress(org OrgDefaults) string {
	return org.BillingAddress.String()
}

// orgCopyright returns a copyright notice for the organization that renders the current year at send time
func orgCopyright(org OrgDefaults) string {
	if org.DisplayName == "" {
		return ""
	}

	return "© {{ .year }} " + org.DisplayName
}

// schemaProperties is the subset of a JSON schema needed to read its top-level property names
type schemaProperties struct {
	Properties map[string]json.RawMessage `json:"properties"`
}

// DefaultValues returns organization-sourced form defaults for the keys present in the dispatcher's config schema
func DefaultValues(d Dispatcher, org OrgDefaults) (map[string]any, error) {
	var schema schemaProperties
	if err := json.Unmarshal(d.Registration().Input.Schema, &schema); err != nil {
		return nil, err
	}

	values := map[string]any{}

	for key, source := range orgDefaultKeys {
		if _, ok := schema.Properties[key]; !ok {
			continue
		}

		if value := source(org); value != "" {
			values[key] = value
		}
	}

	return values, nil
}
