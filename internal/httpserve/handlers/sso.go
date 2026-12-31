package handlers

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/sessions"
	"github.com/theopenlane/utils/contextx"
	"github.com/theopenlane/utils/rout"
	"github.com/zitadel/oidc/v3/pkg/client/rp"
	"github.com/zitadel/oidc/v3/pkg/oidc"
	"golang.org/x/oauth2"

	echo "github.com/theopenlane/echox"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	apimodels "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/privacy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/privacy/token"
	entval "github.com/theopenlane/core/v2/internal/ent/validator"
	"github.com/theopenlane/core/v2/pkg/metrics"
	"github.com/theopenlane/core/v2/pkg/middleware/transaction"
)

const (
	authenticatedUserSSOCookieName  = "user_sso"
	authenticatedUserSSOCookieValue = "1"
	stateLength                     = 16
	// ssoConfirmedKeyPrefix keys the user who started an sso flow from their own unrestricted session, by flow state
	ssoConfirmedKeyPrefix = "sso:confirmed:"
	// ssoConfirmedCookieName holds the secret that ties the sso flow to the browser that started it
	ssoConfirmedCookieName = "sso_confirmed"
	// ssoConfirmedTTL is how long an sso flow started from a switch may take to complete
	ssoConfirmedTTL = 10 * time.Minute
)

var ssoNonceContextKey = contextx.NewKey[nonce]()

// SSOLoginHandler redirects the user to the organization's configured IdP for authentication
// It sets state and nonce cookies, builds the OIDC auth URL, and issues a redirect
// see docs/SSO.md for more details on the SSO flow
func (h *Handler) SSOLoginHandler(ctx echo.Context) error {
	in, err := BindAndValidate[apimodels.SSOLoginRequest](ctx)
	if err != nil {
		metrics.RecordLogin(false)
		return h.InvalidInput(ctx, err)
	}

	orgID := in.OrganizationID
	if orgID == "" {
		// if no org ID in query, try to get it from cookie
		if c, err := sessions.GetCookie(ctx.Request(), "organization_id"); err == nil {
			orgID = c.Value
		}
	}

	// if a return URL is provided, set it as a cookie for redirect after login
	cfg := *h.SessionConfig.CookieConfig

	if in.ReturnURL != "" {
		sessions.SetCookie(ctx.Response().Writer, in.ReturnURL, "return", cfg)
	}

	authURL, _, err := h.generateSSOAuthURL(ctx, orgID)
	if err != nil {
		metrics.RecordLogin(false)
		return h.BadRequest(ctx, err)
	}

	out := apimodels.SSOLoginResponse{
		Success:     true,
		RedirectURI: authURL,
	}

	return h.Success(ctx, out)
}

func (h *Handler) SSOTestHandler(ctx echo.Context) error {
	reqCtx := ctx.Request().Context()

	caller, ok := auth.InteractiveUserCallerFromContext(reqCtx)
	if !ok || caller.OrganizationID == "" {
		return h.Unauthorized(ctx, ErrUnauthorized)
	}

	if err := rule.CheckCurrentOrgAccess(reqCtx, nil, rule.CanEditOrganizationSetting); !errors.Is(err, privacy.Allow) {
		return h.Forbidden(ctx, ErrUnauthorized)
	}

	authURL, _, err := h.generateSSOAuthURL(ctx, caller.OrganizationID)
	if err != nil {
		return h.BadRequest(ctx, err)
	}

	return h.Success(ctx, apimodels.SSOLoginResponse{
		Success:     true,
		RedirectURI: authURL,
	})
}

