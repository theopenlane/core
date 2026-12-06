package handlers_test

import (
	"testing"

	"github.com/theopenlane/iam/auth"
	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/oauthgrant"
	"github.com/theopenlane/core/v2/internal/oauthserver"
)

func TestUpsertOAuthGrantReconsent(t *testing.T) {
	suite := suite.setupParallelTest(t)

	testCases := []struct {
		name         string
		kind         enums.OAuthGrantKind
		access       enums.OAuthAccessLevel
		scopes       []string
		narrowScopes []string
	}{
		{
			name:         "organization install",
			kind:         enums.OAuthGrantKindOrganization,
			scopes:       []string{"control:read", "program:read"},
			narrowScopes: []string{"control:read"},
		},
		{
			name:         "personal connection",
			kind:         enums.OAuthGrantKindUser,
			access:       enums.OAuthAccessLevelWrite,
			scopes:       []string{oauthserver.ScopeRead, oauthserver.ScopeWrite},
			narrowScopes: []string{oauthserver.ScopeRead},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := ent.NewContext(suite.testUser1.UserCtx, suite.db)
			orgID := suite.testUser1.OrganizationID
			client := &iamoauth.Client{ID: "https://" + ulids.New().String() + ".example.com/client.json", Name: "test app"}

			first, err := suite.h.UpsertOAuthGrant(ctx, orgID, suite.testUser1.ID, client, tc.kind, tc.access, tc.scopes)
			assert.NilError(t, err)

			t.Cleanup(func() {
				_, err := suite.db.OauthGrant.Delete().Where(oauthgrant.ClientID(client.ID)).Exec(auth.WithInternalOperationContext(ctx))
				assert.NilError(t, err)
			})

			second, err := suite.h.UpsertOAuthGrant(ctx, orgID, suite.testUser1.ID, client, tc.kind, enums.OAuthAccessLevelRead, tc.narrowScopes)
			assert.NilError(t, err)
			assert.Check(t, is.Equal(first.ID, second.ID))
			assert.Check(t, is.DeepEqual(tc.narrowScopes, second.Scopes))

			count, err := suite.db.OauthGrant.Query().Where(oauthgrant.ClientID(client.ID), oauthgrant.IsActive(true)).Count(auth.WithInternalReadContext(ctx))
			assert.NilError(t, err)
			assert.Check(t, is.Equal(1, count))
		})
	}
}
