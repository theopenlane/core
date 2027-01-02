package route

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"

	coreconfig "github.com/theopenlane/core/v2/config"
	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
	authmw "github.com/theopenlane/core/v2/pkg/middleware/auth"
	"github.com/theopenlane/core/v2/pkg/middleware/cors"
	"github.com/theopenlane/core/v2/pkg/middleware/impersonation"
	"github.com/theopenlane/core/v2/pkg/middleware/mime"
	"github.com/theopenlane/core/v2/pkg/middleware/ratelimit"
	"github.com/theopenlane/core/v2/pkg/middleware/transaction"
)

// convertEchoPathToOpenAPI converts Echo's :param syntax to OpenAPI's {param} syntax
func convertEchoPathToOpenAPI(echoPath string) string {
	// Split the path into parts and convert :param to {param}
	parts := strings.Split(echoPath, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ":") {
			// Convert :param to {param}
			parts[i] = "{" + part[1:] + "}"
		}
	}

	return strings.Join(parts, "/")
}

// pathParamNames returns the parameter names present in an Echo-style path template
func pathParamNames(path string) map[string]bool {
	names := make(map[string]bool)

	for part := range strings.SplitSeq(path, "/") {
		if strings.HasPrefix(part, ":") {
			names[part[1:]] = true
		}
	}

	return names
}

// addPathParametersFromPattern extracts path parameters from Echo-style path and adds them to OpenAPI operation
func (r *Router) addPathParametersFromPattern(path string, operation *openapi3.Operation) {
	// Extract parameter names from Echo-style path (e.g., :id, :name)
	parts := strings.SplitSeq(path, "/")
	for part := range parts {
		if strings.HasPrefix(part, ":") {
			paramName := part[1:] // Remove the : prefix

			// Check if parameter already exists (e.g., from struct tags)
			exists := false

			if operation.Parameters != nil {
				for _, p := range operation.Parameters {
					if p.Value != nil && p.Value.Name == paramName && p.Value.In == "path" {
						exists = true
						break
					}
				}
			}

			// Only add if it doesn't already exist
			if !exists {
				// Add path parameter to the operation
				param := openapi3.NewPathParameter(paramName).
					WithSchema(openapi3.NewStringSchema()).
					WithDescription(fmt.Sprintf("Path parameter: %s", paramName))
				operation.AddParameter(param)
			}
		}
	}
}

var (
	// baseMW includes the basic middleware, which includes the transaction middleware and recovery middleware, most endpoints will not use this, but use `mw` instead
	baseMW = []echo.MiddlewareFunc{}
	// mw is the default middleware that is applied to all routes, it includes the transaction middleware and any additional middleware (including csrf)
	// this is used for most routes that are not authenticated or restricted
	mw = []echo.MiddlewareFunc{}
	// authMW is the middleware that is used on authenticated routes, it includes the transaction middleware, the auth middleware, and any additional middleware after the auth middleware
	authMW = []echo.MiddlewareFunc{}
	// questionnaireMW is authMW that also accepts anonymous questionnaire respondents
	questionnaireMW = []echo.MiddlewareFunc{}
	// trustCenterMW is authMW that also accepts anonymous trust center visitors
	trustCenterMW = []echo.MiddlewareFunc{}
	// tfaEnrollmentMW is authMW that also accepts enrollment-only sessions
	tfaEnrollmentMW = []echo.MiddlewareFunc{}
)

// Middleware Semantic Names for better readability
var (
	// authenticatedEndpoint for endpoints requiring authentication
	authenticatedEndpoint = &authMW
	// questionnaireEndpoint for authenticated endpoints that also serve anonymous questionnaire respondents
	questionnaireEndpoint = &questionnaireMW
	// trustCenterEndpoint for authenticated endpoints that also serve anonymous trust center visitors
	trustCenterEndpoint = &trustCenterMW
	// tfaEnrollmentEndpoint for authenticated endpoints that also serve callers still enrolling in two factor authentication
	tfaEnrollmentEndpoint = &tfaEnrollmentMW
	// publicEndpoint for standard public endpoints
	publicEndpoint = &mw
	// unauthenticatedEndpoint for basic endpoints with minimal middleware
	unauthenticatedEndpoint = &baseMW
)

