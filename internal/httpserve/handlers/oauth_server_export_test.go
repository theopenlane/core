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

// AppForResource exposes appForResource to the handlers_test package
func (c OAuthServerConfig) AppForResource(resource string) (OAuthApp, bool) {
	return c.appForResource(resource)
}

// CheckOAuthAccess exposes checkOAuthAccess to the handlers_test package
func (h *Handler) CheckOAuthAccess(ctx context.Context, orgID, clientID, resource string) error {
	return h.checkOAuthAccess(ctx, orgID, clientID, resource)
}

// AppForIntrospectionSecret exposes appForIntrospectionSecret to the handlers_test package
func (c OAuthServerConfig) AppForIntrospectionSecret(secret string) (OAuthApp, bool) {
	return c.appForIntrospectionSecret(secret)
}

// IssueOAuthTokens mints an access and refresh token pair under grant for resource, as a code exchange would
func (h *Handler) IssueOAuthTokens(ctx context.Context, grant *ent.OauthGrant, resource string) (*iamoauth.TokenResponse, error) {
	redeemed := &ent.OauthToken{
		ClientID: grant.ClientID,
		Resource: resource,
		UserID:   grant.UserID,
		Edges:    ent.OauthTokenEdges{OauthGrant: grant},
	}

	resp, oerr := h.issueOAuthTokens(ctx, redeemed)
	if oerr != nil {
		return nil, oerr
	}

	return resp, nil
}
