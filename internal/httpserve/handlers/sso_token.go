package handlers

import (
	"errors"

	apimodels "github.com/theopenlane/core/common/openapi"
	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/sessions"
	"github.com/theopenlane/logx"
)

var errInvalidTokenType = errors.New("invalid token type")

// SSOTokenAuthorizeHandler marks a token as authorized for SSO for an organization
func (h *Handler) SSOTokenAuthorizeHandler(ctx echo.Context) error {
	in, err := BindAndValidate[apimodels.SSOTokenAuthorizeRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := auth.WithInternalReadContext(ctx.Request().Context())

	switch in.TokenType {
	case "api":
		if _, err := h.DBClient.APIToken.Get(reqCtx, in.TokenID); err != nil {
			logx.FromContext(reqCtx).Error().Err(err).Msg("unable to find api token for SSO")

			return h.BadRequest(ctx, err)
		}
	case "personal":
		if _, err := h.DBClient.PersonalAccessToken.Get(reqCtx, in.TokenID); err != nil {
			logx.FromContext(reqCtx).Error().Err(err).Msg("unable to find personal access token")

			return h.BadRequest(ctx, err)
		}
	case "oauth":
		if _, err := h.DBClient.OauthGrant.Get(reqCtx, in.TokenID); err != nil {
			logx.FromContext(reqCtx).Error().Err(err).Msg("unable to find oauth grant for SSO")

			return h.BadRequest(ctx, err)
		}
	default:
		return h.BadRequest(ctx, errInvalidTokenType)
	}

	authURL, _, err := h.generateSSOAuthURL(ctx, in.OrganizationID)
	if err != nil {
		return h.BadRequest(ctx, err)
	}

	// set token-specific cookies for the token SSO flow
	cfg := *h.SessionConfig.CookieConfig

	sessions.SetCookies(ctx.Response().Writer, cfg, map[string]string{
		"token_id":                     in.TokenID,
		"token_type":                   in.TokenType,
		authenticatedUserSSOCookieName: authenticatedUserSSOCookieValue,
	})

	out := apimodels.SSOLoginResponse{
		Success:     true,
		RedirectURI: authURL,
	}

	return h.Success(ctx, out)
}
