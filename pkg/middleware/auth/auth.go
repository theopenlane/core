package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog"
	echo "github.com/theopenlane/echox"

	"github.com/theopenlane/utils/rout"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/iam/tokens"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	api "github.com/theopenlane/core/common/openapi"

	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/apitoken"
	"github.com/theopenlane/core/v2/internal/ent/generated/organizationsetting"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/personalaccesstoken"
	"github.com/theopenlane/core/v2/internal/ent/generated/predicate"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	"github.com/theopenlane/core/v2/internal/oauthserver"
	"github.com/theopenlane/core/v2/internal/ssoenforcement"
	"github.com/theopenlane/core/v2/pkg/metrics"
	"github.com/theopenlane/core/v2/pkg/permissioncache"
	sso "github.com/theopenlane/core/v2/pkg/ssoutils"
	"github.com/theopenlane/logx"
)

// These are stored here, instead of iam because they are specific
// to the openlane core service setup, other services could define different object
// type and ids in particular
const (
	// SystemObject type for FGA authorization
	SystemObject = "system"
	// SystemObjectID for FGA authorization
	SystemObjectID = "openlane_core"
)

// SessionSkipperFunc is the function that determines if the session check should be skipped
// due to the request being token auth request
var SessionSkipperFunc = func(c echo.Context) bool {
	return auth.GetAuthTypeFromEchoContext(c) != auth.JWTAuthentication
}

// SessionFallbackUserID resolves the authenticated caller to mint a session for when the request carries none
var SessionFallbackUserID = func(ctx context.Context) (string, bool) {
	if _, ok := auth.IsImpersonatedCallerContext(ctx); ok {
		return "", false
	}

	subjectID, err := auth.GetSubjectIDFromContext(ctx)

	return subjectID, err == nil
}

// AuthenticateSkipperFuncForImpersonation determines whether Authenticate middleware should be skipped
// based on the presence of impersonation token
var AuthenticateSkipperFuncForImpersonation = func(c echo.Context) bool {
	caller, ok := auth.CallerFromContext(c.Request().Context())

	skip := ok && caller.IsImpersonated()

	if skip {
		logx.FromContext(c.Request().Context()).Debug().Str("user_id", caller.SubjectID).Msg("skipping authentication for impersonated user")
	}

	return skip
}

// AuthenticateSkipperFuncForWebsockets determines whether Authenticate middleware should be skipped for websocket upgrades
var AuthenticateSkipperFuncForWebsockets = func(c echo.Context) bool {
	return websocket.IsWebSocketUpgrade(c.Request())
}

// Authenticate is a middleware function that is used to authenticate requests - it is not applied to all routes so be cognizant of that
func Authenticate(conf *Options) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			// if skipper function returns true, skip this middleware
			if conf.Skipper(c) {
				return next(c)
			}

			// execute any before functions
			if conf.BeforeFunc != nil {
				conf.BeforeFunc(c)
			}

			validator, err := conf.Validator()
			if err != nil {
				return unauthorized(c, err, conf, validator)
			}

			if err := AuthenticateRequest(c, conf, validator); err != nil {
				if isOAuthAccessDenied(err) {
					return c.JSON(http.StatusForbidden, rout.ErrorResponse(err))
				}

				return unauthorized(c, err, conf, validator)
			}

			return next(c)
		}
	}
}

