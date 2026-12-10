//go:build test

package handlers_test

import (
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/oauthserver"
)

const (
	testAPIResource = "https://api.example.com"
	testMCPResource = "https://mcp.example.com"

	testMCPIntrospectionSecret = "mcp-introspection-secret"

	testPartnerClientID      = "https://partner.example.com/oauth/client.json"
	testUnregisteredClientID = "https://unregistered.example.com/oauth/client.json"
)

var testOAuthServerConfig = oauthserver.Config{
	APIApp: "api",
	Apps: map[string]oauthserver.App{
		"mcp": {Resource: testMCPResource, Modules: []models.OrgModule{models.CatalogMCPAddon}, IntrospectionSecret: testMCPIntrospectionSecret, ExchangeTo: []string{"api"}, DisplayName: "Openlane MCP"},
		"api": {Resource: testAPIResource},
	},
	Clients: map[string]oauthserver.Client{
		"partner": {ClientID: testPartnerClientID, DisplayName: "Partner", Apps: []string{"api"}, Modules: []models.OrgModule{models.CatalogEntityManagementModule}},
	},
}
