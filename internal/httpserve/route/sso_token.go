package route

import (
	"net/http"

	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
)

// registerSSOTokenAuthorizeHandler registers the SSO token authorize endpoint.
func registerSSOTokenAuthorizeHandler(router *Router) error {
	config := Config{
		Path:        "/sso/token/authorize",
		Method:      http.MethodPost,
		Name:        "SSOTokenAuthorize",
		Description: "Authorize SSO token request",
		Tags:        []string{"sso"},
		OperationID: "SSOTokenAuthorize",
		Security:    handlers.AuthenticatedSecurity,
		Middlewares: *authenticatedEndpoint,
		RateLimit:   authFlowRateLimit,
		Handler:     router.Handler.SSOTokenAuthorizeHandler,
	}

	return router.AddV1HandlerRoute(config)
}