// AuthenticateRequest authenticates the credential on the request and stores the caller on the request context
func AuthenticateRequest(c echo.Context, conf *Options, validator tokens.Validator) error {
	// Create a reauthenticator function to handle refresh tokens if they are provided.
	reauthenticate := Reauthenticate(conf, validator)

	// Get access token from the request, if not available then attempt to refresh
	// using the refresh token cookie.
	bearerToken, err := auth.GetBearerToken(c)
	if err != nil {
		switch {
		case errors.Is(err, ErrNoAuthorization):
			if bearerToken, err = reauthenticate(c); err != nil {
				return err
			}
		default:
			return err
		}
	}

	var (
		caller *auth.Caller
		id     string
	)

	reqCtx := logx.SeedContext(c.Request().Context())
	c.SetRequest(c.Request().WithContext(reqCtx))
	requestLogger := logx.FromContext(reqCtx)

	switch getTokenType(bearerToken) {
	case oauthAccessTokenAuthentication:
		token, held, err := redeemOAuthAccessToken(reqCtx, conf, bearerToken)
		if err != nil {
			return err
		}

		if held {
			return authenticateAccessGrantToken(c, conf, token)
		}

		var grant oauthserver.CallerGrant

		caller, grant, err = checkOAuthAccessToken(reqCtx, conf, token)
		if err != nil {
			return err
		}

		if err := enforceOAuthAccess(c, grant); err != nil {
			return err
		}

		// privacy rules read the grant from the context
		c.SetRequest(c.Request().WithContext(oauthserver.WithCallerGrant(c.Request().Context(), grant)))
	case auth.PATAuthentication, auth.APITokenAuthentication:
		caller, id, err = checkToken(reqCtx, conf, bearerToken, auth.GetOrganizationContextHeader(c))
		if err != nil {
			return err
		}
	default:
		claims, err := validator.VerifyWithContext(reqCtx, bearerToken)
		if err != nil {
			return err
		}

		if strings.HasPrefix(claims.UserID, "anon_") {
			if !conf.AllowAnonymous {
				return ErrAnonymousAccessNotAllowed
			}

			// derive the anonymous caller type from the scope claim that the token
			// carries, not from a naming convention on the user id. A valid anonymous
			// token carries exactly one of a trust center id or an assessment id
			switch {
			case claims.TrustCenterID != "" && claims.AssessmentID == "":
				if !WorkerTrustSecretPresented(c.Request(), conf.trustCenterWorkerTrustEnabled, conf.trustCenterWorkerTrustSecret) {
					return ErrTrustCenterWorkerRequired
				}

				subjectID := signedRequestGrantSubject(reqCtx, conf, claims)

				if err := verifyAccessGrant(reqCtx, conf, claims); err != nil {
					return err
				}

				ctx := auth.WithCaller(c.Request().Context(), auth.NewTrustCenterCaller(claims.OrgID, subjectID, "Anonymous User", claims.Email))
				ctx = auth.ActiveTrustCenterIDKey.Set(ctx, claims.TrustCenterID)
				c.SetRequest(c.Request().WithContext(ctx))
			case claims.AssessmentID != "" && claims.TrustCenterID == "":
				ctx := auth.WithCaller(c.Request().Context(), auth.NewQuestionnaireCaller(claims.OrgID, claims.UserID, "Anonymous User", claims.Email))
				ctx = auth.ActiveAssessmentIDKey.Set(ctx, claims.AssessmentID)
				ctx = auth.ActiveAssessmentPreviewKey.Set(ctx, claims.AssessmentPreview)

				if id := claims.CampaignID; id != "" {
					ctx = auth.ActiveCampaignIDKey.Set(ctx, id)
				}

				c.SetRequest(c.Request().WithContext(ctx))
			default:
				// a token with neither or both scope claims is malformed and must not
				// be granted any anonymous capability
				return ErrAnonymousAccessNotAllowed
			}

			// Record anonymous JWT authentication
			metrics.RecordAuthentication(metrics.AuthTypeJWTAnonymous)

			return nil
		}

		// Add claims to context for use in downstream processing and continue handlers
		caller, err = createCallerFromClaims(reqCtx, conf, claims, auth.JWTAuthentication)
		if err != nil {
			return err
		}

		ctx := auth.WithRefreshToken(c.Request().Context(), bearerToken)
		c.SetRequest(c.Request().WithContext(ctx))
	}

	metrics.RecordAuthentication(caller.AuthenticationType.String())

	c.SetRequest(c.Request().WithContext(auth.WithCaller(c.Request().Context(), caller)))

	if conf.RedisClient != nil {
		permissioncache.SetCacheContext(c, conf.RedisClient)
	}

	// add the user and org ID to the logger context
	requestLogger.UpdateContext(func(c zerolog.Context) zerolog.Context {
		return c.Str("user_id", caller.SubjectID).
			Strs("org_id", caller.OrganizationIDs)
	})

	return updateLastUsedFunc(c.Request().Context(), conf.DBClient, caller, id)
}

