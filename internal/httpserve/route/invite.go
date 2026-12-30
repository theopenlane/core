package route

import (
	"net/http"

	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
)

// registerInviteHandler registers the invite handler
func registerInviteHandler(router *Router) error {
	config := Config{
		Path:         "/invite",
		Method:       http.MethodGet,
		Name:         "OrganizationInviteAccept",
		Description:  "Accept an organization invitation",
		Tags:         []string{"Invites"},
		OperationID:  "OrganizationInviteAccept",
		IncludeInOAS: true,
		Security:     handlers.AuthenticatedSecurity,
		Middlewares:  *authenticatedEndpoint,
		Handler:      router.Handler.OrganizationInviteAccept,
	}

	return router.AddV1HandlerRoute(config)
}

// registerJoinRequestHandler registers the handler a signed in user asks to join an organization with
func registerJoinRequestHandler(router *Router) error {
	config := Config{
		Path:         "/join-requests",
		Method:       http.MethodPost,
		Name:         "JoinRequest",
		Description:  "Ask to join an organization that accepts requests from the user's email domain; every request requires approval",
		Tags:         []string{"Invites"},
		OperationID:  "JoinRequestHandler",
		IncludeInOAS: true,
		Security:     handlers.AuthenticatedSecurity,
		Middlewares:  *authenticatedEndpoint,
		RateLimit:    authRateLimit,
		Handler:      router.Handler.JoinRequestHandler,
	}

	return router.AddV1HandlerRoute(config)
}

// registerJoinableOrganizationsHandler registers the handler listing organizations the signed in user may ask to join
func registerJoinableOrganizationsHandler(router *Router) error {
	config := Config{
		Path:         "/join-requests/organizations",
		Method:       http.MethodGet,
		Name:         "JoinableOrganizations",
		Description:  "List the organizations that accept requests to join from the user's email domain",
		Tags:         []string{"Invites"},
		OperationID:  "JoinableOrganizationsHandler",
		IncludeInOAS: true,
		Security:     handlers.AuthenticatedSecurity,
		Middlewares:  *authenticatedEndpoint,
		RateLimit:    authRateLimit,
		Handler:      router.Handler.JoinableOrganizationsHandler,
	}

	return router.AddV1HandlerRoute(config)
}
