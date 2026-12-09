//go:build test

package handlers_test

import (
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
)

const (
	testAPIResource = "https://api.example.com"
	testMCPResource = "https://mcp.example.com"

	testMCPIntrospectionSecret = "mcp-introspection-secret"

	testPartnerClientID      = "https://partner.example.com/oauth/client.json"
	testUnregisteredClientID = "https://unregistered.example.com/oauth/client.json"
)

func TestOAuthServerConfigAppForIntrospectionSecret(t *testing.T) {
	testCases := []struct {
		name     string
		secret   string
		found    bool
		resource string
	}{
		{
			name:     "matching secret",
			secret:   testMCPIntrospectionSecret,
			found:    true,
			resource: testMCPResource,
		},
		{
			name:   "wrong secret",
			secret: "nope",
		},
		{
			name:   "empty secret never matches an app without one",
			secret: "",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			app, ok := testOAuthServerConfig.AppForIntrospectionSecret(tc.secret)
			assert.Check(t, is.Equal(tc.found, ok))
			assert.Check(t, is.Equal(tc.resource, app.Resource))
		})
	}
}

var testOAuthServerConfig = handlers.OAuthServerConfig{
	APIApp: "api",
	Apps: map[string]handlers.OAuthApp{
		"mcp": {Resource: testMCPResource, Modules: []models.OrgModule{models.CatalogMCPAddon}, IntrospectionSecret: testMCPIntrospectionSecret, ExchangeTo: []string{"api"}},
		"api": {Resource: testAPIResource},
	},
	Clients: map[string]handlers.OAuthClient{
		"partner": {ClientID: testPartnerClientID, DisplayName: "Partner", Apps: []string{"api"}, Modules: []models.OrgModule{models.CatalogComplianceModule}},
	},
}

func TestOAuthServerConfigAllowedResources(t *testing.T) {
	assert.Check(t, is.DeepEqual([]string{testAPIResource, testMCPResource}, testOAuthServerConfig.AllowedResources()))
	assert.Check(t, is.Len(handlers.OAuthServerConfig{}.AllowedResources(), 0))
}

func TestOAuthServerConfigAppForResource(t *testing.T) {
	testCases := []struct {
		name     string
		resource string
		found    bool
		modules  []models.OrgModule
	}{
		{
			name:     "app with modules",
			resource: testMCPResource,
			found:    true,
			modules:  []models.OrgModule{models.CatalogMCPAddon},
		},
		{
			name:     "app without modules",
			resource: testAPIResource,
			found:    true,
		},
		{
			name:     "unknown resource",
			resource: "https://other.example.com",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			app, ok := testOAuthServerConfig.AppForResource(tc.resource)
			assert.Check(t, is.Equal(tc.found, ok))
			assert.Check(t, is.DeepEqual(tc.modules, app.Modules))
		})
	}
}
