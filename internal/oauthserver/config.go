package oauthserver

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/theopenlane/core/common/models"
)

var (
	// ErrAppInvalidName is returned when an auth.oauthserver.apps name has anything but lowercase letters and digits
	ErrAppInvalidName = errors.New("auth.oauthserver.apps names may only use lowercase letters and digits")
	// ErrAppNoResource is returned when an auth.oauthserver.apps entry has no resource URL
	ErrAppNoResource = errors.New("auth.oauthserver.apps entries need a resource URL")
	// ErrAppDuplicateResource is returned when two auth.oauthserver.apps entries share a resource URL
	ErrAppDuplicateResource = errors.New("auth.oauthserver.apps entries need unique resource URLs")
	// ErrAppDuplicateSecret is returned when two auth.oauthserver.apps entries share an introspection secret
	ErrAppDuplicateSecret = errors.New("auth.oauthserver.apps entries need unique introspection secrets")
	// ErrAppExchangeNeedsSecret is returned when an app with exchangeto has no introspection secret to authenticate the exchange
	ErrAppExchangeNeedsSecret = errors.New("auth.oauthserver.apps entries with exchangeto need an introspectionsecret")
	// ErrAppUnknownExchangeTarget is returned when exchangeto names an app that isn't configured
	ErrAppUnknownExchangeTarget = errors.New("auth.oauthserver.apps exchangeto can only name apps under auth.oauthserver.apps")
	// ErrAPIAppMissing is returned when apps are configured but apiapp isn't one of them
	ErrAPIAppMissing = errors.New("auth.oauthserver.apiapp must name an app under auth.oauthserver.apps")
	// ErrClientNoClientID is returned when an auth.oauthserver.clients entry has no clientid
	ErrClientNoClientID = errors.New("auth.oauthserver.clients entries need a clientid")
	// ErrClientDuplicateClientID is returned when two auth.oauthserver.clients entries share a clientid
	ErrClientDuplicateClientID = errors.New("auth.oauthserver.clients entries need unique clientids")
	// ErrClientNoApps is returned when an auth.oauthserver.clients entry names no apps
	ErrClientNoApps = errors.New("auth.oauthserver.clients entries need at least one app")
	// ErrClientUnknownApp is returned when a client names an app that isn't configured
	ErrClientUnknownApp = errors.New("auth.oauthserver.clients entries can only name apps under auth.oauthserver.apps")
)

// Config contains configuration for the OAuth authorization server that third-party apps connect through
type Config struct {
	// Enabled turns on the OAuth endpoints, and requires the API token keyring under auth.token.apitokens
	Enabled bool `json:"enabled" koanf:"enabled" default:"false"`
	// Apps are the applications tokens may be issued for, keyed by app name such as api or mcp
	Apps map[string]App `json:"apps" koanf:"apps"`
	// Clients are the known applications that connect through the server, keyed by a short name such as stronta
	Clients map[string]Client `json:"clients" koanf:"clients"`
	// RegisteredClientsOnly rejects any client_id not listed under clients
	RegisteredClientsOnly bool `json:"registeredclientsonly" koanf:"registeredclientsonly" default:"false"`
	// APIApp is the name of the app whose tokens the core API accepts, tokens for other apps must be exchanged for one first
	APIApp string `json:"apiapp" koanf:"apiapp" default:"api"`
}

// App is an application served behind a resource URL that tokens may be issued for
type App struct {
	// Resource is the exact resource URL of the application, such as the API or MCP server URL
	Resource string `json:"resource" koanf:"resource"`
	// Modules are the catalog modules that grant access to the application, any one is enough, and none means every organization
	Modules []models.OrgModule `json:"modules" koanf:"modules"`
	// IntrospectionSecret is the bearer secret the application's resource server presents to the introspection endpoint, empty disables introspection for it
	IntrospectionSecret string `json:"introspectionsecret" koanf:"introspectionsecret" sensitive:"true"`
	// ExchangeTo are the names of the apps the application's resource server may exchange its tokens for, authenticated by the introspection secret
	ExchangeTo []string `json:"exchangeto" koanf:"exchangeto"`
	// DisplayName is the name shown in the console, empty keeps the app out of the console list
	DisplayName string `json:"displayname" koanf:"displayname"`
	// Description is the summary shown in the console
	Description string `json:"description" koanf:"description"`
	// IconURL is the logo shown in the console
	IconURL string `json:"iconurl" koanf:"iconurl"`
}

// Client is a known application that connects through the OAuth server, listed for the console
type Client struct {
	// ClientID is the application's client_id, the URL of its client metadata document
	ClientID string `json:"clientid" koanf:"clientid"`
	// DisplayName is the name shown in the console
	DisplayName string `json:"displayname" koanf:"displayname"`
	// Description is the summary shown in the console
	Description string `json:"description" koanf:"description"`
	// IconURL is the logo shown in the console
	IconURL string `json:"iconurl" koanf:"iconurl"`
	// Apps are the names of the apps the client may request tokens for
	Apps []string `json:"apps" koanf:"apps"`
	// Modules are required on top of the app's modules, any one is enough, and none adds no requirement
	Modules []models.OrgModule `json:"modules" koanf:"modules"`
}

