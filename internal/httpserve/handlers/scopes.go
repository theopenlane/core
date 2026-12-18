package handlers

import (
	"context"

	echo "github.com/theopenlane/echox"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/common/fgascopes"
	models "github.com/theopenlane/core/common/openapi"
)

// ScopesHandler lists available scopes that can be used for api tokens
func (h *Handler) ScopesHandler(ctx echo.Context) error {
	return ProcessAuthenticatedRequest(ctx, h,
		func(_ context.Context, _ *models.ScopesRequest, _ *auth.Caller) (*models.ScopesResponse, error) {
			resp := &models.ScopesResponse{
				Success: true,
				Scopes:  fgax.ScopeOptions(fgascopes.ServiceScopes),
			}

			return resp, nil
		})
}