// AuthenticateTransport authenticates a websocket transport init payload and returns the authenticated caller
func AuthenticateTransport(ctx context.Context, initPayload transport.InitPayload, authOptions *Options) (*auth.Caller, error) {
	bearerToken, err := auth.GetBearerTokenFromWebsocketRequest(initPayload)
	if err != nil {
		logx.FromContext(ctx).Info().Str("error", err.Error()).Msg("failed to get bearer token from websocket init payload")

		return nil, ErrUnableToAuthenticateTransport
	}

	validator, err := authOptions.Validator()
	if err != nil {
		return nil, err
	}

	claims, err := validator.VerifyWithContext(ctx, bearerToken)
	if err != nil {
		logx.FromContext(ctx).Info().Str("error", err.Error()).Msg("failed to verify token in websocket init payload")

		return nil, ErrUnableToAuthenticateTransport
	}

	return createCallerFromClaims(ctx, authOptions, claims, auth.JWTAuthentication)
}

// getTokenType returns the authentication type based on the bearer token
// this is used to determine if the token is a personal access token or an API token
// the default is JWT authentication
func getTokenType(bearerToken string) auth.AuthenticationType {
	switch {
	case iamoauth.IsAccessToken(bearerToken):
		return oauthAccessTokenAuthentication
	case strings.HasPrefix(bearerToken, "tola_"):
		return auth.APITokenAuthentication
	case strings.HasPrefix(bearerToken, "tolp_"):
		return auth.PATAuthentication
	}

	return auth.JWTAuthentication
}

// updateLastUsed updates the last used time for the token depending on the authentication type
func updateLastUsed(ctx context.Context, dbClient *ent.Client, caller *auth.Caller, tokenID string) error {
	// oauth access tokens have no token id here, their usage is tracked on the grant in checkOAuthAccessToken
	if tokenID == "" {
		return nil
	}

	logger := logx.FromContext(ctx)
	switch caller.AuthenticationType {
	case auth.PATAuthentication:
		// allow the request, we know the user has access to the token, no need to check
		internalCtx := auth.WithInternalOperationContext(ctx)
		if err := dbClient.PersonalAccessToken.UpdateOneID(tokenID).SetLastUsedAt(time.Now()).Exec(internalCtx); err != nil {
			logger.Error().Err(err).Msg("unable to update last used time for personal access token")

			return err
		}
	case auth.APITokenAuthentication:
		// allow the request, we know the user has access to the token, no need to check
		internalCtx := auth.WithInternalOperationContext(ctx)
		if err := dbClient.APIToken.UpdateOneID(tokenID).SetLastUsedAt(time.Now()).Exec(internalCtx); err != nil {
			logger.Error().Err(err).Msg("unable to update last used time for API token")

			return err
		}
	}

	return nil
}

