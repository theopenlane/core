package route

import (
	"net/http"

	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
)

// registerAccessGrantTokenHandler registers the access grant token endpoint
func registerAccessGrantTokenHandler(router *Router) error {
	config := Config{
		Path:        "/trustcenter/auth/token",
		Method:      http.MethodPost,
		Name:        "CreateAccessGrantToken",
		Description: "Issue an API token for an active trust center access grant to the holder of a link sent for the grant",
		Tags:        []string{"trustcenter", "authentication"},
		OperationID: "CreateAccessGrantToken",
		Security:    handlers.AuthenticatedSecurity,
		Middlewares: *trustCenterEndpoint,
		RateLimit:   authFlowRateLimit,
		Handler:     router.Handler.CreateAccessGrantToken,
	}

	return router.AddUnversionedHandlerRoute(config)
}
