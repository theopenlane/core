package handlers

import (
	"errors"
	"time"

	"entgo.io/ent/dialect/sql"
	echo "github.com/theopenlane/echox"

	"github.com/theopenlane/iam/tokens"

	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/privacy/token"
	"github.com/theopenlane/logx"
)

// VerifyEmail is the handler for the email verification endpoint
func (h *Handler) VerifyEmail(ctx echo.Context) error {
	in, err := BindAndValidate[models.VerifyRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := ctx.Request().Context()

	// setup viewer context
	ctxWithToken := token.NewContextWithVerifyToken(reqCtx, in.Token)

	entUser, err := h.getUserByEVToken(ctxWithToken, in.Token)
	if err != nil {
		if generated.IsNotFound(err) {
			return h.BadRequest(ctx, err)
		}

		logx.FromContext(reqCtx).Error().Err(err).Msg("error retrieving user token")

		return h.InternalServerError(ctx, ErrUnableToVerifyEmail)
	}

	// create email verification
	user := &User{
		ID:    entUser.ID,
		Email: entUser.Email,
	}

	userCtx := setAuthenticatedContext(ctxWithToken, entUser)

	// single-use: reject a replay instead of re-issuing a session
	if entUser.Edges.Setting.EmailConfirmed {
		logx.FromContext(reqCtx).Error().Err(ErrEmailAlreadyConfirmed).Msg("email verify token replayed")

		return h.BadRequest(ctx, ErrEmailAlreadyConfirmed)
	}

	// set tokens for request
	if err := user.setUserTokens(entUser, in.Token); err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to set user tokens for request")

		return h.BadRequest(ctx, err)
	}

	// Construct the user token from the database fields
	t := &tokens.VerificationToken{
		Email: entUser.Email,
	}

	if t.ExpiresAt, err = user.GetVerificationExpires(); err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to parse expiration")

		return h.InternalServerError(ctx, ErrUnableToVerifyEmail)
	}

	// Verify the token with the stored secret
	if err = t.Verify(user.GetVerificationToken(), user.EmailVerificationSecret); err != nil {
		if errors.Is(err, tokens.ErrTokenExpired) {
			userCtx = token.NewContextWithSignUpToken(userCtx, user.Email)

			meowtoken, err := h.storeAndSendEmailVerificationToken(userCtx, user)
			if err != nil {
				logx.FromContext(reqCtx).Error().Err(err).Msg("unable to resend verification token")

				return h.InternalServerError(ctx, ErrUnableToVerifyEmail)
			}

			out := &models.VerifyResponse{
				Success: false,
				ID:      meowtoken.ID,
				Email:   user.Email,
				Message: "Token expired, a new token has been issued. Please check your email and try again.",
			}

			return h.Created(ctx, out)
		}

		return h.BadRequest(ctx, err)
	}

	if err := h.setEmailConfirmed(userCtx, entUser); err != nil {
		return h.BadRequest(ctx, err)
	}

	if err := h.notifyJoinableOrganizations(userCtx, entUser); err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to notify user of organizations accepting requests to join")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	orgID, err := h.getUserDefaultOrgID(userCtx, entUser.ID)
	if err != nil {
		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	status, err := h.fetchSSOStatus(userCtx, orgID, entUser.ID)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to resolve sso enforcement for user")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	isTFARequired := status.OrgTFAEnforced && !entUser.Edges.Setting.IsTfaEnabled
	authData, err := h.AuthManager.GenerateUserAuthSessionWithOrg(userCtx, ctx.Response().Writer, entUser, "", isTFARequired)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to create new auth session")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	out := &models.VerifyResponse{
		ID:               entUser.ID,
		Email:            entUser.Email,
		Success:          true,
		Message:          "success",
		AuthData:         *authData,
		TFASetupRequired: isTFARequired,
	}

	return h.Success(ctx, out)
}

// setUserTokens sets the fields to verify the email
func (u *User) setUserTokens(user *generated.User, reqToken string) error {
	tokens := user.Edges.EmailVerificationTokens
	for _, t := range tokens {
		if t.Token == reqToken && t.Email == user.Email {
			u.EmailVerificationToken = sql.NullString{String: t.Token, Valid: true}
			u.EmailVerificationSecret = *t.Secret
			u.EmailVerificationExpires = sql.NullString{String: t.TTL.Format(time.RFC3339Nano), Valid: true}

			return nil
		}
	}

	return ErrNotFound
}
