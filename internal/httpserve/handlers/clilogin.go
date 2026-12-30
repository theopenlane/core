package handlers

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"strings"
	"time"

	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"
	"golang.org/x/oauth2"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"

	"github.com/theopenlane/core/v2/pkg/metrics"
)

const (
	cliAuthorizeRequestKeyPrefix = "cli:authorize:request:"
	cliAuthorizeCodeKeyPrefix    = "cli:authorize:code:"
	// cliAuthorizeRequestTTL is how long a registered CLI login waits for the user to sign in and decide
	cliAuthorizeRequestTTL = 10 * time.Minute
	// cliAuthorizeCodeTTL is how long the CLI has to exchange the code issued on approval
	cliAuthorizeCodeTTL = time.Minute
	// cliAuthorizeEntropyBytes is the entropy of the request identifier and of the single use code
	cliAuthorizeEntropyBytes = 32
	// cliAuthorizeConsolePath is the console page where the user approves or denies the CLI login
	cliAuthorizeConsolePath  = "/cli/authorize"
	cliAuthorizeRequestParam = "request"
	// cliAuthorizeOrganizationParam is the authorize url query parameter the console reads the requested organization from
	cliAuthorizeOrganizationParam = "organization_id"
	cliAuthorizeCodeParam         = "code"
	cliAuthorizeStateParam        = "state"
	cliAuthorizeErrorParam        = "error"
)

// cliAuthorization is the state held for a CLI login, first while it is pending and then, once approved,
// under the single use code with the approving user and organization bound to it
type cliAuthorization struct {
	// CodeChallenge is the S256 PKCE challenge the verifier is checked against at token exchange, carried through both phases
	CodeChallenge string `json:"code_challenge"`
	// RedirectURI is the loopback address the browser is sent back to, held only while the request is pending
	RedirectURI string `json:"redirect_uri,omitempty"`
	// State is the CLI's opaque value echoed on the loopback redirect, held only while the request is pending
	State string `json:"state,omitempty"`
	// UserID is the user who approved the login, set only on the entry stored under the single use code
	UserID string `json:"user_id,omitempty"`
	// OrganizationID is the organization the session is issued for, set on the pending request when the CLI asked for one and on the entry stored under the single use code as the approving user's organization
	OrganizationID string `json:"organization_id,omitempty"`
	// SSOOrganizationID is the organization whose identity provider authenticated the approving session
	SSOOrganizationID string `json:"sso_organization_id,omitempty"`
}