// Reauthenticate is a middleware helper that can use refresh tokens in the echo context
// to obtain a new access token. If it is unable to obtain a new valid access token,
// then an error is returned and processing should stop.
func Reauthenticate(conf *Options, validator tokens.Validator) func(c echo.Context) (string, error) {
	// If no reauthenticator is available on the configuration, always return an error.
	if conf.reauth == nil {
		return func(_ echo.Context) (string, error) {
			return "", ErrRefreshDisabled
		}
	}

	// If the reauthenticator is available, return a function that utilizes it.
	return func(c echo.Context) (string, error) {
		// Get the refresh token from the cookies or the headers of the request.
		refreshToken, err := auth.GetRefreshToken(c)
		if err != nil {
			return "", err
		}

		// Check to ensure the refresh token is still valid.
		if _, err = validator.Verify(refreshToken); err != nil {
			return "", err
		}

		// Reauthenticate using the refresh token.
		req := &api.RefreshRequest{RefreshToken: refreshToken}

		reply, err := conf.reauth.Refresh(c.Request().Context(), req)
		if err != nil {
			return "", err
		}

		// Set the new access and refresh cookies
		auth.SetAuthCookies(c.Response().Writer, reply.AccessToken, reply.RefreshToken, *conf.CookieConfig)

		return reply.AccessToken, nil
	}
}

// createCallerFromClaims creates a Caller directly from the JWT claims provided
func createCallerFromClaims(ctx context.Context, opts *Options, claims *tokens.Claims, authType auth.AuthenticationType) (*auth.Caller, error) {
	// if this is the support user, just return a new caller for that
	if opts.supportSubjectID != "" && claims.UserID == opts.supportSubjectID {
		return auth.NewOrgSupportCaller(claims.OrgID, claims.UserID, opts.supportName, opts.supportEmail), nil
	}

	// get the user ID from the claims
	// no caller exists yet, internal read lets the user lookup pass the user filter
	user, err := opts.DBClient.User.Get(auth.WithInternalReadContext(ctx), claims.UserID)
	if err != nil {
		return nil, err
	}

	systemAdmin, err := isSystemAdminFunc(ctx, opts.DBClient, user.ID, auth.UserSubjectType)
	if err != nil {
		return nil, err
	}

	caller := &auth.Caller{
		SubjectID:             user.ID,
		SubjectName:           getSubjectName(user),
		SubjectEmail:          user.Email,
		OrganizationID:        claims.OrgID,
		OrganizationIDs:       []string{claims.OrgID},
		AuthenticationType:    authType,
		TFAEnrollmentRequired: claims.TFAEnrollmentRequired,
		SSOOrganizationID:     claims.SSOOrgID,
		Capabilities:          auth.CapabilitiesForSystemAdmin(systemAdmin),
	}

	role := getOrgRoleFunc(ctx, opts.DBClient, user.ID, claims.OrgID)
	if role != nil {
		caller.OrganizationRole = *role
	}

	return caller, nil
}

// checkToken checks the bearer authorization token against the database to see if the provided
// token is an active personal access token or api token.
// If the token is valid, the caller is returned
func checkToken(ctx context.Context, conf *Options, token, orgFromHeader string) (*auth.Caller, string, error) {
	// allow check to bypass privacy rules
	ctx = auth.WithInternalReadCrossOrgContext(ctx)

	// check if the token is a personal access token
	caller, id, err := isValidPersonalAccessToken(ctx, conf.DBClient, token, orgFromHeader)
	if err == nil {
		return caller, id, nil
	}

	// check if the token is an API token
	caller, id, err = isValidAPIToken(ctx, conf.DBClient, token)
	if err == nil {
		return caller, id, nil
	}

	return nil, "", err
}