// Router is a struct that holds the echo router, the OpenAPI schema, and the handler - it's a way to group these components together
type Router struct {
	// Echo is the underlying Echo router instance.
	Echo *echo.Echo
	// OAS is the OpenAPI spec being assembled.
	OAS *openapi3.T
	// Handler provides the HTTP handlers wired into routes.
	Handler *handlers.Handler
	// StartConfig holds Echo start configuration.
	StartConfig *echo.StartConfig
	// LocalFilePath points to static file roots for local assets.
	LocalFilePath string
	// Logger is the Echo logger used by the router.
	Logger *echo.Logger
	// SchemaRegistry registers and resolves OpenAPI schemas.
	SchemaRegistry handlers.SchemaRegistry
	// RateLimits holds the per-tier rate limiter settings applied to routes that declare a tier
	RateLimits coreconfig.RatelimitTiers
	// DefaultRateLimit is the shared rate limiter applied to routes that do not declare a tier, empty when disabled
	DefaultRateLimit []echo.MiddlewareFunc
	// SpecInstances maps qualified model type names to instances for schema reflection; populated
	// from the generated instances file, only in spec-build mode
	SpecInstances map[string]any
	// SpecTypes accumulates every model type name the analyzed handlers need, used by the instance
	// emitter and to detect missing instances after registration
	SpecTypes map[string]bool
	// Inventory registers config-gated routes regardless of handler configuration; only route inventory generation sets it
	Inventory bool
}

// VersionOne returns a new echo group for version 1 of the API
func (r *Router) VersionOne() *echo.Group {
	return r.Echo.Group("v1")
}

// VersionTwo returns a new echo group for version 2 of the API - lets anticipate the future
func (r *Router) VersionTwo() *echo.Group {
	return r.Echo.Group("v2")
}

// Base returns the base echo group - no "version" prefix for the router group
func (r *Router) Base() *echo.Group {
	return r.Echo.Group("")
}

// Config holds the configuration for a route with automatic OpenAPI registration
type Config struct {
	// Path is the route path pattern.
	Path string
	// Method is the HTTP method for the route.
	Method string
	// Name is the OpenAPI summary for the route.
	Name string
	// Description is the OpenAPI description for the route.
	Description string
	// Tags are the OpenAPI tags for grouping.
	Tags []string
	// OperationID is the OpenAPI operation ID.
	OperationID string
	// Security defines OpenAPI security requirements for the route.
	Security *openapi3.SecurityRequirements
	// Middlewares are applied before the handler.
	Middlewares []echo.MiddlewareFunc
	// RateLimit applies a dedicated per-route rate limiter ahead of the route middleware when set and enabled;
	// routes that leave it unset are covered by the router's default rate limiter instead
	RateLimit *ratelimit.Config
	// Handler is the handler function wired into the route.
	Handler func(echo.Context) error
	// IncludeInOAS publishes this route in the OpenAPI specification. The
	// published surface is opt-in: only routes explicitly intended for
	// external consumers are documented, everything else stays private.
	IncludeInOAS bool
	// PublicCORS serves the route with a wildcard, credential-less CORS policy, for fully public
	// token-authorized endpoints called cross-origin from arbitrary domains (e.g. trust centers);
	// only supported for static paths (no path parameters)
	PublicCORS bool
}

// rateLimitedMiddlewares prepends exactly one rate limiter to the configured middleware so it runs ahead of
// authentication and handler work: a route that declares a tier is governed solely by that tier (no limiter when the
// tier is neither enabled nor in dry-run mode), and a route without one falls back to the router's default limiter
func (r *Router) rateLimitedMiddlewares(config Config) []echo.MiddlewareFunc {
	switch {
	case config.RateLimit == nil:
		return append(slices.Clone(r.DefaultRateLimit), config.Middlewares...)
	case config.RateLimit.Enabled || config.RateLimit.DryRun:
		return append([]echo.MiddlewareFunc{ratelimit.RateLimiterWithConfig(config.RateLimit)}, config.Middlewares...)
	default:
		return config.Middlewares
	}
}

// AddV1HandlerRoute adds a route to the v1 group and, in spec-build mode, its derived operation
func (r *Router) AddV1HandlerRoute(config Config) error {
	if err := r.buildOperation(config, "/v1"+config.Path); err != nil {
		return err
	}

	route := echo.Route{
		Name:        config.Name,
		Method:      config.Method,
		Path:        config.Path,
		Middlewares: r.rateLimitedMiddlewares(config),
		Handler:     config.Handler,
	}

	// Add route to echo router
	grp := r.VersionOne()

	_, err := grp.AddRoute(route)
	if err != nil {
		return err
	}

	if config.PublicCORS {
		cors.RegisterPublicPath("/v1" + config.Path)
	}

	return nil
}

