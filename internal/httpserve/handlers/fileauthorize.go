package handlers

import (
	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/sessions"
	"github.com/theopenlane/logx"

	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/core/v2/pkg/objects/storage/proxy"
)

// RequireSession returns the session middleware for endpoints reached with only the session cookie: the request must
// present a valid session, and one is never created for a request that has none
func (h *Handler) RequireSession() echo.MiddlewareFunc {
	config := *h.SessionConfig
	config.Skipper = nil
	config.FallbackUserID = nil

	return sessions.LoadAndSaveWithConfig(config)
}

// FileAuthorizeHandler tells the storage worker which stored object to serve for a file URL: the file access token
// must verify for the file in the path, and the session on the request must belong to the caller the token names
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

	userID, err := sessions.UserIDFromContext(reqCtx)
	if err != nil {
		logx.FromContext(reqCtx).Debug().Err(err).Msg("file request carries no session user")

		return h.Unauthorized(ctx, ErrUnauthorized)
	}

	if access.FileID != in.ID || access.SubjectID != userID {
		logx.FromContext(reqCtx).Debug().Msg("file access token does not name the requested file and session user")

		return h.Forbidden(ctx, ErrUnauthorized)
	}

	return h.Success(ctx, models.FileAuthorizeResponse{Key: access.ObjectKey, ContentType: access.ContentType, FileName: access.FileName})
}
