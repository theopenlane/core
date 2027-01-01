package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/utils/rout"
	"gotest.tools/v3/assert"

	"github.com/theopenlane/core/common/enums"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/oauthserver"
)

func graphQLPost(t *testing.T, query, operationName string) echo.Context {
	t.Helper()

	body := map[string]string{"query": query}
	if operationName != "" {
		body["operationName"] = operationName
	}

	raw, err := json.Marshal(body)
	assert.NilError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/query", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")

	return echo.New().NewContext(req, httptest.NewRecorder())
}

func TestEnforceOAuthAccessReadOnlyBlocksMutations(t *testing.T) {
	const mutation = `deleteControl(id: "01HZZZZZZZZZZZZZZZZZZZZZZZ") { deletedID }`

	grants := map[string]oauthserver.CallerGrant{
		"read all": {
			ID:     "grant-read-all",
			Kind:   enums.OAuthGrantKindUser,
			Access: enums.OAuthAccessLevelRead,
			Scopes: []string{oauthserver.ScopeRead},
		},
		"read one object": {
			ID:     "grant-read-control",
			Kind:   enums.OAuthGrantKindUser,
			Access: enums.OAuthAccessLevelRead,
			Scopes: []string{"control:read"},
		},
	}

	mutations := []struct {
		name          string
		query         string
		operationName string
	}{
		{name: "plain mutation", query: "mutation { " + mutation + " }"},
		{name: "no space after keyword", query: "mutation{ " + mutation + " }"},
		{name: "newline after keyword", query: "mutation\n{ " + mutation + " }"},
		{name: "tab after keyword", query: "mutation\t{ " + mutation + " }"},
		{name: "named with variables", query: "mutation Del($id: ID!) { deleteControl(id: $id) { deletedID } }"},
		{name: "leading comment", query: "# just reading\nmutation { " + mutation + " }"},
		{
			name:          "query first, mutation selected by operationName",
			query:         "query A { __typename } mutation B { " + mutation + " }",
			operationName: "B",
		},
	}

	for grantName, grant := range grants {
		for _, m := range mutations {
			t.Run(grantName+"/"+m.name, func(t *testing.T) {
				err := enforceOAuthAccess(graphQLPost(t, m.query, m.operationName), grant)

				assert.Check(t, err != nil, "read-only application was allowed to run a mutation")
				assert.Check(t, isOAuthAccessDenied(err))
			})
		}
	}
}

func TestEnforceOAuthAccessReadOnlyAllowsQueries(t *testing.T) {
	grant := oauthserver.CallerGrant{
		ID:     "grant-read-all",
		Kind:   enums.OAuthGrantKindUser,
		Access: enums.OAuthAccessLevelRead,
		Scopes: []string{oauthserver.ScopeRead},
	}

	queries := []struct {
		name          string
		query         string
		operationName string
	}{
		{name: "anonymous query", query: "{ __typename }"},
		{name: "named query", query: "query Self { __typename }"},
		{name: "leading comment", query: "# hi\nquery { __typename }"},
		{
			name:          "query selected next to a mutation",
			query:         "query A { __typename } mutation B { deleteControl(id: \"x\") { deletedID } }",
			operationName: "A",
		},
	}

	for _, q := range queries {
		t.Run(q.name, func(t *testing.T) {
			assert.NilError(t, enforceOAuthAccess(graphQLPost(t, q.query, q.operationName), grant))
		})
	}
}

func TestEnforceOAuthAccessReadOnlyRESTWrite(t *testing.T) {
	grant := oauthserver.CallerGrant{
		ID:     "grant-read-all",
		Kind:   enums.OAuthGrantKindUser,
		Access: enums.OAuthAccessLevelRead,
		Scopes: []string{oauthserver.ScopeRead},
	}

	c := echo.New().NewContext(httptest.NewRequest(http.MethodPost, "/v1/integrations/abc/disconnect", nil), httptest.NewRecorder())

	assert.ErrorIs(t, enforceOAuthAccess(c, grant), rule.ErrOAuthAppReadOnly)
}

func TestEnforceOAuthAccessWriteAppRESTWrite(t *testing.T) {
	grants := map[string]oauthserver.CallerGrant{
		"personal write all": {
			ID:     "grant-write-all",
			Kind:   enums.OAuthGrantKindUser,
			Access: enums.OAuthAccessLevelWrite,
			Scopes: []string{oauthserver.ScopeRead, oauthserver.ScopeWrite},
		},
		"organization install": {
			ID:     "grant-org",
			Kind:   enums.OAuthGrantKindOrganization,
			Access: enums.OAuthAccessLevelWrite,
		},
	}

	for name, grant := range grants {
		t.Run(name, func(t *testing.T) {
			c := echo.New().NewContext(httptest.NewRequest(http.MethodPost, "/v1/integrations/abc/disconnect", nil), httptest.NewRecorder())
			assert.ErrorIs(t, enforceOAuthAccess(c, grant), ErrOAuthAppRESTWrite)

			read := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/v1/integrations", nil), httptest.NewRecorder())
			assert.NilError(t, enforceOAuthAccess(read, grant))
		})
	}
}

func TestRedeemOAuthAccessTokenWithoutIssuer(t *testing.T) {
	conf := NewAuthOptions()

	token, held, err := redeemOAuthAccessToken(t.Context(), &conf, "tolo_token")
	assert.ErrorIs(t, err, rout.ErrInvalidCredentials)
	assert.Check(t, token == nil)
	assert.Check(t, !held)
}

func TestAuthenticateAccessGrantTokenAnonymousNotAllowed(t *testing.T) {
	conf := NewAuthOptions(WithAllowAnonymous(false))
	c := echo.New().NewContext(httptest.NewRequest(http.MethodGet, "/query", nil), httptest.NewRecorder())

	err := authenticateAccessGrantToken(c, &conf, &ent.OauthToken{AccessGrantID: "grant"})
	assert.ErrorIs(t, err, ErrAnonymousAccessNotAllowed)
}