// buildOperation derives the route's OpenAPI operation from the handler source and adds it to the
// spec; it only runs in spec-build mode (OAS set, which only spec generation does) for published
// routes — at runtime the served spec is the pre-generated embedded artifact
func (r *Router) buildOperation(config Config, specPath string) error {
	if r.OAS == nil || !config.IncludeInOAS {
		return nil
	}

	operation := openapi3.NewOperation()
	operation.Summary = config.Name
	operation.Description = config.Description
	operation.Tags = config.Tags
	operation.OperationID = config.OperationID

	if config.Security != nil {
		operation.Security = config.Security
	}

	analysis, err := handlers.AnalyzeHandler(config.Handler)
	if err != nil {
		return fmt.Errorf("%s: %w", config.OperationID, err)
	}

	if analysis.Request != "" {
		r.SpecTypes[analysis.Request] = true

		if instance, ok := r.SpecInstances[analysis.Request]; ok {
			handlers.RegisterParameters(operation, instance, pathParamNames(config.Path))

			if config.Method != http.MethodGet {
				if err := handlers.RegisterRequestBody(operation, r.SchemaRegistry, instance); err != nil {
					return fmt.Errorf("%s: %w", config.OperationID, err)
				}
			}
		}
	}

	if err := r.registerResponses(config, operation, analysis); err != nil {
		return err
	}

	// Add path parameters from the path pattern if not already derived from the request model
	r.addPathParametersFromPattern(config.Path, operation)

	// Add operation to OpenAPI schema (convert Echo path syntax to OpenAPI syntax)
	r.OAS.AddOperation(convertEchoPathToOpenAPI(specPath), config.Method, operation)

	return nil
}

// registerResponses adds the analyzed responses to the operation: success payloads with schemas,
// redirects, error statuses, and statuses produced by route middleware rather than handler code
// (401 for authenticated routes, 429 for rate limited routes); a 500 is always registered since
// any endpoint can fail internally
func (r *Router) registerResponses(config Config, operation *openapi3.Operation, analysis *handlers.HandlerAnalysis) error {
	statuses := analysis.Responses

	if config.Security != nil && len(*config.Security) > 0 {
		statuses[http.StatusUnauthorized] = handlers.ResponseShape{}
	}

	if config.RateLimit != nil && config.RateLimit.Enabled {
		statuses[http.StatusTooManyRequests] = handlers.ResponseShape{}
	}

	statuses[http.StatusInternalServerError] = handlers.ResponseShape{}

	for status, shape := range statuses {
		switch {
		case status >= http.StatusBadRequest:
			operation.AddResponse(status, handlers.NewErrorResponse(status))
		case status == http.StatusFound:
			operation.AddResponse(status, handlers.RedirectResponse())
		case shape.Type != "":
			r.SpecTypes[shape.Type] = true

			if instance, ok := r.SpecInstances[shape.Type]; ok {
				if err := handlers.RegisterSuccessResponse(operation, r.SchemaRegistry, status, instance); err != nil {
					return fmt.Errorf("%s: %w", config.OperationID, err)
				}
			}
		default:
			operation.AddResponse(status, contentResponse(status, shape.ContentType))
		}
	}

	return nil
}

// contentResponse builds a schema-less response for the given status and media type; payloads the
// analysis could not type get a description-only response
func contentResponse(status int, contentType string) *openapi3.Response {
	response := openapi3.NewResponse().WithDescription(http.StatusText(status))

	switch contentType {
	case "":
		return response
	case "application/json":
		return response.WithContent(openapi3.NewContentWithSchema(openapi3.NewObjectSchema(), []string{contentType}))
	default:
		return response.WithContent(openapi3.NewContentWithSchema(openapi3.NewStringSchema(), []string{contentType}))
	}
}

// AddUnversionedHandlerRoute adds a route to the base group and, in spec-build mode, its derived operation
func (r *Router) AddUnversionedHandlerRoute(config Config) error {
	if err := r.buildOperation(config, config.Path); err != nil {
		return err
	}

	route := echo.Route{
		Name:        config.Name,
		Method:      config.Method,
		Path:        config.Path,
		Middlewares: r.rateLimitedMiddlewares(config),
		Handler:     config.Handler,
	}

	// Add route to echo router
	grp := r.Base()

	_, err := grp.AddRoute(route)
	if err != nil {
		return err
	}

	if config.PublicCORS {
		cors.RegisterPublicPath(config.Path)
	}

	return nil
}

