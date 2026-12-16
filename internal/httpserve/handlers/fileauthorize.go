package handlers

import (
	"errors"

	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/sessions"
	"github.com/theopenlane/logx"

	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/core/v2/pkg/objects/storage/proxy"
)

// RequireSessionOrBearer requires a valid session unless the request presents a bearer token for the handler to check
func (h *Handler) RequireSessionOrBearer() echo.MiddlewareFunc {
	config := *h.SessionConfig
	config.Skipper = hasBearerToken
	config.FallbackUserID = nil

	return sessions.LoadAndSaveWithConfig(config)
}

// hasBearerToken reports whether the request presents a bearer token
func hasBearerToken(ctx echo.Context) bool {
	_, err := auth.GetBearerToken(ctx)

	return err == nil
}

// fileCallerID returns the bearer's caller, else the session user; ErrUnauthorized when neither identifies a user
func (h *Handler) fileCallerID(ctx echo.Context) (string, error) {
	if !hasBearerToken(ctx) {
		userID, err := sessions.UserIDFromContext(ctx.Request().Context())
		if err != nil {
			logx.FromContext(ctx.Request().Context()).Debug().Err(err).Msg("file request carries no session user")

			return "", ErrUnauthorized
		}

		return userID, nil
	}

	authenticated, err := h.authenticateForwarded(ctx)
	if err != nil {
		return "", err
	}

	callerCtx := ctx.Request().Context()
	if !authenticated || auth.IsTFAEnrollmentRequiredFromContext(callerCtx) {
		return "", ErrUnauthorized
	}

	userID, err := auth.GetSubjectIDFromContext(callerCtx)
	if err != nil {
		logx.FromContext(callerCtx).Debug().Err(err).Msg("file request carries no authenticated user")

		return "", ErrUnauthorized
	}

	return userID, nil
}

// FileAuthorizeHandler tells the storage worker which stored object to serve for a file URL: the file access token
// must verify for the file in the path, and the session or bearer on the request must belong to the caller it names
func (h *Handler) FileAuthorizeHandler(ctx echo.Context) error {
	if ok, err := h.forwarderSecretPresented(ctx); !ok {
		return err
	}

	in, err := BindAndValidate[models.FileAuthorizeRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := logx.WithField(ctx.Request().Context(), "file_id", in.ID)

	access, err := proxy.VerifyFileAccessToken(h.TokenManager, in.Token)
	if err != nil {
		logx.FromContext(reqCtx).Debug().Err(err).Msg("file access token rejected")

		return h.Forbidden(ctx, ErrUnauthorized)
	}

	userID, err := h.fileCallerID(ctx)

	switch {
	case errors.Is(err, ErrUnauthorized):
		return h.Unauthorized(ctx, err)
	case err != nil:
		logx.FromContext(reqCtx).Error().Err(err).Msg("error authenticating file request")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	if access.FileID != in.ID || access.SubjectID != userID {
		logx.FromContext(reqCtx).Debug().Msg("file access token does not name the requested file and caller")

		return h.Forbidden(ctx, ErrUnauthorized)
	}

	return h.Success(ctx, models.FileAuthorizeResponse{Key: access.ObjectKey, ContentType: access.ContentType, FileName: access.FileName})
}
