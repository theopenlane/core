package handlers

import (
	"strings"

	echo "github.com/theopenlane/echox"
	"golang.org/x/oauth2"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/utils/passwd"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/logx"

	ent "github.com/theopenlane/core/v2/internal/ent/generated"
)

// ConfirmLoginHandler reissues the session of a signed in user who proves their own password or social login
func (h *Handler) ConfirmLoginHandler(ctx echo.Context) error {
	in, err := BindAndValidate[models.ConfirmLoginRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := ctx.Request().Context()

	caller, ok := auth.InteractiveUserCallerFromContext(reqCtx)
	if !ok {
		return h.Unauthorized(ctx, ErrAuthenticationRequired)
	}

	user, err := h.getUserDetailsByID(reqCtx, caller.SubjectID)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to get user by subject")

		return h.BadRequest(ctx, ErrLoginFailed)
	}

	if err := h.confirmUserCredential(ctx, user, in); err != nil {
		logx.FromContext(reqCtx).Info().Err(err).Str("user_id", user.ID).Msg("unable to confirm user credential")

		return h.BadRequest(ctx, ErrLoginFailed)
	}

	pendingRequest := tfaAuthenticationRequest{
		UserID:         user.ID,
		OrganizationID: caller.OrganizationID,
	}

	if user.Edges.Setting.IsTfaEnabled {
		return h.startTFAAuthentication(ctx, pendingRequest)
	}

	authData, err := h.generateAuthSession(ctx, user, false, caller.OrganizationID, "")
	if err != nil {
		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	return h.Success(ctx, models.LoginResponse{
		Success:  true,
		Message:  "success",
		AuthData: *authData,
	})
}

// confirmUserCredential verifies the password or the social provider token belongs to the user
func (h *Handler) confirmUserCredential(ctx echo.Context, user *ent.User, in *models.ConfirmLoginRequest) error {
	if in.Password != "" {
		if user.Password == nil {
			return ErrLoginFailed
		}

		valid, err := passwd.VerifyDerivedKey(*user.Password, in.Password)
		if err != nil || !valid {
			return ErrLoginFailed
		}

		return nil
	}

	reqCtx := ctx.Request().Context()

	providerUserID, err := h.verifyClientToken(reqCtx, in.AuthProvider, &oauth2.Token{AccessToken: in.ClientToken}, user.Email)
	if err != nil {
		return err
	}

	provider := enums.AuthProvider(strings.ToUpper(in.AuthProvider))

	linked, err := h.getUserByProviderID(reqCtx, provider, providerUserID)

	switch {
	case ent.IsNotFound(err):
		_, err = h.linkProviderUser(auth.WithInternalOperationContext(reqCtx), user, provider, providerUserID)

		return err
	case err != nil:
		return err
	case linked.ID != user.ID:
		return ErrOauthAccountMismatch
	}

	return nil
}