// RegisterRoutes with the echo routers - Router is defined within openapi.go
func RegisterRoutes(router *Router) error {
	// base middleware for all routes that does not included additional middleware
	baseMW = baseMiddleware(router)
	// Middleware for authenticated endpoints
	authMW = authMiddleware(router)
	questionnaireMW = authMiddleware(router, auth.CapQuestionnaireAnonymous)
	trustCenterMW = authMiddleware(router, auth.CapTrustCenterAnonymous)
	tfaEnrollmentMW = tfaEnrollmentMiddleware(router)
	// Default middleware for other routes which includes additional middleware
	mw = defaultMiddleware(router)

	// per-route rate limiter tiers resolved from the configured settings
	authRateLimit = router.RateLimits.Auth.Config()
	emailRateLimit = router.RateLimits.Email.Config()
	authFlowRateLimit = router.RateLimits.AuthFlow.Config()
	publicStaticRateLimit = router.RateLimits.PublicStatic.Config()
	anonymousRateLimit = router.RateLimits.Anonymous.Config()
	webhookRateLimit = router.RateLimits.Webhook.Config()

	// routeHandlers that take the router and handler as input
	routeHandlers := []any{
		registerReadinessHandler,
		registerForgotPasswordHandler,
		registerVerifyHandler,
		registerResetPasswordHandler,
		registerResendEmailHandler,
		registerRegisterHandler,
		registerVerifySubscribeHandler,
		registerUnsubscribeHandler,
		registerRefreshHandler,
		registerLogoutHandler,
		registerJwksWellKnownHandler,
		registerOpenIDConfigurationHandler,
		registerOAuthServerHandlers,
		registerInviteHandler,
		registerJoinRequestHandler,
		registerJoinableOrganizationsHandler,
		registerGithubLoginHandler,
		registerGithubCallbackHandler,
		registerGoogleLoginHandler,
		registerGoogleCallbackHandler,
		registerWebauthnRegistrationHandler,
		registerWebauthnVerificationsHandler,
		registerWebauthnAuthenticationHandler,
		registerWebauthnAuthVerificationHandler,
		registerUserInfoHandler,
		registerOAuthRegisterHandler,
		registerOnboardingQuestionsHandler,
		registerIntegrationAuthStartHandler,
		registerIntegrationAuthCallbackHandler,
		registerStaticWebhookRoutes,
		registerIntegrationProvidersHandler,
		registerIntegrationConfigHandler,
		registerIntegrationDisconnectHandler,
		registerIntegrationOperationHandler,
		registerIntegrationHealthHandler,
		registerSwitchRoute,
		registerLivenessHandler,
		registerSecurityTxtHandler,
		registerRobotsHandler,
		registerFaviconHandler,
		registerOpenAPIHandler,
		registerLoginHandler,
		registerLogin2FAHandler,
		registerLoginConfirmHandler,
		registerAccountAccessHandler,
		registerAccountRolesHandler,
		registerAccountRolesMeHandler,
		registerAccountRolesOrganizationHandler,
		registerAccountFeaturesHandler,
		register2faHandler,
		registerExampleCSVHandler,
		registerWebAuthnWellKnownHandler,
		registerCSRFHandler,
		registerWebfingerHandler,
		registerSSOLoginHandler,
		registerSSOTestHandler,
		registerSSOTestCallbackHandler,
		registerSSOInitiateHandler,
		registerSSOCallbackHandler,
		registerSSOTokenAuthorizeHandler,
		registerCLIAuthorizeHandler,
		registerCLIAuthorizeDecisionHandler,
		registerCLITokenHandler,
		registerTrustCenterAnonymousJWTHandler,
		registerAccessGrantTokenHandler,
		registerAccessRecordRequestHandler,
		registerAccessRecordDownloadHandler,
		registerQuestionnaireHandler,
		registerQuestionnaireSubmitHandler,
		registerResendQuestionnaireHandler,
		registerStartImpersonationHandler,
		registerEndImpersonationHandler,
		registerSupportCallbackHandler,
		registerProductCatalogHandler,
		registerFileDownloadHandler,
		registerSCIMRoutes,
		registerEmailTestSendHandler,
		registerScopesHandler,
		registerOrganizationRolesHandler,
		registerRolesHandler,
		registerMSFTIdentityWellKnownHandler,

		// JOB Runners
		// TODO(adelowo): at some point in the future, maybe we should extract these into
		// it's own service/binary
	}

	if router.Inventory || router.Handler.CloudflareConfig.Enabled {
		routeHandlers = append(routeHandlers, registerCloudflareSnapshotHandler)
	}

	// Register the Stripe webhook endpoint only when the entitlements
	// client has been configured. This ensures the server can run without
	// requiring Stripe credentials or webhook support
	if router.Inventory || (router.Handler != nil && router.Handler.Entitlements != nil) {
		routeHandlers = append(routeHandlers, registerWebhookHandler)
	}

	if router.LocalFilePath != "" {
		routeHandlers = append(routeHandlers, registerUploadsHandler)
	}

	// Register the storage worker callbacks only when storage links are enabled and the forwarder secret is configured
	if router.Inventory || (router.Handler.ObjectStore != nil && router.Handler.ObjectStore.Links().Enabled && router.Handler.ForwarderSecret != "") {
		routeHandlers = append(routeHandlers,
			registerShareLinkResolveHandler,
			registerShareLinkCodeHandler,
			registerShareLinkVerifyHandler,
			registerShareLinkConsumeHandler,
			registerFileAuthorizeHandler,
		)
	}

	for _, route := range routeHandlers {
		if err := route.(func(*Router) error)(router); err != nil {
			return err
		}
	}

	return nil
}