// SSOInitiateHandler resolves an organization by its public slug and starts the SSO login flow, keyed by
// the shareable /orgs/<slug_name>/sso URL the console hosts. It mirrors SSOLoginHandler: it sets the
// state/nonce/organization_id cookies and returns the identity provider redirect URL so the console proxy
// can mediate the flow on the UI origin, rather than redirecting straight to the provider from the API
func (h *Handler) SSOInitiateHandler(ctx echo.Context) error {
	in, err := BindAndValidate[apimodels.SSOInitiateRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	// public endpoint with no caller, the lookup is pinned to the requested slug
	org, err := h.DBClient.Organization.Query().
		Where(organization.SlugName(in.SlugName)).
		Only(auth.WithInternalReadContext(ctx.Request().Context()))
	if err != nil {
		if generated.IsNotFound(err) {
			return h.NotFound(ctx, ErrNotFound)
		}

		metrics.RecordLogin(false)

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	authURL, _, err := h.generateSSOAuthURL(ctx, org.ID)
	if err != nil {
		metrics.RecordLogin(false)
		return h.BadRequest(ctx, err)
	}

	return h.Success(ctx, apimodels.SSOLoginResponse{
		Success:     true,
		RedirectURI: authURL,
	})
}

// SSOCallbackHandler completes the OIDC login flow after the user returns from the IdP
// It validates state/nonce, exchanges the code for tokens, provisions the user if needed, and issues a session
func (h *Handler) SSOCallbackHandler(ctx echo.Context) error {
	return h.handleSSOCallback(ctx, false)
}

// SSOTestCallbackHandler completes the OIDC verification flow before SSO can
// be enforced for an org
func (h *Handler) SSOTestCallbackHandler(ctx echo.Context) error {
	return h.handleSSOCallback(ctx, true)
}

func (h *Handler) handleSSOCallback(ctx echo.Context, isSSOTest bool) error {
	reqCtx := ctx.Request().Context()

	in, err := BindAndValidate[apimodels.SSOCallbackRequest](ctx)
	if err != nil {
		metrics.RecordLogin(false)
		return h.InvalidInput(ctx, err)
	}

	if in.OrganizationID == "" {
		metrics.RecordLogin(false)
		return h.BadRequest(ctx, ErrMissingField)
	}

	// Build the OIDC config for the org
	rpCfg, err := h.oidcConfig(reqCtx, in.OrganizationID)
	if err != nil {
		metrics.RecordLogin(false)
		return h.BadRequest(ctx, err)
	}

	// Validate state matches what was set in the cookie
	stateCookie, err := sessions.GetCookie(ctx.Request(), "state")
	if err != nil || in.State != stateCookie.Value {
		metrics.RecordLogin(false)
		return h.BadRequest(ctx, ErrStateMismatch)
	}

	// Validate nonce exists in the cookie
	nonceCookie, err := sessions.GetCookie(ctx.Request(), "nonce")
	if err != nil {
		metrics.RecordLogin(false)
		return h.BadRequest(ctx, ErrNonceMissing)
	}

	// the organization whose identity provider authenticates the user is the only one the session can be issued for
	orgCookie, err := sessions.GetCookie(ctx.Request(), "organization_id")
	if err != nil || orgCookie.Value != in.OrganizationID {
		metrics.RecordLogin(false)
		return h.BadRequest(ctx, ErrSSOOrganizationMismatch)
	}

	// attach nonce to context for OIDC token validation
	nonceCtx := ssoNonceContextKey.Set(reqCtx, nonce(nonceCookie.Value))
	// exchange the code for OIDC tokens
	tokens, err := rp.CodeExchange[*oidc.IDTokenClaims](nonceCtx, in.Code, rpCfg)
	if err != nil {
		metrics.RecordLogin(false)
		return h.BadRequest(ctx, err)
	}

	h.clearAuthFlowCookies(ctx.Response().Writer, "state", "nonce")

	// some providers (e.g. Entra ID) omit email_verified, so only an explicit false is rejected
	if _, ok := tokens.IDTokenClaims.Claims["email_verified"]; ok && !bool(tokens.IDTokenClaims.EmailVerified) {
		metrics.RecordLogin(false)
		return h.BadRequest(ctx, ErrSSOEmailNotVerified)
	}

	if isSSOTest {
		// we need to double check the user is authenticated if they are testing sso auth
		caller, ok := auth.InteractiveUserCallerFromContext(reqCtx)
		if !ok || caller.OrganizationID != in.OrganizationID {
			return h.Forbidden(ctx, ErrUnauthorized)
		}

		if !strings.EqualFold(caller.SubjectEmail, tokens.IDTokenClaims.Email) {
			return h.Forbidden(ctx, ErrUnauthorized)
		}

		if err := h.setIDPAuthTested(reqCtx, in.OrganizationID); err != nil {
			return err
		}

		h.clearAuthFlowCookies(ctx.Response().Writer, "organization_id")

		return h.Success(ctx, rout.Reply{Success: true})
	}

	if auth.IsVirtualEmail(tokens.IDTokenClaims.Email) || strings.EqualFold(tokens.IDTokenClaims.Email, h.SupportAccessConfig.Email) {
		metrics.RecordLogin(false)
		logx.FromContext(reqCtx).Warn().Str("organization_id", in.OrganizationID).Msg("identity provider asserted a virtual identity email")

		return h.Forbidden(ctx, ErrUnauthorized)
	}

	// an existing user can only be signed in by the identity provider of an organization they already belong to
	allowed, err := h.ssoExistingUserAllowed(reqCtx, tokens.IDTokenClaims.Email, in.OrganizationID)
	if err != nil {
		metrics.RecordLogin(false)
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to check sso user organization membership")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	if !allowed {
		metrics.RecordLogin(false)
		logx.FromContext(reqCtx).Warn().Str("email", tokens.IDTokenClaims.Email).Str("organization_id", in.OrganizationID).Msg("existing user is not a member of the sso organization")

		return h.Forbidden(ctx, ErrSSONoOrganizationAccess)
	}

	// attach the OIDC email to the context for user provisioning
	ctxWithToken := token.NewContextWithOauthTooToken(reqCtx, tokens.IDTokenClaims.Email)

	// provision the user if they don't exist, or update if they do
	entUser, err := h.CheckAndCreateUser(ctxWithToken, tokens.IDTokenClaims.Name, tokens.IDTokenClaims.Email, enums.AuthProviderOIDC, tokens.IDTokenClaims.Picture)
	if err != nil {
		if errors.Is(err, entval.ErrEmailNotAllowed) {
			logx.FromContext(reqCtx).Error().Err(err).Str("email", tokens.IDTokenClaims.Email).Msg("email not allowed")

			return h.InvalidInput(ctx, err)
		}

		metrics.RecordLogin(false)

		logx.FromContext(reqCtx).Error().Err(err).Msg("error provisioning user")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	// OIDC has already verified the user's email
	if !entUser.Edges.Setting.EmailConfirmed {
		if err := h.setEmailConfirmed(ctxWithToken, entUser); err != nil {
			metrics.RecordLogin(false)
			logx.FromContext(reqCtx).Error().Err(err).Msg("unable to set SSO email as verified")

			return h.InternalServerError(ctx, ErrProcessingRequest)
		}
	}

	ssoOrgID, err := h.ssoSessionOrganization(ctx, in.State, entUser.ID, in.OrganizationID)
	if err != nil {
		metrics.RecordLogin(false)
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to resolve the sso session restriction")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	// set the context for the authenticated user
	userCtx := auth.WithCallerSSOOrganization(setAuthenticatedContext(ctxWithToken, entUser), ssoOrgID)

	// just-in-time provision the user into the organization when SSO is enforced and the org opts in,
	// so a directory-authenticated user gains access instead of falling back to their personal org
	if err := h.jitProvisionMembership(userCtx, orgCookie.Value, entUser); err != nil {
		metrics.RecordLogin(false)
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to provision organization membership for sso user")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	ssoCookie, err := sessions.GetCookie(ctx.Request(), authenticatedUserSSOCookieName)
	hasSSOTestMarker := err == nil && ssoCookie != nil && ssoCookie.Value == authenticatedUserSSOCookieValue

	h.clearAuthFlowCookies(ctx.Response().Writer, authenticatedUserSSOCookieName)

	orgStatus, err := h.fetchSSOStatus(auth.WithInternalReadContext(userCtx), in.OrganizationID, entUser.ID)

	// jit may not have created the user early if it is disabled or domain not allowed
	// send the correct header instead of generic 500
	if generated.IsNotFound(err) {
		return h.Forbidden(ctx, ErrSSONoOrganizationAccess)
	}

	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to resolve sso enforcement during callback")
		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	pendingRequest := tfaAuthenticationRequest{
		UserID:            entUser.ID,
		OrganizationID:    in.OrganizationID,
		SSOOrganizationID: ssoOrgID,
	}

	if id, err := sessions.GetCookie(ctx.Request(), "token_id"); err == nil && id.Value != "" {
		h.clearAuthFlowCookies(ctx.Response().Writer, "token_id", "token_type")

		kind, err := sessions.GetCookie(ctx.Request(), "token_type")
		if err != nil || kind.Value == "" {
			return h.BadRequest(ctx, errInvalidTokenType)
		}

		pendingRequest.TokenID = id.Value
		pendingRequest.TokenType = kind.Value
	}

	switch {
	case entUser.Edges.Setting.IsTfaEnabled:
		h.clearAuthFlowCookies(ctx.Response().Writer, "organization_id")

		return h.startTFAAuthentication(ctx, pendingRequest)
	case orgStatus.OrgTFAEnforced:
		h.clearAuthFlowCookies(ctx.Response().Writer, "organization_id")

		return h.startTFAEnrollment(ctx, entUser, pendingRequest)
	}

	// build the OAuth session request
	oauthReq := apimodels.OauthTokenRequest{
		Email:            tokens.IDTokenClaims.Email,
		ExternalUserName: tokens.IDTokenClaims.Name,
		AuthProvider:     "oidc",
		Image:            tokens.IDTokenClaims.Picture,
		OrgID:            orgCookie.Value,
	}

	// generate the session and auth data for the user
	authData, err := h.AuthManager.GenerateOauthAuthSession(userCtx, ctx.Response().Writer, entUser, oauthReq)
	if err != nil {
		metrics.RecordLogin(false)

		// the user authenticated with the identity provider but is not a member of the target organization
		// (e.g. JIT is off or their domain is not in the allowlist); return a clear forbidden response
		// rather than a generic server error so the UI can guide them to request access
		if errors.Is(err, generated.ErrPermissionDenied) {
			logx.FromContext(reqCtx).Warn().Str("email", tokens.IDTokenClaims.Email).Str("organization_id", orgCookie.Value).Msg("sso user authenticated but is not a member of the organization")

			return h.Forbidden(ctx, ErrSSONoOrganizationAccess)
		}

		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to create new auth session")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	// we need this set up so it works for both testing sso and the other flows
	ssoCaller, ok := auth.CallerFromContext(userCtx)
	if !ok {
		logx.FromContext(reqCtx).Error().Msg("missing caller context for SSO callback")
		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	ssoCaller.OrganizationIDs = []string{orgCookie.Value}
	ssoCaller.OrganizationID = orgCookie.Value

	userCtx = auth.WithCaller(userCtx, ssoCaller)

	if pendingRequest.TokenID != "" {
		aErr := h.authorizeTokenSSO(auth.WithInternalOperationContext(userCtx), pendingRequest.TokenType, pendingRequest.TokenID, orgCookie.Value, ssoCaller.SubjectID)
		if aErr != nil {
			logx.FromContext(reqCtx).Error().Err(aErr).Msg("unable to authorize token for SSO")

			return h.InternalServerError(ctx, ErrProcessingRequest)
		}
	}

	if hasSSOTestMarker {
		if err := h.setIDPAuthTested(userCtx, in.OrganizationID); err != nil {
			return err
		}
	}

	out := apimodels.LoginResponse{
		Success:    true,
		TFAEnabled: entUser.Edges.Setting.IsTfaEnabled,
		Message:    "success",
		AuthData:   *authData,
	}

	// if a return URL was set, redirect there and clean up cookies
	if ret, err := sessions.GetCookie(ctx.Request(), "return"); err == nil && ret.Value != "" {
		h.clearAuthFlowCookies(ctx.Response().Writer, "return", "organization_id")

		req, _ := httpsling.Request(httpsling.Get(ret.Value), httpsling.QueryParam("email", tokens.IDTokenClaims.Email))

		return h.Redirect(ctx, req.URL.String())
	}

	// clean up the org ID cookie after successful login
	h.clearAuthFlowCookies(ctx.Response().Writer, "organization_id")

	metrics.RecordLogin(true)

	return h.Success(ctx, out)
}

// rpConfig holds the configuration for the relying party
type rpConfig struct {
	discovery string
	options   []rp.Option
}

// rpConfigOption defines a function type that modifies the relying party configuration
type rpConfigOption func(*rpConfig)

// withDiscovery sets a custom discovery URL for the relying party configuration
func withDiscovery(url string) rpConfigOption {
	return func(cfg *rpConfig) {
		cfg.discovery = url
	}
}

// withRPOptions allows adding multiple rp.Options to the relying party configuration
func withRPOptions(opts ...rp.Option) rpConfigOption {
	return func(cfg *rpConfig) {
		cfg.options = append(cfg.options, opts...)
	}
}

// newRelyingParty creates a new OIDC relying party instance with the given configuration
func newRelyingParty(ctx context.Context, issuer, clientID, clientSecret, cb string, opts ...rpConfigOption) (rp.RelyingParty, error) {
	cfg := rpConfig{}
	for _, o := range opts {
		o(&cfg)
	}

	rpOpts := cfg.options
	if cfg.discovery != "" {
		rpOpts = append(rpOpts, rp.WithCustomDiscoveryUrl(cfg.discovery))
	}

	return rp.NewRelyingPartyOIDC(
		ctx,
		issuer,
		clientID,
		clientSecret,
		cb,
		[]string{oidc.ScopeOpenID, oidc.ScopeProfile, oidc.ScopeEmail},
		rpOpts...,
	)
}

// setIDPAuthTested makes sure to mark the config as tested so it can be enforced
func (h *Handler) setIDPAuthTested(ctx context.Context, orgID string) error {
	setting, err := h.getOrganizationSettingByOrgID(ctx, orgID)
	if err != nil {
		return err
	}

	if setting.IdentityProviderAuthTested {
		return nil
	}

	return transaction.FromContext(ctx).OrganizationSetting.UpdateOne(setting).
		SetIdentityProviderAuthTested(true).
		Exec(ctx)
}

// oidcConfig builds an OIDC relying party config for the given org.
// to construct the OIDC configuration, the function removes the standard /.well-known/openid-configuration
// suffix from the discovery endpoint to obtain the issuer URL. It then calls rp.NewRelyingPartyOIDC
// to create the relying party instance, passing in the issuer URL, client credentials, the callback URL for the OIDC flow,
// and a set of standard OIDC scopes (openid, profile, email).
func (h *Handler) oidcConfig(ctx context.Context, orgID string) (rp.RelyingParty, error) {
	// Fetch the organization's OIDC settings from the database as an internal read; these public auth
	// endpoints serve users who are not yet members, and the client secret is only used server-side here
	setting, err := h.getOrganizationSettingByOrgID(auth.WithInternalReadContext(ctx), orgID)
	if err != nil {
		return nil, err
	}

	// Ensure all required OIDC config fields are present
	if setting.OidcDiscoveryEndpoint == "" || setting.IdentityProviderClientID == nil || setting.IdentityProviderClientSecret == nil {
		return nil, ErrMissingOIDCConfig
	}

	// Remove the well-known suffix to get the issuer URL
	issuer := strings.TrimSuffix(setting.OidcDiscoveryEndpoint, "/.well-known/openid-configuration")

	// construct the oidc relying party configuration with options
	verifierOpt := rp.WithVerifierOpts(rp.WithNonce(func(ctx context.Context) string {
		if n, ok := ssoNonceContextKey.Get(ctx); ok {
			return string(n)
		}

		return ""
	}))

	opts := []rpConfigOption{withRPOptions(verifierOpt)}

	return newRelyingParty(
		ctx,
		issuer,
		*setting.IdentityProviderClientID,
		*setting.IdentityProviderClientSecret,
		h.ssoCallbackURL(),
		append(opts, withDiscovery(setting.OidcDiscoveryEndpoint))...,
	)
}

// ssoCallbackURL builds the callback URL for OIDC flows, ensuring a single path segment is appended
func (h *Handler) ssoCallbackURL() string { return h.OauthProvider.RedirectURL }

// orgEnforcementsForUser checks the user's default org SSO and TFA requirements
// Returns the org settings status which includes both SSO and TFA enforcement
func (h *Handler) orgEnforcementsForUser(ctx context.Context, email string) *apimodels.SSOStatusResponse {
	internalCtx := auth.WithInternalReadContext(ctx)

	user, err := h.getUserByEmail(ctx, email)
	if err != nil {
		return nil
	}

	orgID, err := h.getUserDefaultOrgID(internalCtx, user.ID)
	if err != nil {
		return nil
	}

	// fetchSSOStatus applies the user's owner/per-user/per-domain exemption when a userID is provided,
	// so status.Enforced already reflects whether this user must be redirected through SSO
	status, err := h.fetchSSOStatus(internalCtx, orgID, user.ID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("unable to resolve sso enforcement for user")
		return nil
	}

	return &status
}

// authorizeTokenSSO updates the SSO authorization timestamp for a token type (API or Personal Access Token)
func (h *Handler) authorizeTokenSSO(ctx context.Context, tokenType, tokenID, orgID, userID string) error {
	switch tokenType {
	case "api":
		apiToken, err := transaction.FromContext(ctx).APIToken.Get(ctx, tokenID)
		if err != nil {
			return err
		}

		// an api token can only be authorized for the organization that owns it
		if apiToken.OwnerID != orgID {
			return generated.ErrPermissionDenied
		}

		auths := apiToken.SSOAuthorizations
		if auths == nil {
			auths = models.SSOAuthorizationMap{}
		}

		auths[orgID] = time.Now()

		return transaction.FromContext(ctx).APIToken.
			UpdateOne(apiToken).
			SetSSOAuthorizations(auths).
			Exec(ctx)

	case "personal":
		pat, err := transaction.FromContext(ctx).PersonalAccessToken.Get(ctx, tokenID)
		if err != nil {
			return err
		}

		// a personal access token can only be authorized by the user who owns it
		if pat.OwnerID != userID {
			return generated.ErrPermissionDenied
		}

		auths := pat.SSOAuthorizations
		if auths == nil {
			auths = models.SSOAuthorizationMap{}
		}

		auths[orgID] = time.Now()

		return transaction.FromContext(ctx).PersonalAccessToken.
			UpdateOne(pat).
			SetSSOAuthorizations(auths).
			Exec(ctx)

	case "oauth":
		grant, err := transaction.FromContext(ctx).OauthGrant.Get(ctx, tokenID)
		if err != nil {
			return err
		}

		// only the user who connected the application can authorize it, and only for its organization
		if grant.Kind != enums.OAuthGrantKindUser || grant.UserID != userID || grant.OwnerID != orgID {
			return generated.ErrPermissionDenied
		}

		return transaction.FromContext(ctx).OauthGrant.
			UpdateOne(grant).
			SetSSOAuthorizations(withSSOAuthorization(grant.SSOAuthorizations, orgID)).
			Exec(ctx)
	}

	return errInvalidTokenType
}

// withSSOAuthorization records an SSO authorization for the organization at the current time
func withSSOAuthorization(auths models.SSOAuthorizationMap, orgID string) models.SSOAuthorizationMap {
	if auths == nil {
		auths = models.SSOAuthorizationMap{}
	}

	auths[orgID] = time.Now()

	return auths
}

// generateSSOAuthURL creates an OIDC authentication URL with proper state and nonce cookies
// Returns the authentication URL and any error encountered
//
// The state cookie is used to protect against (CSRF) attacks.
// when the authentication flow is initiated, a unique state value is generated and stored in a cookie.
// later, when the user returns from the identity provider (IdP),
// the application checks that the state value in the callback matches the one stored in the cookie
//
// The nonce cookie is used to prevent replay attacks and to bind the authentication request to the issued ID token.
// the nonce value is sent to the IdP as part of the authentication request, and the IdP includes it in the ID token.
// when the application receives the ID token, it verifies that the nonce matches the one stored in the cookie,
// ensuring the token was issued in response to this specific authentication flow
func (h *Handler) generateSSOAuthURL(ctx echo.Context, orgID string) (string, string, error) {
	rpCfg, err := h.oidcConfig(ctx.Request().Context(), orgID)
	if err != nil {
		return "", "", err
	}

	cfg := *h.SessionConfig.CookieConfig

	// set the org ID as a cookie for the OIDC flow
	state, err := auth.GenerateOAuthState(stateLength)
	if err != nil {
		return "", "", err
	}
	nonce, err := auth.GenerateOAuthState(stateLength)
	if err != nil {
		return "", "", err
	}

	sessions.SetCookies(ctx.Response().Writer, cfg, map[string]string{
		"organization_id": orgID,
		"state":           state,
		"nonce":           nonce,
	})
	h.clearAuthFlowCookies(ctx.Response().Writer, authenticatedUserSSOCookieName)

	return rpCfg.OAuthConfig().AuthCodeURL(state, oauth2.SetAuthURLParam("nonce", nonce)), state, nil
}

func (h *Handler) storeSS0State(ctx echo.Context, state, userID string) error {
	reqCtx := ctx.Request().Context()

	confirmation, err := auth.GenerateOAuthState(stateLength)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("could not generate the sso flow confirmation")

		return err
	}

	if err := h.SessionConfig.RedisStore.StoreSessionWithExpiration(reqCtx, ssoConfirmedKey(state, confirmation), userID, ssoConfirmedTTL); err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("could not store the sso flow starter in redis")

		return err
	}

	sessions.SetCookie(ctx.Response().Writer, confirmation, ssoConfirmedCookieName, *h.SessionConfig.CookieConfig)

	return nil
}

// ssoConfirmedKey keys the user who started an sso flow by its state and the secret held by their browser
func ssoConfirmedKey(state, confirmation string) string {
	return ssoConfirmedKeyPrefix + state + ":" + confirmation
}

// ssoSessionOrganization returns the organization the callback session is restricted to, empty when the user started the flow from their own unrestricted session
func (h *Handler) ssoSessionOrganization(ctx echo.Context, state, userID, orgID string) (string, error) {
	confirmation, err := sessions.GetCookie(ctx.Request(), ssoConfirmedCookieName)
	if err != nil {
		return orgID, nil
	}

	h.clearAuthFlowCookies(ctx.Response().Writer, ssoConfirmedCookieName)

	confirmedUserID, err := h.SessionConfig.RedisStore.TakeSession(ctx.Request().Context(), ssoConfirmedKey(state, confirmation.Value))
	if err != nil && !errors.Is(err, redis.Nil) {
		return "", err
	}

	if confirmedUserID == userID {
		return "", nil
	}

	return orgID, nil
}
