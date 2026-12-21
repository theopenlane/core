package route

import (
	"net/http"

	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
)

// registerCLIAuthorizeHandler registers the endpoint the CLI calls to start a browser based login
func registerCLIAuthorizeHandler(router *Router) error {
	config := Config{
		Path:         "/cli/authorize",
		Method:       http.MethodPost,
		Name:         "CLIAuthorize",
		Description:  "Register a pending CLI login with a PKCE S256 code challenge and a loopback redirect, and receive the console URL the user opens to approve it",
		Tags:         []string{"Authentication"},
		OperationID:  "CLIAuthorize",
		Security:     handlers.PublicSecurity,
		Middlewares:  *unauthenticatedEndpoint,
		RateLimit:    authFlowRateLimit,
		IncludeInOAS: true,
		Handler:      router.Handler.CLIAuthorizeHandler,
	}

	return router.AddV1HandlerRoute(config)
}

// registerCLIAuthorizeDecisionHandler registers the endpoint the console calls when the signed in user approves or denies a CLI login
func registerCLIAuthorizeDecisionHandler(router *Router) error {
	config := Config{
		Path:        "/cli/authorize/decision",
		Method:      http.MethodPost,
		Name:        "CLIAuthorizeDecision",
		Description: "Approve or deny a pending CLI login as the signed in user",
		Tags:        []string{"Authentication"},
		OperationID: "CLIAuthorizeDecision",
		Security:    handlers.AuthenticatedSecurity,
		Middlewares: *authenticatedEndpoint,
		RateLimit:   authFlowRateLimit,
		Handler:     router.Handler.CLIAuthorizeDecisionHandler,
	}

	return router.AddV1HandlerRoute(config)
}

// registerCLITokenHandler registers the endpoint the CLI calls to exchange its single use code for a session
func registerCLITokenHandler(router *Router) error {
	config := Config{
		Path:         "/cli/token",
		Method:       http.MethodPost,
		Name:         "CLIToken",
		Description:  "Exchange the single use code from an approved CLI login and the PKCE code verifier for access, refresh and session tokens",
		Tags:         []string{"Authentication"},
		OperationID:  "CLIToken",
		Security:     handlers.PublicSecurity,
		Middlewares:  *unauthenticatedEndpoint,
		RateLimit:    authFlowRateLimit,
		IncludeInOAS: true,
		Handler:      router.Handler.CLITokenHandler,
	}

	return router.AddV1HandlerRoute(config)
}
