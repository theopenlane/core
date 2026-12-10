package handlers

import (
	"context"

	iamoauth "github.com/theopenlane/iam/oauthserver"

	"github.com/theopenlane/core/common/enums"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
)

// UpsertOAuthGrant exposes upsertOAuthGrant to the handlers_test package
func (h *Handler) UpsertOAuthGrant(ctx context.Context, orgID, userID string, client *iamoauth.Client, kind enums.OAuthGrantKind, access enums.OAuthAccessLevel, scopes []string) (*ent.OauthGrant, error) {
	return h.upsertOAuthGrant(ctx, orgID, userID, client, &oauthInstall{kind: kind, access: access, scopes: scopes})
}
