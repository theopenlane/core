package handlers

import (
	echo "github.com/theopenlane/echox"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/sessions"

	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/logx"
)

// SwitchHandler is responsible for handling requests to the `/switch` endpoint, and changing the user's logged in organization context
func (h *Handler) SwitchHandler(ctx echo.Context) error {
	in, err := BindAndValidate[models.SwitchOrganizationRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := ctx.Request().Context()

	// only a user signed in with their own session can switch, tokens and impersonation sessions cannot mint a new session
	caller, ok := auth.InteractiveUserCallerFromContext(reqCtx)
	if !ok {
		return h.Unauthorized(ctx, ErrAuthenticationRequired)
	}

	// ensure the user is not already in the target organization
	if caller.OrganizationID == in.TargetOrganizationID {
		return h.BadRequest(ctx, ErrAlreadySwitchedIntoOrg)
	}

	// get user from database by subject
	user, err := h.getUserDetailsByID(reqCtx, caller.SubjectID)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to get user by subject")

		return h.BadRequest(ctx, err)
	}

	// check if SSO is enforced for the target organization, then apply owner, per-user, and per-domain
	// exemptions to decide whether this user must be redirected through the SSO login flow.
	internalCtx := auth.WithInternalReadContext(reqCtx)
	status, err := h.fetchSSOStatus(internalCtx, in.TargetOrganizationID, user.ID)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to resolve sso enforcement for organization switch")
		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	// fetchSSOStatus already applied this user's exemption, so status.Enforced reflects whether they
	// must be redirected through SSO for the target organization
	if status.Enforced {
		authURL, state, err := h.generateSSOAuthURL(ctx, in.TargetOrganizationID)
		if err != nil {
			logx.FromContext(reqCtx).Error().Err(err).Msg("unable to generate SSO auth URL")
			return h.BadRequest(ctx, err)
		}

		if caller.SSOOrganizationID == "" {
			confirmation, err := auth.GenerateOAuthState(stateLength)
			if err != nil {
				logx.FromContext(reqCtx).Error().Err(err).Msg("could not generate the sso flow confirmation")

				return h.InternalServerError(ctx, ErrProcessingRequest)
			}

			if err := h.SessionConfig.RedisStore.StoreSessionWithExpiration(reqCtx, ssoConfirmedKey(state, confirmation), user.ID, ssoConfirmedTTL); err != nil {
				logx.FromContext(reqCtx).Error().Err(err).Msg("could not store the sso flow starter in redis")

				return h.InternalServerError(ctx, ErrProcessingRequest)
			}

			sessions.SetCookie(ctx.Response().Writer, confirmation, ssoConfirmedCookieName, *h.SessionConfig.CookieConfig)
		}

		sessions.SetCookie(ctx.Response().Writer, authenticatedUserSSOCookieValue, authenticatedUserSSOCookieName, *h.SessionConfig.CookieConfig)

		out := &models.SwitchOrganizationResponse{
			Success:     true,
			RedirectURI: authURL,
			NeedsSSO:    true,
		}

		return h.Success(ctx, out)
	}

	if caller.SSOOrganizationID != "" {
		return h.Success(ctx, &models.SwitchOrganizationResponse{
			Success:    true,
			NeedsLogin: true,
		})
	}

	// check if TFA is enforced for the target organization and user doesn't have TFA enabled
	if status.OrgTFAEnforced {
		// Check if user has TFA enabled
		if user.Edges.Setting == nil || !user.Edges.Setting.IsTfaEnabled {
			out := &models.SwitchOrganizationResponse{
				Success:  true,
				NeedsTFA: true,
			}

			return h.Success(ctx, out)
		}
	}

	// create new claims for the user
	authData, err := h.AuthManager.GenerateUserAuthSessionWithOrg(reqCtx, ctx.Response().Writer, user, in.TargetOrganizationID, false)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to create new auth session")

		return h.Unauthorized(ctx, err)
	}

	// set the out attributes we send back to the client only on success
	out := &models.SwitchOrganizationResponse{
		Success:  true,
		AuthData: *authData,
	}

	return h.Success(ctx, out)
}