// isValidPersonalAccessToken checks if the provided token is a valid personal access token and returns the caller
func isValidPersonalAccessToken(ctx context.Context, dbClient *ent.Client,
	token, orgFromHeader string) (*auth.Caller, string, error) {
	pat, err := fetchPATFunc(ctx, dbClient, token)
	if err != nil {
		return nil, "", err
	}

	// check if the token has expired
	if pat.ExpiresAt != nil && pat.ExpiresAt.Before(time.Now()) {
		return nil, "", rout.ErrExpiredCredentials
	}

	// reject revoked tokens; expiry alone is insufficient since revocation marks the token
	// inactive without necessarily backdating its expiration
	if !pat.IsActive || pat.RevokedAt != nil {
		return nil, "", ErrTokenRevoked
	}

	if setting := pat.Edges.Owner.Edges.Setting; setting == nil || setting.Status != enums.UserStatusActive {
		return nil, "", ErrTokenOwnerNotActive
	}

	// gather the authorized organization IDs
	var orgIDs []string

	orgs := pat.Edges.Organizations

	if len(orgs) == 0 {
		// an access token must have at least one organization to be used
		return nil, "", rout.ErrInvalidCredentials
	}

	var role *auth.OrganizationRoleType

	for _, org := range orgs {
		// the owner must still be a member, a token keeps no access to orgs its owner never joined or has left
		orgRole := getOrgRoleFunc(ctx, dbClient, pat.OwnerID, org.ID)
		if orgRole == nil {
			continue
		}

		// honor the owner's SSO exemption: an exempt owner (owner role, per-user, or per-domain) is not
		// required to SSO-authorize their personal access token for the organization, mirroring how the
		// same owner skips the SSO redirect in the browser login flows
		mustSSO, err := userMustSSOFunc(ctx, dbClient, org.ID, pat.OwnerID)
		if err != nil {
			return nil, "", err
		}

		if mustSSO {
			authorized, err := isPATSSOAuthorizedFunc(ctx, dbClient, pat.ID, org.ID)
			if err != nil {
				return nil, "", err
			}

			if !authorized {
				return nil, "", ErrTokenSSORequired
			}
		}

		orgIDs = append(orgIDs, org.ID)
		role = orgRole
	}

	if len(orgIDs) == 0 {
		return nil, "", rout.ErrInvalidCredentials
	}

	systemAdmin, err := isSystemAdminFunc(ctx, dbClient, pat.OwnerID, auth.UserSubjectType)
	if err != nil {
		return nil, "", err
	}

	caller := &auth.Caller{
		SubjectID:          pat.OwnerID,
		SubjectName:        getSubjectName(pat.Edges.Owner),
		SubjectEmail:       pat.Edges.Owner.Email,
		OrganizationIDs:    orgIDs,
		AuthenticationType: auth.PATAuthentication,
		Capabilities:       auth.CapabilitiesForSystemAdmin(systemAdmin),
	}

	if len(orgIDs) == 1 {
		caller.OrganizationRole = *role
	}

	if slices.Contains(orgIDs, orgFromHeader) {
		caller.OrganizationID = orgFromHeader
	}

	return caller, pat.ID, nil
}

// isValidAPIToken checks if the provided token is a valid API token and returns the caller
func isValidAPIToken(ctx context.Context, dbClient *ent.Client, token string) (*auth.Caller, string, error) {
	t, err := fetchAPITokenFunc(ctx, dbClient, token)
	if err != nil {
		return nil, "", err
	}

	// check if the token has expired
	if t.ExpiresAt != nil && t.ExpiresAt.Before(time.Now()) {
		return nil, "", rout.ErrExpiredCredentials
	}

	// reject revoked tokens; expiry alone is insufficient since revocation marks the token
	// inactive without necessarily backdating its expiration
	if !t.IsActive || t.RevokedAt != nil {
		return nil, "", ErrTokenRevoked
	}

	enforced, err := isSSOEnforcedFunc(ctx, dbClient, t.OwnerID)
	if err != nil {
		return nil, "", err
	}

	if enforced {
		if t.SSOAuthorizations == nil || t.SSOAuthorizations[t.OwnerID].IsZero() {
			return nil, "", ErrTokenSSORequired
		}
	}

	systemAdmin, err := isSystemAdminFunc(ctx, dbClient, t.OwnerID, auth.ServiceSubjectType)
	if err != nil {
		return nil, "", err
	}

	return &auth.Caller{
		SubjectID:          t.ID,
		SubjectName:        fmt.Sprintf("service: %s", t.Name),
		SubjectEmail:       "", // no email for service accounts
		OrganizationID:     t.OwnerID,
		OrganizationIDs:    []string{t.OwnerID},
		AuthenticationType: auth.APITokenAuthentication,
		Capabilities:       auth.CapabilitiesForSystemAdmin(systemAdmin),
	}, t.ID, nil
}

