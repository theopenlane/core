package oauthserver

import (
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/models"
)

const (
	testAPIResource            = "https://api.example.com"
	testMCPResource            = "https://mcp.example.com"
	testMCPIntrospectionSecret = "mcp-introspection-secret"
	testPartnerClientID        = "https://partner.example.com/oauth/client.json"
)

func testConfig() Config {
	return Config{
		APIApp: "api",
		Apps: map[string]App{
			"mcp": {Resource: testMCPResource, Modules: []models.OrgModule{models.CatalogMCPAddon}, IntrospectionSecret: testMCPIntrospectionSecret, ExchangeTo: []string{"api"}},
			"api": {Resource: testAPIResource},
		},
		Clients: map[string]Client{
			"partner": {ClientID: testPartnerClientID, Apps: []string{"api"}},
		},
	}
}

func TestConfigAppForIntrospectionSecret(t *testing.T) {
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
			app, ok := testConfig().AppForIntrospectionSecret(tc.secret)
			assert.Check(t, is.Equal(tc.found, ok))
			assert.Check(t, is.Equal(tc.resource, app.Resource))
		})
	}
}

func TestConfigAppForAuthorization(t *testing.T) {
	testCases := []struct {
		name   string
		header string
		found  bool
	}{
		{name: "bearer secret", header: "Bearer " + testMCPIntrospectionSecret, found: true},
		{name: "secret without the bearer scheme", header: testMCPIntrospectionSecret},
		{name: "empty header"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := testConfig().AppForAuthorization(tc.header)
			assert.Check(t, is.Equal(tc.found, ok))
		})
	}
}

func TestConfigAllowedResources(t *testing.T) {
	assert.Check(t, is.DeepEqual([]string{testAPIResource, testMCPResource}, testConfig().AllowedResources()))
	assert.Check(t, is.Len(Config{}.AllowedResources(), 0))
}

func TestConfigAppForResource(t *testing.T) {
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
			app, ok := testConfig().AppForResource(tc.resource)
			assert.Check(t, is.Equal(tc.found, ok))
			assert.Check(t, is.DeepEqual(tc.modules, app.Modules))
		})
	}
}

func TestConfigClientFor(t *testing.T) {
	client, ok := testConfig().ClientFor(testPartnerClientID)
	assert.Check(t, ok)
	assert.Check(t, is.Equal(testPartnerClientID, client.ClientID))

	_, ok = testConfig().ClientFor("https://unregistered.example.com/oauth/client.json")
	assert.Check(t, !ok)
}

func TestConfigAppsInclude(t *testing.T) {
	cfg := testConfig()

	assert.Check(t, cfg.AppsInclude([]string{"api"}, testAPIResource))
	assert.Check(t, !cfg.AppsInclude([]string{"api"}, testMCPResource))
	assert.Check(t, !cfg.AppsInclude([]string{"missing"}, testAPIResource))
	assert.Check(t, is.Equal(testAPIResource, cfg.APIResource()))
}

func testConfigWithApp(name string, app App) Config {
	cfg := testConfig()
	cfg.Apps[name] = app

	return cfg
}

func testConfigWithClient(name string, client Client) Config {
	cfg := testConfig()
	cfg.Clients[name] = client

	return cfg
}

func testConfigWithAPIApp(name string) Config {
	cfg := testConfig()
	cfg.APIApp = name

	return cfg
}

func testConfigWithVisitorExchange() Config {
	cfg := testConfigWithApp("trustcenter", App{Resource: "https://trust.example.com/mcp", IntrospectionSecret: "other", VisitorSignInURL: "https://trust.example.com/connect"})
	cfg.Apps["mcp"] = App{Resource: testMCPResource, IntrospectionSecret: testMCPIntrospectionSecret, ExchangeTo: []string{"trustcenter"}}

	return cfg
}

