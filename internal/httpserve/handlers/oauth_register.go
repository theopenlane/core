package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	echo "github.com/theopenlane/echox"
	"golang.org/x/oauth2"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/providers/github"
	"github.com/theopenlane/iam/providers/google"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/v2/internal/ent/privacy/token"
	entval "github.com/theopenlane/core/v2/internal/ent/validator"
	sso "github.com/theopenlane/core/v2/pkg/ssoutils"
)

// OauthRegister returns the TokenResponse for a verified authenticated external oauth user
func (h *Handler) OauthRegister(ctx echo.Context) error {
	in, err := BindAndValidate[models.OauthTokenRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := ctx.Request().Context()

	ctxWithToken := token.NewContextWithOauthTooToken(reqCtx, in.Email)

	// create oauth2 token from request input
	tok := &oauth2.Token{
		AccessToken: in.ClientToken,
	}

	// verify the token provided to ensure the user is valid
	providerUserID, err := h.verifyClientToken(ctxWithToken, in.AuthProvider, tok, in.Email)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	// the account id comes from the provider, never from the request
	in.ExternalUserID = providerUserID

	// check if users exists and create if not, updates last seen of existing user
	user, err := h.CheckAndCreateProviderUser(ctxWithToken, in.Name, in.Email, enums.AuthProvider(strings.ToUpper(in.AuthProvider)), providerUserID, in.Image)
	if err != nil {
		switch {
		case errors.Is(err, entval.ErrEmailNotAllowed):
			logx.FromContext(reqCtx).Error().Err(err).Str("email", in.Email).Msg("email not allowed during registration")

			return h.InvalidInput(ctx, err)
		case errors.Is(err, ErrOauthAccountMismatch):
			logx.FromContext(reqCtx).Error().Err(err).Str("email", in.Email).Msg("email linked to a different provider account")

			return h.BadRequest(ctx, err)
		}

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	// set user to verified
	if !user.Edges.Setting.EmailConfirmed {
		if err := h.setEmailConfirmed(ctxWithToken, user); err != nil {
			logx.FromContext(reqCtx).Error().Err(err).Msg("unable to set email as verified")

			return h.InternalServerError(ctx, ErrProcessingRequest)
		}

		if err := h.notifyJoinableOrganizations(ctxWithToken, user); err != nil {
			logx.FromContext(reqCtx).Error().Err(err).Msg("unable to notify user of organizations accepting requests to join")

			return h.InternalServerError(ctx, ErrProcessingRequest)
		}
	}

	readCtx := auth.WithInternalReadContext(reqCtx)

	orgID := in.OrgID
	if orgID == "" {
		orgID, err = h.getUserDefaultOrgID(readCtx, user.ID)
		if err != nil {
			return h.InternalServerError(ctx, ErrProcessingRequest)
		}
	}

	orgStatus, err := h.fetchSSOStatus(readCtx, orgID, user.ID)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to resolve sso enforcement for user")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	if orgStatus.Enforced {
		return ctx.Redirect(http.StatusFound, sso.SSOLogin(ctx.Echo(), orgID))
	}

	pendingRequest := tfaAuthenticationRequest{
		UserID:         user.ID,
		OrganizationID: in.OrgID,
	}

	switch {
	case user.Edges.Setting.IsTfaEnabled:
		return h.startTFAAuthentication(ctx, pendingRequest)
	case orgStatus.OrgTFAEnforced:
		return h.startTFAEnrollment(ctx, user, pendingRequest)
	}

	// create claims for verified user, with the user as the caller so the org access check runs
	authData, err := h.AuthManager.GenerateOauthAuthSession(setAuthenticatedContext(ctxWithToken, user), ctx.Response().Writer, user, *in)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to create new auth session")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	out := models.LoginResponse{
		Success:    true,
		TFAEnabled: user.Edges.Setting.IsTfaEnabled,
		Message:    "success",
		AuthData:   *authData,
	}

	// Return the access token
	return h.Success(ctx, out)
}

// verifyClientToken verifies the provided access token from an external oauth2 provider is valid and matches the user's email,
// returning the user's account id at the provider; supported providers are Github and Google
func (h *Handler) verifyClientToken(ctx context.Context, provider string, token *oauth2.Token, email string) (string, error) {
	switch strings.ToLower(provider) {
	case githubProvider:
		config := h.getGithubOauth2Config()
		cc := github.ClientConfig{IsMock: h.IsTest}

		githubUser, err := github.VerifyClientToken(ctx, token, config, email, &cc)
		if err != nil {
			return "", err
		}

		return strconv.FormatInt(githubUser.GetID(), 10), nil
	case googleProvider:
		config := h.getGoogleOauth2Config()

		googleUser, err := google.VerifyClientToken(ctx, token, config, email)
		if err != nil {
			return "", err
		}

		return googleUser.Id, nil
	default:
		return "", ErrInvalidProvider
	}
}