// isSystemAdmin checks fga to see if the user is a system admin
// it uses the authz client from the context to perform the check
// it returns true if the user is a system admin, false otherwise
// if the authz client is not available, it returns false
func isSystemAdmin(ctx context.Context, dbClient *ent.Client, subjectID, subjectType string) (bool, error) {
	ac := fgax.AccessCheck{
		ObjectType:  SystemObject,
		ObjectID:    SystemObjectID,
		Relation:    fgax.SystemAdminRelation,
		SubjectID:   subjectID,
		SubjectType: subjectType,
	}

	if dbClient == nil {
		return false, nil
	}

	return dbClient.Authz.CheckAccess(ctx, ac)
}

// getSubjectName returns the subject name for the user
func getSubjectName(user *ent.User) string {
	if user == nil {
		return ""
	}

	subjectName := user.FirstName + " " + user.LastName
	if subjectName == "" {
		subjectName = user.DisplayName
	}

	return subjectName
}

// SSOUnauthorizedReply is the 401 body returned when credentials are rejected and the caller's
// organization enforces SSO. The SSO login endpoint takes a POST with a JSON body, so a redirect
// cannot be followed to it; the client starts the flow itself from these fields
type SSOUnauthorizedReply struct {
	rout.Reply

	// SSORequired marks that the organization requires SSO for this caller
	SSORequired bool `json:"sso_required"`
	// OrganizationID is the organization whose SSO login flow the client should start
	OrganizationID string `json:"organization_id"`
	// SSOLoginPath is the path of the SSO login endpoint, which the client POSTs to with the
	// organization ID in the body
	SSOLoginPath string `json:"sso_login_path"`
}

// unauthorized returns a 401 Unauthorized response with the error message, annotated with the SSO
// login details when the caller's organization enforces SSO
func unauthorized(c echo.Context, err error, conf *Options, v tokens.Validator) error {
	reqCtx := c.Request().Context()
	logger := logx.FromContext(reqCtx)

	var body any = rout.ErrorResponse(err)

	if v != nil && conf != nil && conf.DBClient != nil {
		orgID := orgIDFromToken(c, v)
		if orgID != "" {
			userID := userIDFromToken(c, v)
			if userID != "" {
				mustSSO, dbErr := userMustSSOFunc(reqCtx, conf.DBClient, orgID, userID)
				// the client may disconnect before the lookup finishes, which is not an error worth reporting
				if dbErr != nil && !errors.Is(dbErr, context.Canceled) {
					logger.Error().Err(dbErr).Msg("unable to evaluate sso enforcement for unauthorized request")
				}

				if dbErr == nil && mustSSO {
					body = SSOUnauthorizedReply{
						Reply:          rout.ErrorResponse(err),
						SSORequired:    true,
						OrganizationID: orgID,
						SSOLoginPath:   sso.SSOLogin(c.Echo(), ""),
					}
				}
			}
		}
	}

	if jsonErr := c.JSON(http.StatusUnauthorized, body); jsonErr != nil {
		logger.Error().Err(jsonErr).Msg("failed to write unauthorized JSON response")
		return jsonErr
	}

	return nil
}

// orgIDFromToken extracts the organization ID from the token in the request context
func orgIDFromToken(c echo.Context, v tokens.Validator) string {
	authHeader := c.Request().Header.Get("Authorization")
	logger := logx.FromContext(c.Request().Context())

	if authHeader != "" {
		token, err := auth.GetBearerToken(c)
		if err != nil {
			logger.Error().Err(err).Msg("failed to get bearer token from context")
			return ""
		}

		if token != "" {
			if claims, parseErr := v.Parse(token); parseErr == nil {
				return claims.OrgID
			}
		}
	}

	cookie, err := c.Cookie("refresh_token")
	if err == nil && cookie != nil && cookie.Value != "" {
		refresh := cookie.Value

		if claims, parseErr := v.Parse(refresh); parseErr == nil {
			return claims.OrgID
		}
	}

	return ""
}

