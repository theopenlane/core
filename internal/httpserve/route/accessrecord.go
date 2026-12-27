package route

import (
	"net/http"

	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
)

// registerAccessRecordRequestHandler registers the endpoint a trust center visitor asks for the record of their own access through
func registerAccessRecordRequestHandler(router *Router) error {
	config := Config{
		Path:        "/trustcenter/access-record/request",
		Method:      http.MethodPost,
		Name:        "RequestAccessRecord",
		Description: "Email the link to the record of its own trust center access to an address of a federal agency the trust center holds access events for",
		Tags:        []string{"trustcenter"},
		OperationID: "RequestAccessRecord",
		Security:    handlers.AuthenticatedSecurity,
		Middlewares: *trustCenterEndpoint,
		RateLimit:   emailRateLimit,
		Handler:     router.Handler.RequestAccessRecord,
	}

	return router.AddUnversionedHandlerRoute(config)
}

// registerAccessRecordDownloadHandler registers the endpoint that returns the record of access to the holder of a link sent for it or of an access credential of a federal agency address
func registerAccessRecordDownloadHandler(router *Router) error {
	config := Config{
		Path:        "/trustcenter/access-record",
		Method:      http.MethodGet,
		Name:        "DownloadAccessRecord",
		Description: "Return the trust center access events of the email address of the caller, who holds the link sent for the record or an API token of a federal agency address",
		Tags:        []string{"trustcenter"},
		OperationID: "DownloadAccessRecord",
		Security:    handlers.AuthenticatedSecurity,
		Middlewares: *trustCenterEndpoint,
		RateLimit:   authFlowRateLimit,
		Handler:     router.Handler.DownloadAccessRecord,
	}

	return router.AddUnversionedHandlerRoute(config)
}