// CLIAuthorizeHandler registers a pending CLI login and returns the console page the user opens to decide on it
func (h *Handler) CLIAuthorizeHandler(ctx echo.Context) error {
	in, err := BindAndValidate[models.CLIAuthorizeRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := ctx.Request().Context()

	requestID, err := h.storeCLIAuthorization(reqCtx, cliAuthorizeRequestKeyPrefix, cliAuthorizeRequestTTL, cliAuthorization{
		CodeChallenge:  in.CodeChallenge,
		RedirectURI:    in.RedirectURI,
		State:          in.State,
		OrganizationID: in.OrganizationID,
	})
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("could not store cli login request")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	authorizeOpts := []httpsling.Option{httpsling.Get(strings.TrimRight(h.ConsoleURL, "/") + cliAuthorizeConsolePath), httpsling.QueryParam(cliAuthorizeRequestParam, requestID)}

	if in.OrganizationID != "" {
		authorizeOpts = append(authorizeOpts, httpsling.QueryParam(cliAuthorizeOrganizationParam, in.OrganizationID))
	}

	authorize, err := httpsling.Request(authorizeOpts...)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("could not build cli login authorize url")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	return h.Success(ctx, models.CLIAuthorizeResponse{
		Success:      true,
		RequestID:    requestID,
		AuthorizeURL: authorize.URL.String(),
	})
}

// CLIAuthorizeDecisionHandler records the signed in user's decision on a pending CLI login. Approval binds the
// caller's user and organization to a single use code; either way the request is consumed and the loopback
// address to send the browser to is returned
func (h *Handler) CLIAuthorizeDecisionHandler(ctx echo.Context) error {
	in, err := BindAndValidate[models.CLIAuthorizeDecisionRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := ctx.Request().Context()

	// only a user signed in with their own session can decide, tokens and impersonation sessions cannot mint a new session
	caller, ok := auth.InteractiveUserCallerFromContext(reqCtx)
	if !ok {
		return h.Unauthorized(ctx, ErrAuthenticationRequired)
	}

	pending, ok := h.takeCLIAuthorization(reqCtx, cliAuthorizeRequestKeyPrefix+in.RequestID)
	if !ok {
		return h.BadRequest(ctx, ErrCLIAuthorizationNotFound)
	}

	redirectOpts := []httpsling.Option{httpsling.Get(pending.RedirectURI), httpsling.QueryParam(cliAuthorizeStateParam, pending.State)}

	switch {
	case in.Approved && pending.OrganizationID != "" && pending.OrganizationID != caller.OrganizationID:
		return h.Forbidden(ctx, ErrCLIAuthorizationOrganizationMismatch)
	case in.Approved:
		code, err := h.storeCLIAuthorization(reqCtx, cliAuthorizeCodeKeyPrefix, cliAuthorizeCodeTTL, cliAuthorization{
			CodeChallenge:     pending.CodeChallenge,
			UserID:            caller.SubjectID,
			OrganizationID:    caller.OrganizationID,
			SSOOrganizationID: caller.SSOOrganizationID,
		})
		if err != nil {
			logx.FromContext(reqCtx).Error().Err(err).Msg("could not store cli login code")

			return h.InternalServerError(ctx, ErrProcessingRequest)
		}

		redirectOpts = append(redirectOpts, httpsling.QueryParam(cliAuthorizeCodeParam, code))
	default:
		redirectOpts = append(redirectOpts, httpsling.QueryParam(cliAuthorizeErrorParam, models.CLIAuthorizeDenied))
	}

	redirect, err := httpsling.Request(redirectOpts...)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("stored cli login redirect uri is not a valid url")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	return h.Success(ctx, models.CLIAuthorizeDecisionResponse{
		Success:     true,
		RedirectURI: redirect.URL.String(),
	})
}

// CLITokenHandler exchanges the single use code of an approved CLI login, proven with the PKCE verifier, for a
// session issued to the user and organization bound at approval. The tokens are returned in the response body
func (h *Handler) CLITokenHandler(ctx echo.Context) error {
	in, err := BindAndValidate[models.CLITokenRequest](ctx)
	if err != nil {
		metrics.RecordLogin(false)

		return h.InvalidInput(ctx, err)
	}

	reqCtx := ctx.Request().Context()

	// the code is consumed before the verifier is checked so a failed exchange cannot be retried
	approved, ok := h.takeCLIAuthorization(reqCtx, cliAuthorizeCodeKeyPrefix+in.Code)
	if !ok {
		metrics.RecordLogin(false)

		return h.BadRequest(ctx, ErrCLIAuthorizationCodeInvalid)
	}

	if subtle.ConstantTimeCompare([]byte(oauth2.S256ChallengeFromVerifier(in.CodeVerifier)), []byte(approved.CodeChallenge)) != 1 {
		metrics.RecordLogin(false)

		return h.BadRequest(ctx, ErrCLICodeVerifierMismatch)
	}

	user, err := h.getUserDetailsByID(auth.WithInternalReadContext(reqCtx), approved.UserID)
	if err != nil {
		metrics.RecordLogin(false)

		return h.BadRequest(ctx, ErrLoginFailed)
	}

	if user.Edges.Setting.Status != enums.UserStatusActive || !user.Edges.Setting.EmailConfirmed {
		metrics.RecordLogin(false)
		logx.FromContext(reqCtx).Info().Str("user_id", user.ID).Msg("user not active or email not verified, unable to complete cli login")

		return h.BadRequest(ctx, ErrLoginFailed)
	}

	userCtx := auth.WithCallerSSOOrganization(setAuthenticatedContext(reqCtx, user), approved.SSOOrganizationID)

	authData, err := h.AuthManager.GenerateUserAuthSessionWithOrg(userCtx, ctx.Response().Writer, user, approved.OrganizationID, false)
	if err != nil {
		metrics.RecordLogin(false)
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to create new auth session for cli login")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	metrics.RecordLogin(true)

	return h.Success(ctx, models.LoginResponse{
		Success:  true,
		Message:  "success",
		AuthData: *authData,
	})
}

// storeCLIAuthorization stores the entry under a new random identifier and returns that identifier
func (h *Handler) storeCLIAuthorization(ctx context.Context, keyPrefix string, ttl time.Duration, entry cliAuthorization) (string, error) {
	id, err := auth.GenerateOAuthState(cliAuthorizeEntropyBytes)
	if err != nil {
		return "", err
	}

	buf, err := json.Marshal(entry)
	if err != nil {
		return "", err
	}

	if err := h.SessionConfig.RedisStore.StoreSessionWithExpiration(ctx, keyPrefix+id, string(buf), ttl); err != nil {
		return "", err
	}

	return id, nil
}

// takeCLIAuthorization loads and deletes the entry in one step so it can only ever be used once
func (h *Handler) takeCLIAuthorization(ctx context.Context, key string) (cliAuthorization, bool) {
	var entry cliAuthorization

	data, err := h.SessionConfig.RedisStore.TakeSession(ctx, key)
	if err != nil || data == "" {
		return entry, false
	}

	if err := json.Unmarshal([]byte(data), &entry); err != nil {
		return entry, false
	}

	return entry, true
}