// isSSOEnforced checks if SSO is enforced for the given organization ID
func isSSOEnforced(ctx context.Context, db *ent.Client, orgID string) (bool, error) {
	setting, err := db.OrganizationSetting.Query().Where(organizationsetting.OrganizationID(orgID)).
		Only(auth.WithInternalReadContext(ctx))
	if err != nil {
		if ent.IsNotFound(err) {
			return false, nil
		}

		return false, err
	}

	return setting.IdentityProviderLoginEnforced, nil
}

// userIDFromToken extracts the user ID from the token in the request context
func userIDFromToken(c echo.Context, v tokens.Validator) string {
	authHeader := c.Request().Header.Get("Authorization")
	if authHeader != "" {
		token, _ := auth.GetBearerToken(c)
		if token != "" {
			if claims, parseErr := v.Parse(token); parseErr == nil {
				return claims.UserID
			}
		}
	}

	cookie, err := c.Cookie("refresh_token")
	if err == nil && cookie != nil && cookie.Value != "" {
		refresh := cookie.Value
		if claims, parseErr := v.Parse(refresh); parseErr == nil {
			return claims.UserID
		}
	}

	return ""
}

// isPATSSOAuthorized checks if the personal access token is authorized for SSO with the given organization ID
func isPATSSOAuthorized(ctx context.Context, db *ent.Client, tokenID, orgID string) (bool, error) {
	pat, err := db.PersonalAccessToken.Get(ctx, tokenID)
	if err != nil {
		if ent.IsNotFound(err) {
			return false, nil
		}

		return false, err
	}

	ctx = models.SSOAuthorizationsContextKey.Set(ctx, &pat.SSOAuthorizations)

	auths, ok := models.SSOAuthorizationsContextKey.Get(ctx)
	if !ok || auths == nil {
		return false, nil
	}

	_, ok = (*auths)[orgID]

	return ok, nil
}

// getOrganizationRole retrieves the organization role for the user in the given organization ID and returns it; if the
// role cannot be determined, nil is returned
func getOrganizationRole(ctx context.Context, db *ent.Client, userID, orgID string) *auth.OrganizationRoleType {
	if orgID == "" || userID == "" {
		logx.FromContext(ctx).Debug().Msg("organization ID or user ID is empty, cannot determine organization role")

		return nil
	}

	role, err := getRole(ctx, db, userID, orgID)
	if err != nil {
		logx.FromContext(ctx).Debug().Err(err).Msg("failed to get organization role, proceeding with other auth checks")
		return nil
	}

	orgRole, ok := auth.ToOrganizationRoleType(role.String())
	if !ok {
		logx.FromContext(ctx).Debug().Str("role", role.String()).Msg("invalid organization role, proceeding with other auth checks")
	}

	return &orgRole
}

func getRole(ctx context.Context, db *ent.Client, userID, orgID string) (enums.Role, error) {
	member, err := db.OrgMembership.Query().
		Where(orgmembership.UserID(userID), orgmembership.OrganizationID(orgID)).
		Select(orgmembership.FieldRole).
		Only(auth.WithInternalReadCrossOrgContext(ctx))
	if err != nil {
		return "", err
	}

	return member.Role, nil
}

// function variables allow tests to override SSO checks without a database
var (
	isSSOEnforcedFunc = isSSOEnforced
	userMustSSOFunc   = ssoenforcement.MustSSO

	fetchPATFunc = func(ctx context.Context, db *ent.Client, token string) (*ent.PersonalAccessToken, error) {
		return db.PersonalAccessToken.Query().Where(personalaccesstoken.Token(token)).
			WithOwner(func(q *ent.UserQuery) { q.WithSetting() }).
			WithOrganizations().
			Only(ctx)
	}

	fetchAPITokenFunc = func(ctx context.Context, db *ent.Client, token string) (*ent.APIToken, error) {
		return db.APIToken.Query().Where(apitoken.Token(token)).Only(ctx)
	}

	isPATSSOAuthorizedFunc = isPATSSOAuthorized

	updateLastUsedFunc = updateLastUsed

	isSystemAdminFunc = isSystemAdmin

	getOrgRoleFunc = getOrganizationRole
)