func TestConfigValidate(t *testing.T) {
	testCases := []struct {
		name     string
		config   Config
		expected error
	}{
		{
			name:   "valid",
			config: testConfig(),
		},
		{
			name:   "no apps",
			config: Config{APIApp: "api"},
		},
		{
			name:     "app name with an underscore",
			config:   testConfigWithApp("my_app", App{Resource: "https://my.example.com"}),
			expected: ErrAppInvalidName,
		},
		{
			name:     "app without a resource",
			config:   testConfigWithApp("empty", App{}),
			expected: ErrAppNoResource,
		},
		{
			name:     "duplicate resource",
			config:   testConfigWithApp("copy", App{Resource: testAPIResource}),
			expected: ErrAppDuplicateResource,
		},
		{
			name:     "duplicate introspection secret",
			config:   testConfigWithApp("copy", App{Resource: "https://copy.example.com", IntrospectionSecret: testMCPIntrospectionSecret}),
			expected: ErrAppDuplicateSecret,
		},
		{
			name:     "exchange without a secret",
			config:   testConfigWithApp("copy", App{Resource: "https://copy.example.com", ExchangeTo: []string{"api"}}),
			expected: ErrAppExchangeNeedsSecret,
		},
		{
			name:     "exchange to an unknown app",
			config:   testConfigWithApp("copy", App{Resource: "https://copy.example.com", IntrospectionSecret: "other", ExchangeTo: []string{"missing"}}),
			expected: ErrAppUnknownExchangeTarget,
		},
		{
			name:   "visitor app",
			config: testConfigWithApp("trustcenter", App{Resource: "https://trust.example.com/mcp", IntrospectionSecret: "other", VisitorSignInURL: "https://trust.example.com/connect"}),
		},
		{
			name:     "visitor app without a secret",
			config:   testConfigWithApp("trustcenter", App{Resource: "https://trust.example.com/mcp", VisitorSignInURL: "https://trust.example.com/connect"}),
			expected: ErrAppVisitorNeedsSecret,
		},
		{
			name:     "visitor app with an exchange",
			config:   testConfigWithApp("trustcenter", App{Resource: "https://trust.example.com/mcp", IntrospectionSecret: "other", VisitorSignInURL: "https://trust.example.com/connect", ExchangeTo: []string{"api"}}),
			expected: ErrAppVisitorExchange,
		},
		{
			name:     "exchange to a visitor app",
			config:   testConfigWithVisitorExchange(),
			expected: ErrAppVisitorExchange,
		},
		{
			name:   "visitor app signing in on localhost",
			config: testConfigWithApp("trustcenter", App{Resource: "https://trust.example.com/mcp", IntrospectionSecret: "other", VisitorSignInURL: "http://localhost:3005/connect"}),
		},
		{
			name:     "visitor app signing in over http",
			config:   testConfigWithApp("trustcenter", App{Resource: "https://trust.example.com/mcp", IntrospectionSecret: "other", VisitorSignInURL: "http://trust.example.com/connect"}),
			expected: ErrAppVisitorSignInURL,
		},
		{
			name:     "visitor app with a relative sign in url",
			config:   testConfigWithApp("trustcenter", App{Resource: "https://trust.example.com/mcp", IntrospectionSecret: "other", VisitorSignInURL: "/connect"}),
			expected: ErrAppVisitorSignInURL,
		},
		{
			name:     "api app for visitors",
			config:   testConfigWithApp("api", App{Resource: testAPIResource, IntrospectionSecret: "other", VisitorSignInURL: "https://trust.example.com/connect"}),
			expected: ErrAppVisitorAPI,
		},
		{
			name:     "api app missing",
			config:   testConfigWithAPIApp("missing"),
			expected: ErrAPIAppMissing,
		},
		{
			name:     "client without a clientid",
			config:   testConfigWithClient("empty", Client{Apps: []string{"api"}}),
			expected: ErrClientNoClientID,
		},
		{
			name:     "duplicate clientid",
			config:   testConfigWithClient("copy", Client{ClientID: testPartnerClientID, Apps: []string{"api"}}),
			expected: ErrClientDuplicateClientID,
		},
		{
			name:     "client without apps",
			config:   testConfigWithClient("copy", Client{ClientID: "https://copy.example.com/client.json"}),
			expected: ErrClientNoApps,
		},
		{
			name:     "client naming an unknown app",
			config:   testConfigWithClient("copy", Client{ClientID: "https://copy.example.com/client.json", Apps: []string{"missing"}}),
			expected: ErrClientUnknownApp,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.config.Validate()
			if tc.expected != nil {
				assert.Check(t, is.ErrorIs(err, tc.expected))

				return
			}

			assert.NilError(t, err)
		})
	}
}