// appNamePattern is the shape of an app name
// secrets reach apps through env vars like CORE_AUTH_OAUTHSERVER_APPS_<NAME>_INTROSPECTIONSECRET, and the env loader turns _ into a path separator
var appNamePattern = regexp.MustCompile(`^[a-z0-9]+$`)

// Validate checks the apps and clients are consistent, so a misconfigured server fails at startup instead of on a request
func (c Config) Validate() error {
	if err := c.validateApps(); err != nil {
		return err
	}

	// with apps configured, a missing api app means every token is rejected by the API
	if _, ok := c.Apps[c.APIApp]; !ok && len(c.Apps) > 0 {
		return fmt.Errorf("%w: %q", ErrAPIAppMissing, c.APIApp)
	}

	return c.validateClients()
}

// validateApps checks every app has a usable name and resource, and that resources and secrets each identify one app
func (c Config) validateApps() error {
	resources := make(map[string]string, len(c.Apps))
	secrets := make(map[string]string, len(c.Apps))

	for name, app := range c.Apps {
		if !appNamePattern.MatchString(name) {
			return fmt.Errorf("%w: %q", ErrAppInvalidName, name)
		}

		if app.Resource == "" {
			return fmt.Errorf("%w: %q", ErrAppNoResource, name)
		}

		// a resource maps to exactly one app, so its modules and introspection secret are never ambiguous
		if other, dup := resources[app.Resource]; dup {
			return fmt.Errorf("%w: %q and %q", ErrAppDuplicateResource, name, other)
		}

		resources[app.Resource] = name

		// a secret identifies the calling resource server, so two apps sharing one would make the match arbitrary
		if app.IntrospectionSecret != "" {
			if other, dup := secrets[app.IntrospectionSecret]; dup {
				return fmt.Errorf("%w: %q and %q", ErrAppDuplicateSecret, name, other)
			}

			secrets[app.IntrospectionSecret] = name
		}

		if len(app.ExchangeTo) > 0 && app.IntrospectionSecret == "" {
			return fmt.Errorf("%w: %q", ErrAppExchangeNeedsSecret, name)
		}

		for _, target := range app.ExchangeTo {
			if _, ok := c.Apps[target]; !ok {
				return fmt.Errorf("%w: %q names %q", ErrAppUnknownExchangeTarget, name, target)
			}
		}
	}

	return nil
}

// validateClients checks every client has a unique clientid and only names configured apps
func (c Config) validateClients() error {
	clientIDs := make(map[string]string, len(c.Clients))

	for name, client := range c.Clients {
		if client.ClientID == "" {
			return fmt.Errorf("%w: %q", ErrClientNoClientID, name)
		}

		if other, dup := clientIDs[client.ClientID]; dup {
			return fmt.Errorf("%w: %q and %q", ErrClientDuplicateClientID, name, other)
		}

		clientIDs[client.ClientID] = name

		if len(client.Apps) == 0 {
			return fmt.Errorf("%w: %q", ErrClientNoApps, name)
		}

		for _, app := range client.Apps {
			if _, ok := c.Apps[app]; !ok {
				return fmt.Errorf("%w: %q names %q", ErrClientUnknownApp, name, app)
			}
		}
	}

	return nil
}

// ClientFor returns the registered client with the client_id
func (c Config) ClientFor(clientID string) (Client, bool) {
	for _, client := range c.Clients {
		if client.ClientID == clientID {
			return client, true
		}
	}

	return Client{}, false
}

// APIResource returns the resource URL of the API app, empty when it isn't configured
func (c Config) APIResource() string {
	return c.Apps[c.APIApp].Resource
}

// AppsInclude reports whether any of the named apps is served behind the resource
func (c Config) AppsInclude(names []string, resource string) bool {
	for _, name := range names {
		if app, ok := c.Apps[name]; ok && app.Resource == resource {
			return true
		}
	}

	return false
}

// AppForAuthorization returns the application whose introspection secret is presented as a bearer token in the Authorization header
func (c Config) AppForAuthorization(header string) (App, bool) {
	secret, ok := strings.CutPrefix(header, "Bearer ")
	if !ok {
		return App{}, false
	}

	return c.AppForIntrospectionSecret(secret)
}

// AppForIntrospectionSecret returns the application whose introspection secret matches, comparing every secret in constant time
func (c Config) AppForIntrospectionSecret(secret string) (App, bool) {
	var (
		match App
		found bool
	)

	for _, app := range c.Apps {
		if app.IntrospectionSecret != "" && subtle.ConstantTimeCompare([]byte(secret), []byte(app.IntrospectionSecret)) == 1 {
			match, found = app, true
		}
	}

	return match, found
}

// AllowedResources returns the resource URLs of every app, sorted
func (c Config) AllowedResources() []string {
	resources := make([]string, 0, len(c.Apps))
	for _, app := range c.Apps {
		resources = append(resources, app.Resource)
	}

	slices.Sort(resources)

	return resources
}

// AppForResource returns the application served behind a resource URL
func (c Config) AppForResource(resource string) (App, bool) {
	for _, app := range c.Apps {
		if app.Resource == resource {
			return app, true
		}
	}

	return App{}, false
}