// activeAccessGrant matches a grant of the token's trust center and organization that still gives access
func activeAccessGrant(claims *tokens.Claims) predicate.AccessGrant {
	return accessgrant.And(
		accessgrant.TrustCenterID(claims.TrustCenterID),
		accessgrant.OwnerID(claims.OrgID),
		accessgrant.StatusEQ(enums.AccessGrantStatusActive),
		accessgrant.Or(accessgrant.ExpiresAtIsNil(), accessgrant.ExpiresAtGT(time.Now())),
	)
}

// signedRequestGrantSubject maps an access link issued to a signed nda request onto its access grant
func signedRequestGrantSubject(ctx context.Context, conf *Options, claims *tokens.Claims) string {
	requestID, ok := strings.CutPrefix(claims.UserID, authmanager.AnonTrustCenterJWTPrefix)
	// browsing sessions carry no email
	if !ok || claims.Email == "" || claims.IssuedAt == nil {
		return claims.UserID
	}

	issuedBefore := models.DateTime(claims.IssuedAt.Add(time.Second))

	request, err := conf.DBClient.TrustCenterNDARequest.Query().
		Where(
			trustcenterndarequest.ID(requestID),
			trustcenterndarequest.TrustCenterID(claims.TrustCenterID),
			trustcenterndarequest.StatusEQ(enums.TrustCenterNDARequestStatusSigned),
			// signing links are issued before signing and give no access
			trustcenterndarequest.SignedAtLT(issuedBefore),
			trustcenterndarequest.HasAccessGrantWith(activeAccessGrant(claims)),
		).
		Select(trustcenterndarequest.FieldAccessGrantID).
		Only(utils.WithOrgInternalReadCaller(ctx, claims.OrgID))

	if err != nil {
		if !ent.IsNotFound(err) {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to query for signed nda request access grant")
		}

		return claims.UserID
	}

	return authmanager.AnonAccessGrantJWTPrefix + *request.AccessGrantID
}

// verifyAccessGrant rejects a credential issued for an access grant unless that grant still gives access
func verifyAccessGrant(ctx context.Context, conf *Options, claims *tokens.Claims) error {
	grantID, ok := strings.CutPrefix(claims.UserID, authmanager.AnonAccessGrantJWTPrefix)
	if !ok {
		return nil
	}

	grant, err := conf.DBClient.AccessGrant.Query().
		Where(
			accessgrant.ID(grantID),
			activeAccessGrant(claims),
		).
		Select(accessgrant.FieldEmailVerifiedAt).
		// choosing this to scope to the org but limit to read operations vs. using CapInternalOperation which carries mutation ability
		Only(utils.WithOrgInternalReadCaller(ctx, claims.OrgID))

	switch {
	case ent.IsNotFound(err):
		logx.FromContext(ctx).Error().Err(ErrAnonymousAccessNotAllowed).Msg("access grant is not active")

		return ErrAnonymousAccessNotAllowed
	case err != nil:
		logx.FromContext(ctx).Error().Err(err).Msg("failed to query for active access grant")

		return err
	case grant.EmailVerifiedAt != nil:
		return nil
	}

	// the credential is only sent to the grant email, so its first use verifies the email
	if err := conf.DBClient.AccessGrant.Update().
		Where(accessgrant.ID(grantID), accessgrant.EmailVerifiedAtIsNil()).
		SetEmailVerifiedAt(time.Now()).
		Exec(auth.WithOrgInternalCaller(ctx, claims.OrgID)); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to record verified email of access grant")
	}

	return nil
}
