package handlers

import (
	"slices"

	echo "github.com/theopenlane/echox"

	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/logx"
)

// RefreshHandler allows users to refresh their access token using their refresh token
func (h *Handler) RefreshHandler(ctx echo.Context) error {
	req, err := BindAndValidate[models.RefreshRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := ctx.Request().Context()

	// verify the refresh token
	claims, err := h.TokenManager.Verify(req.RefreshToken)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("error verifying token")

		return h.BadRequest(ctx, ErrUnableToVerifyToken)
	}

	// only refresh tokens carry the refresh audience, access and impersonation tokens cannot be exchanged for a new pair
	if !slices.Contains(claims.Audience, h.TokenManager.RefreshAudience()) {
		logx.FromContext(reqCtx).Info().Str("userID", claims.Subject).Msg("token presented for refresh is not a refresh token")

		return h.BadRequest(ctx, ErrUnableToVerifyToken)
	}

	if claims.SSOOrgID != "" && claims.SSOOrgID != claims.OrgID {
		return h.Unauthorized(ctx, auth.ErrSSOSessionRestricted)
	}

	// an enrollment-only session is never exchanged for a full one
	if claims.TFAEnrollmentRequired {
		logx.FromContext(reqCtx).Info().Str("userID", claims.Subject).Msg("token presented for refresh belongs to an enrollment-only session")

		return h.Unauthorized(ctx, auth.ErrTFAEnrollmentRequired)
	}

	// check user in the database, sub == claims subject and ensure only one record is returned
	// the refresh token is verified but there is no caller yet, the lookup is pinned to the token subject
	user, err := h.getUserDetailsByID(auth.WithInternalReadContext(reqCtx), claims.Subject)
	if err != nil {
		if ent.IsNotFound(err) {
			logx.FromContext(reqCtx).Info().Str("userID", claims.Subject).Msg("user not found during token refresh")

			return h.NotFound(ctx, ErrProcessingRequest)
		}

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	// ensure the user is still active
	if user.Edges.Setting == nil || user.Edges.Setting.Status != enums.UserStatusActive {
		logx.FromContext(reqCtx).Info().Str("userID", user.ID).Msg("user not active during token refresh")

		return h.NotFound(ctx, ErrProcessingRequest)
	}

	status, err := h.fetchSSOStatus(auth.WithInternalReadContext(reqCtx), claims.OrgID, user.ID)
	if err != nil {
		if ent.IsNotFound(err) {
			return h.Unauthorized(ctx, ErrAuthenticationRequired)
		}

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	if status.Enforced && claims.SSOOrgID == "" {
		authURL, state, err := h.generateSSOAuthURL(ctx, claims.OrgID)
		if err != nil {
			return h.BadRequest(ctx, err)
		}

		if err := h.storeSS0State(ctx, state, user.ID); err != nil {
			return h.InternalServerError(ctx, ErrProcessingRequest)
		}

		return h.Success(ctx, &models.RefreshResponse{
			Success:     true,
			NeedsSSO:    true,
			RedirectURI: authURL,
		})
	}

	if status.OrgTFAEnforced && !user.Edges.Setting.IsTfaEnabled {
		return h.startTFAEnrollment(ctx, user, tfaAuthenticationRequest{
			UserID:            user.ID,
			OrganizationID:    claims.OrgID,
			SSOOrganizationID: claims.SSOOrgID,
		})
	}

	// get modules on refresh
	modules, err := rule.GetFeaturesForSpecificOrganization(reqCtx, claims.OrgID)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("error obtaining org features for claims, skipping modules in JWT")
	}

	claims.Modules = modules

	// UserID is not on the refresh token, so we need to set it now
	claims.UserID = user.ID

	accessToken, refreshToken, err := h.TokenManager.CreateTokenPair(claims)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("error creating token pair")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	// set cookies on request with the access and refresh token
	auth.SetAuthCookies(ctx.Response().Writer, accessToken, refreshToken, *h.SessionConfig.CookieConfig)

	// set sessions in response
	if _, err = h.SessionConfig.CreateAndStoreSession(reqCtx, ctx.Response().Writer, user.ID); err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("error storing session")

		return err
	}

	out := &models.RefreshResponse{
		Success:      true,
		Message:      "success",
		AccessToken:  accessToken,
		RefreshToken: refreshToken,
	}

	return h.Success(ctx, out)
}