// baseMiddleware returns the base middleware for the router, which includes the transaction middleware
// this isn't used directly in the router register, instead its combined with other middleware functions below
// to include the additional middleware
func baseMiddleware(router *Router) []echo.MiddlewareFunc {
	mw := []echo.MiddlewareFunc{}

	// add transaction middleware
	transactionConfig := transaction.Client{
		EntDBClient: router.Handler.DBClient,
	}

	mimeMiddleware := mime.NewWithConfig(mime.Config{DefaultContentType: httpsling.ContentTypeJSONUTF8})

	return append(mw, mimeMiddleware, transactionConfig.Middleware)
}

// authMiddleware returns the middleware for the router that is used on authenticated routes
// it includes the transaction middleware, the auth middleware, and any additional middleware
// after the auth middleware; enrollment-only sessions are rejected
func authMiddleware(router *Router, allowedAnonymous ...auth.Capability) []echo.MiddlewareFunc {
	return callerMiddleware(router, authmw.BlockAnonymous(allowedAnonymous...), authmw.BlockTFAEnrollmentRequired())
}

// tfaEnrollmentMiddleware returns the authenticated route middleware that also admits enrollment-only sessions
func tfaEnrollmentMiddleware(router *Router) []echo.MiddlewareFunc {
	return callerMiddleware(router, authmw.BlockAnonymous())
}

// callerMiddleware builds the authenticated route middleware with the given caller gates placed after authentication
func callerMiddleware(router *Router, gates ...echo.MiddlewareFunc) []echo.MiddlewareFunc {
	mw := baseMW
	// add the impersonation middleware to identify and validate impersonated requests
	mw = append(mw, impersonationMiddleware(router))
	// add the auth middleware
	mw = append(mw, router.Handler.AuthMiddleware...)
	// reject callers the route does not serve (anonymous, enrollment-only)
	mw = append(mw, gates...)
	// add system admin user context middleware (after auth, so we know if user is system admin)
	mw = append(mw, impersonation.SystemAdminUserContextMiddleware())
	// append any additional middleware after the auth middleware (includes csrf)
	return append(mw, router.Handler.AdditionalMiddleware...)
}

// impersonationMiddleware returns the middleware for the router that is used on
// authenticated routes. it identifies impersonated requests and the user impersonating
// and checks access
func impersonationMiddleware(router *Router) echo.MiddlewareFunc {
	mw := impersonation.New(router.Handler.TokenManager, router.Handler.SupportAccessConfig.SubjectID, router.Handler.SupportAccessConfig.DisplayName)
	return mw.Process
}

// defaultMiddleware returns the default middleware for the router to be used
// on all unauthenticated + unrestricted routes
func defaultMiddleware(router *Router) []echo.MiddlewareFunc {
	mw := baseMW
	// this is the default middleware that is applied to all routes
	// it includes the transaction middleware and any additional middleware (includes csrf)
	return append(mw, router.Handler.AdditionalMiddleware...)
}
