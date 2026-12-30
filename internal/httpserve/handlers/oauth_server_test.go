package handlers_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/auth"
	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	apimodels "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/oauthgrant"
	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
	"github.com/theopenlane/core/v2/internal/oauthserver"
	"github.com/theopenlane/core/v2/internal/oauthserver/store"
	"github.com/theopenlane/core/v2/pkg/middleware/transaction"
)

const (
	testAPIResource = "https://api.example.com"
	testMCPResource = "https://mcp.example.com"

	testMCPIntrospectionSecret = "mcp-introspection-secret"

	testPartnerClientID      = "https://partner.example.com/oauth/client.json"
	testUnregisteredClientID = "https://unregistered.example.com/oauth/client.json"
)

var testOAuthServerConfig = oauthserver.Config{
	APIApp: "api",
	Apps: map[string]oauthserver.App{
		"mcp": {Resource: testMCPResource, Modules: []models.OrgModule{models.CatalogMCPAddon}, IntrospectionSecret: testMCPIntrospectionSecret, ExchangeTo: []string{"api"}, DisplayName: "Openlane MCP"},
		"api": {Resource: testAPIResource},
	},
	Clients: map[string]oauthserver.Client{
		"partner": {ClientID: testPartnerClientID, DisplayName: "Partner", Apps: []string{"api"}, Modules: []models.OrgModule{models.CatalogEntityManagementModule}},
	},
}

func newTestOAuthTokenIssuer(t *testing.T) *iamoauth.TokenIssuer {
	t.Helper()

	version, secret, err := tokens.GenerateAPITokenKeyMaterial()
	assert.NilError(t, err)

	_, key, err := ed25519.GenerateKey(rand.Reader)
	assert.NilError(t, err)

	tm, err := tokens.NewWithKey(key, tokens.Config{
		Audience:        "http://localhost:17608",
		Issuer:          "http://localhost:17608",
		AccessDuration:  time.Hour,
		RefreshDuration: 2 * time.Hour,
		RefreshOverlap:  -15 * time.Minute,
		APITokens: tokens.APITokenConfig{
			Enabled: true,
			Keys:    map[string]tokens.APITokenKeyConfig{version: {Secret: base64.StdEncoding.EncodeToString(secret), Status: "active"}},
		},
	})
	assert.NilError(t, err)

	issuer, err := iamoauth.NewTokenIssuer(tm)
	assert.NilError(t, err)

	return issuer
}

func introspectOAuthToken(t *testing.T, h *handlers.Handler, secret, token string) (int, handlers.OAuthIntrospection) {
	t.Helper()

	form := url.Values{iamoauth.ParamToken: {token}}
	req := httptest.NewRequest(http.MethodPost, handlers.OAuthIntrospectPath, strings.NewReader(form.Encode()))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	req.Header.Set(echo.HeaderAuthorization, "Bearer "+secret)

	rec := httptest.NewRecorder()
	tx := &transaction.Client{EntDBClient: h.DBClient}
	assert.NilError(t, tx.Middleware(h.OAuthIntrospectHandler)(echo.New().NewContext(req, rec)))

	var out handlers.OAuthIntrospection
	if rec.Code == http.StatusOK {
		assert.NilError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	}

	return rec.Code, out
}

func exchangeOAuthToken(t *testing.T, h *handlers.Handler, authorization string, form url.Values) (int, []byte) {
	t.Helper()

	form.Set(iamoauth.ParamGrantType, handlers.GrantTypeTokenExchange)

	req := httptest.NewRequest(http.MethodPost, iamoauth.TokenPath, strings.NewReader(form.Encode()))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	req.Header.Set(echo.HeaderAuthorization, authorization)

	rec := httptest.NewRecorder()
	tx := &transaction.Client{EntDBClient: h.DBClient}
	assert.NilError(t, tx.Middleware(h.OAuthTokenHandler)(echo.New().NewContext(req, rec)))

	return rec.Code, rec.Body.Bytes()
}

func revokeOAuthToken(t *testing.T, h *handlers.Handler, clientID, token string) {
	t.Helper()

	form := url.Values{iamoauth.ParamToken: {token}, iamoauth.ParamClientID: {clientID}}
	req := httptest.NewRequest(http.MethodPost, iamoauth.RevokePath, strings.NewReader(form.Encode()))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)

	rec := httptest.NewRecorder()
	tx := &transaction.Client{EntDBClient: h.DBClient}
	assert.NilError(t, tx.Middleware(h.OAuthRevokeHandler)(echo.New().NewContext(req, rec)))
	assert.Check(t, is.Equal(http.StatusOK, rec.Code))
}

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

func TestCheckOAuthAccess(t *testing.T) {
	suite := suite.setupParallelTest(t)

	withMCP := suite.userBuilder(context.Background())
	suite.enableModules(withMCP.ID, withMCP.OrganizationID, []models.OrgModule{models.CatalogBaseModule, models.CatalogMCPAddon})

	withoutMCP := suite.userBuilder(context.Background())
	suite.enableModules(withoutMCP.ID, withoutMCP.OrganizationID, []models.OrgModule{models.CatalogBaseModule, models.CatalogEntityManagementModule})

	h := &handlers.Handler{DBClient: suite.db, OAuthServerConfig: testOAuthServerConfig}
	ctx := ent.NewContext(context.Background(), suite.db)

	testCases := []struct {
		name     string
		orgID    string
		clientID string
		resource string
		expected error
	}{
		{
			name:     "org has the app module",
			orgID:    withMCP.OrganizationID,
			clientID: testUnregisteredClientID,
			resource: testMCPResource,
		},
		{
			name:     "org has the client module",
			orgID:    withoutMCP.OrganizationID,
			clientID: testPartnerClientID,
			resource: testAPIResource,
		},
		{
			name:     "org missing the client module",
			orgID:    withMCP.OrganizationID,
			clientID: testPartnerClientID,
			resource: testAPIResource,
			expected: handlers.ErrOAuthAppNotEnabled,
		},
		{
			name:     "org missing the app module",
			orgID:    withoutMCP.OrganizationID,
			resource: testMCPResource,
			expected: handlers.ErrOAuthAppNotEnabled,
		},
		{
			name:     "app without modules",
			orgID:    withoutMCP.OrganizationID,
			resource: testAPIResource,
		},
		{
			name:     "unknown resource",
			orgID:    withMCP.OrganizationID,
			resource: "https://other.example.com",
			expected: handlers.ErrOAuthUnknownResource,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := h.CheckOAuthAccess(ctx, tc.orgID, tc.clientID, tc.resource)
			if tc.expected != nil {
				assert.Check(t, is.ErrorIs(err, tc.expected))

				return
			}

			assert.NilError(t, err)
		})
	}
}

func TestCheckOAuthAccessModulesDisabled(t *testing.T) {
	h := &handlers.Handler{OAuthServerConfig: testOAuthServerConfig}
	ctx := context.Background()

	testCases := []struct {
		name     string
		resource string
		expected error
	}{
		{
			name:     "app with modules is allowed",
			resource: testMCPResource,
		},
		{
			name:     "app without modules is allowed",
			resource: testAPIResource,
		},
		{
			name:     "unknown resource fails closed",
			resource: "https://removed.example.com",
			expected: handlers.ErrOAuthUnknownResource,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			err := h.CheckOAuthAccess(ctx, ulids.New().String(), testUnregisteredClientID, tc.resource)
			if tc.expected != nil {
				assert.Check(t, is.ErrorIs(err, tc.expected))

				return
			}

			assert.NilError(t, err)
		})
	}
}

func TestOAuthIntrospectInactive(t *testing.T) {
	h := &handlers.Handler{OAuthServerConfig: testOAuthServerConfig}

	testCases := []struct {
		name         string
		auth         string
		form         url.Values
		expectedCode int
	}{
		{
			name:         "no token",
			auth:         "Bearer " + testMCPIntrospectionSecret,
			form:         url.Values{},
			expectedCode: http.StatusOK,
		},
		{
			name:         "not an oauth token",
			auth:         "Bearer " + testMCPIntrospectionSecret,
			form:         url.Values{iamoauth.ParamToken: {"tolp_personal_access_token"}},
			expectedCode: http.StatusOK,
		},
		{
			name:         "no introspection secret",
			form:         url.Values{iamoauth.ParamToken: {"tolo_access"}},
			expectedCode: http.StatusUnauthorized,
		},
		{
			name:         "wrong introspection secret",
			auth:         "Bearer nope",
			form:         url.Values{iamoauth.ParamToken: {"tolo_access"}},
			expectedCode: http.StatusUnauthorized,
		},
		{
			name:         "secret without the bearer scheme",
			auth:         testMCPIntrospectionSecret,
			form:         url.Values{iamoauth.ParamToken: {"tolo_access"}},
			expectedCode: http.StatusUnauthorized,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, handlers.OAuthIntrospectPath, strings.NewReader(tc.form.Encode()))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)

			if tc.auth != "" {
				req.Header.Set(echo.HeaderAuthorization, tc.auth)
			}

			rec := httptest.NewRecorder()

			err := h.OAuthIntrospectHandler(echo.New().NewContext(req, rec))
			assert.NilError(t, err)
			assert.Check(t, is.Equal(tc.expectedCode, rec.Code))

			if tc.expectedCode != http.StatusOK {
				return
			}

			var out handlers.OAuthIntrospection
			assert.NilError(t, json.Unmarshal(rec.Body.Bytes(), &out))
			assert.Check(t, is.DeepEqual(handlers.OAuthIntrospection{}, out))
		})
	}
}

func TestOAuthAppRemovedFromConfig(t *testing.T) {
	suite := suite.setupParallelTest(t)

	user := suite.userBuilder(context.Background())
	suite.enableModules(user.ID, user.OrganizationID, []models.OrgModule{models.CatalogBaseModule, models.CatalogMCPAddon})

	issuer := newTestOAuthTokenIssuer(t)
	h := &handlers.Handler{DBClient: suite.db, OAuthTokens: issuer, OAuthServerConfig: testOAuthServerConfig}

	ctx := ent.NewContext(user.UserCtx, suite.db)
	client := &iamoauth.Client{ID: "https://" + ulids.New().String() + ".example.com/client.json", Name: "test app"}

	grant, err := h.UpsertOAuthGrant(ctx, user.OrganizationID, user.ID, client, enums.OAuthGrantKindOrganization, enums.OAuthAccessLevelRead, []string{oauthserver.ScopeRead})
	assert.NilError(t, err)

	t.Cleanup(func() {
		_, err := suite.db.OauthGrant.Delete().Where(oauthgrant.ClientID(client.ID)).Exec(auth.WithInternalOperationContext(ctx))
		assert.NilError(t, err)
	})

	issued, err := h.IssueOAuthTokens(auth.WithInternalOperationContext(ctx), grant, testMCPResource)
	assert.NilError(t, err)

	code, out := introspectOAuthToken(t, h, testMCPIntrospectionSecret, issued.AccessToken)
	assert.Check(t, is.Equal(http.StatusOK, code))
	assert.Check(t, out.Active)
	assert.Check(t, is.Equal(testMCPResource, out.Aud))
	assert.Check(t, is.Equal(client.ID, out.ClientID))
	assert.Check(t, is.Equal(user.ID, out.Sub))
	assert.Check(t, is.Equal(user.OrganizationID, out.OrganizationID))

	removed := &handlers.Handler{
		DBClient:    suite.db,
		OAuthTokens: issuer,
		OAuthServerConfig: oauthserver.Config{
			Enabled: true,
			Apps:    map[string]oauthserver.App{"api": {Resource: testAPIResource, IntrospectionSecret: "api-introspection-secret"}},
		},
	}

	code, _ = introspectOAuthToken(t, removed, testMCPIntrospectionSecret, issued.AccessToken)
	assert.Check(t, is.Equal(http.StatusUnauthorized, code))

	code, out = introspectOAuthToken(t, removed, "api-introspection-secret", issued.AccessToken)
	assert.Check(t, is.Equal(http.StatusOK, code))
	assert.Check(t, !out.Active)

	form := url.Values{
		iamoauth.ParamGrantType:    {iamoauth.GrantTypeRefreshToken},
		iamoauth.ParamRefreshToken: {issued.RefreshToken},
		iamoauth.ParamClientID:     {client.ID},
	}
	req := httptest.NewRequest(http.MethodPost, "/oauth2/token", strings.NewReader(form.Encode()))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationForm)
	req = req.WithContext(ent.NewContext(context.Background(), suite.db))

	rec := httptest.NewRecorder()
	assert.NilError(t, removed.OAuthTokenHandler(echo.New().NewContext(req, rec)))
	assert.Check(t, is.Equal(http.StatusBadRequest, rec.Code))

	var oerr iamoauth.OAuthError
	assert.NilError(t, json.Unmarshal(rec.Body.Bytes(), &oerr))
	assert.Check(t, is.Equal(iamoauth.ErrCodeInvalidGrant, oerr.Code))
}

func TestCheckOAuthAccessClients(t *testing.T) {
	registeredOnly := testOAuthServerConfig
	registeredOnly.RegisteredClientsOnly = true

	withVisitorApp := testOAuthServerConfig
	withVisitorApp.Apps = map[string]oauthserver.App{"trustcenter": {Resource: "https://trust.example.com/mcp", VisitorSignInURL: "https://trust.example.com/connect"}}

	testCases := []struct {
		name     string
		config   oauthserver.Config
		clientID string
		resource string
		expected error
	}{
		{
			name:     "registered client on its app",
			config:   testOAuthServerConfig,
			clientID: testPartnerClientID,
			resource: testAPIResource,
		},
		{
			name:     "registered client on another app",
			config:   testOAuthServerConfig,
			clientID: testPartnerClientID,
			resource: testMCPResource,
			expected: handlers.ErrOAuthClientNotAllowed,
		},
		{
			name:     "unregistered client allowed by default",
			config:   testOAuthServerConfig,
			clientID: testUnregisteredClientID,
			resource: testMCPResource,
		},
		{
			name:     "unregistered client rejected when registered only",
			config:   registeredOnly,
			clientID: testUnregisteredClientID,
			resource: testAPIResource,
			expected: handlers.ErrOAuthClientNotRegistered,
		},
		{
			name:     "registered client allowed when registered only",
			config:   registeredOnly,
			clientID: testPartnerClientID,
			resource: testAPIResource,
		},
		{
			name:     "visitor app rejects users and organizations",
			config:   withVisitorApp,
			clientID: testUnregisteredClientID,
			resource: "https://trust.example.com/mcp",
			expected: handlers.ErrOAuthVisitorApp,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			h := &handlers.Handler{OAuthServerConfig: tc.config}

			err := h.CheckOAuthAccess(context.Background(), ulids.New().String(), tc.clientID, tc.resource)
			if tc.expected != nil {
				assert.Check(t, is.ErrorIs(err, tc.expected))

				return
			}

			assert.NilError(t, err)
		})
	}
}

func TestOAuthClientsHandler(t *testing.T) {
	suite := suite.setupParallelTest(t)

	withPartnerModule := suite.userBuilder(context.Background())
	suite.enableModules(withPartnerModule.ID, withPartnerModule.OrganizationID, []models.OrgModule{models.CatalogBaseModule, models.CatalogEntityManagementModule})

	withoutPartnerModule := suite.userBuilder(context.Background())
	suite.enableModules(withoutPartnerModule.ID, withoutPartnerModule.OrganizationID, []models.OrgModule{models.CatalogBaseModule, models.CatalogMCPAddon})

	h := &handlers.Handler{DBClient: suite.db, OAuthServerConfig: testOAuthServerConfig}

	grantCtx := ent.NewContext(withPartnerModule.UserCtx, suite.db)
	client := &iamoauth.Client{ID: testPartnerClientID, Name: "Partner"}

	_, err := h.UpsertOAuthGrant(grantCtx, withPartnerModule.OrganizationID, withPartnerModule.ID, client, enums.OAuthGrantKindOrganization, enums.OAuthAccessLevelRead, []string{oauthserver.ScopeRead})
	assert.NilError(t, err)

	t.Cleanup(func() {
		_, err := suite.db.OauthGrant.Delete().Where(oauthgrant.ClientID(client.ID)).Exec(auth.WithInternalOperationContext(grantCtx))
		assert.NilError(t, err)
	})

	testCases := []struct {
		name         string
		userCtx      context.Context
		available    bool
		connected    bool
		mcpAvailable bool
	}{
		{
			name:      "org with the client module and a grant",
			userCtx:   withPartnerModule.UserCtx,
			available: true,
			connected: true,
		},
		{
			name:         "org without the client module",
			userCtx:      withoutPartnerModule.UserCtx,
			mcpAvailable: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/v1/oauth2/clients", nil)
			req = req.WithContext(ent.NewContext(tc.userCtx, suite.db))

			rec := httptest.NewRecorder()
			assert.NilError(t, h.OAuthClientsHandler(echo.New().NewContext(req, rec)))
			assert.Check(t, is.Equal(http.StatusOK, rec.Code))

			var out apimodels.OAuthClientsReply
			assert.NilError(t, json.Unmarshal(rec.Body.Bytes(), &out))
			assert.Assert(t, is.Len(out.Clients, 1))
			assert.Check(t, is.Equal("partner", out.Clients[0].Name))
			assert.Check(t, is.Equal(testPartnerClientID, out.Clients[0].ClientID))
			assert.Check(t, is.Equal(tc.available, out.Clients[0].Available))
			assert.Check(t, is.Equal(tc.connected, out.Clients[0].Connected))
			assert.Assert(t, is.Len(out.Apps, 1))
			assert.Check(t, is.Equal("mcp", out.Apps[0].Name))
			assert.Check(t, is.Equal(testMCPResource, out.Apps[0].Resource))
			assert.Check(t, is.Equal(tc.mcpAvailable, out.Apps[0].Available))
		})
	}
}

func TestOAuthTokenExchange(t *testing.T) {
	suite := suite.setupParallelTest(t)

	user := suite.userBuilder(context.Background())
	suite.enableModules(user.ID, user.OrganizationID, []models.OrgModule{models.CatalogBaseModule, models.CatalogMCPAddon})

	h := &handlers.Handler{DBClient: suite.db, OAuthTokens: newTestOAuthTokenIssuer(t), OAuthServerConfig: testOAuthServerConfig}

	ctx := ent.NewContext(user.UserCtx, suite.db)
	client := &iamoauth.Client{ID: "https://" + ulids.New().String() + ".example.com/client.json", Name: "test app"}

	grant, err := h.UpsertOAuthGrant(ctx, user.OrganizationID, user.ID, client, enums.OAuthGrantKindOrganization, enums.OAuthAccessLevelRead, []string{oauthserver.ScopeRead})
	assert.NilError(t, err)

	t.Cleanup(func() {
		_, err := suite.db.OauthGrant.Delete().Where(oauthgrant.ClientID(client.ID)).Exec(auth.WithInternalOperationContext(ctx))
		assert.NilError(t, err)
	})

	mcpTokens, err := h.IssueOAuthTokens(auth.WithInternalOperationContext(ctx), grant, testMCPResource)
	assert.NilError(t, err)

	apiTokens, err := h.IssueOAuthTokens(auth.WithInternalOperationContext(ctx), grant, testAPIResource)
	assert.NilError(t, err)

	mcpAuth := "Bearer " + testMCPIntrospectionSecret

	code, body := exchangeOAuthToken(t, h, mcpAuth, url.Values{
		handlers.ParamSubjectToken:     {mcpTokens.AccessToken},
		handlers.ParamSubjectTokenType: {handlers.TokenTypeAccessToken},
	})
	assert.Check(t, is.Equal(http.StatusOK, code), string(body))

	var exchanged handlers.OAuthExchangeResponse
	assert.NilError(t, json.Unmarshal(body, &exchanged))
	assert.Check(t, strings.HasPrefix(exchanged.AccessToken, "tolo_"))
	assert.Check(t, is.Equal(handlers.TokenTypeAccessToken, exchanged.IssuedTokenType))
	assert.Check(t, is.Equal(iamoauth.TokenTypeBearer, exchanged.TokenType))
	assert.Check(t, exchanged.ExpiresIn > 0 && exchanged.ExpiresIn <= int64(iamoauth.AccessTokenTTL.Seconds()))

	introspectCode, introspected := introspectOAuthToken(t, h, testMCPIntrospectionSecret, exchanged.AccessToken)
	assert.Check(t, is.Equal(http.StatusOK, introspectCode))
	assert.Check(t, !introspected.Active)

	testCases := []struct {
		name          string
		authorization string
		form          url.Values
		expectedCode  int
		expectedError string
	}{
		{
			name:          "no resource server secret",
			authorization: "",
			form:          url.Values{handlers.ParamSubjectToken: {mcpTokens.AccessToken}, handlers.ParamSubjectTokenType: {handlers.TokenTypeAccessToken}},
			expectedCode:  http.StatusUnauthorized,
			expectedError: iamoauth.ErrCodeInvalidClient,
		},
		{
			name:          "wrong resource server secret",
			authorization: "Bearer nope",
			form:          url.Values{handlers.ParamSubjectToken: {mcpTokens.AccessToken}, handlers.ParamSubjectTokenType: {handlers.TokenTypeAccessToken}},
			expectedCode:  http.StatusUnauthorized,
			expectedError: iamoauth.ErrCodeInvalidClient,
		},
		{
			name:          "unsupported subject token type",
			authorization: mcpAuth,
			form:          url.Values{handlers.ParamSubjectToken: {mcpTokens.AccessToken}, handlers.ParamSubjectTokenType: {"urn:ietf:params:oauth:token-type:jwt"}},
			expectedCode:  http.StatusBadRequest,
			expectedError: iamoauth.ErrCodeInvalidRequest,
		},
		{
			name:          "target app not in exchangeto",
			authorization: mcpAuth,
			form:          url.Values{handlers.ParamSubjectToken: {mcpTokens.AccessToken}, handlers.ParamSubjectTokenType: {handlers.TokenTypeAccessToken}, iamoauth.ParamResource: {testMCPResource}},
			expectedCode:  http.StatusBadRequest,
			expectedError: iamoauth.ErrCodeInvalidTarget,
		},
		{
			name:          "subject token for another app",
			authorization: mcpAuth,
			form:          url.Values{handlers.ParamSubjectToken: {apiTokens.AccessToken}, handlers.ParamSubjectTokenType: {handlers.TokenTypeAccessToken}},
			expectedCode:  http.StatusBadRequest,
			expectedError: iamoauth.ErrCodeInvalidGrant,
		},
		{
			name:          "exchanged token can't be exchanged again",
			authorization: mcpAuth,
			form:          url.Values{handlers.ParamSubjectToken: {exchanged.AccessToken}, handlers.ParamSubjectTokenType: {handlers.TokenTypeAccessToken}},
			expectedCode:  http.StatusBadRequest,
			expectedError: iamoauth.ErrCodeInvalidGrant,
		},
		{
			name:          "refresh token as subject",
			authorization: mcpAuth,
			form:          url.Values{handlers.ParamSubjectToken: {mcpTokens.RefreshToken}, handlers.ParamSubjectTokenType: {handlers.TokenTypeAccessToken}},
			expectedCode:  http.StatusBadRequest,
			expectedError: iamoauth.ErrCodeInvalidGrant,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := exchangeOAuthToken(t, h, tc.authorization, tc.form)
			assert.Check(t, is.Equal(tc.expectedCode, code), string(body))

			var oerr iamoauth.OAuthError
			assert.NilError(t, json.Unmarshal(body, &oerr))
			assert.Check(t, is.Equal(tc.expectedError, oerr.Code))
		})
	}
}

func TestOAuthRevokeExchangedToken(t *testing.T) {
	suite := suite.setupParallelTest(t)

	user := suite.userBuilder(context.Background())
	suite.enableModules(user.ID, user.OrganizationID, []models.OrgModule{models.CatalogBaseModule, models.CatalogMCPAddon})

	issuer := newTestOAuthTokenIssuer(t)
	h := &handlers.Handler{DBClient: suite.db, OAuthTokens: issuer, OAuthServerConfig: testOAuthServerConfig}

	ctx := ent.NewContext(user.UserCtx, suite.db)
	client := &iamoauth.Client{ID: "https://" + ulids.New().String() + ".example.com/client.json", Name: "test app"}

	grant, err := h.UpsertOAuthGrant(ctx, user.OrganizationID, user.ID, client, enums.OAuthGrantKindOrganization, enums.OAuthAccessLevelRead, []string{oauthserver.ScopeRead})
	assert.NilError(t, err)

	t.Cleanup(func() {
		_, err := suite.db.OauthGrant.Delete().Where(oauthgrant.ClientID(client.ID)).Exec(auth.WithInternalOperationContext(ctx))
		assert.NilError(t, err)
	})

	mcpTokens, err := h.IssueOAuthTokens(auth.WithInternalOperationContext(ctx), grant, testMCPResource)
	assert.NilError(t, err)

	code, body := exchangeOAuthToken(t, h, "Bearer "+testMCPIntrospectionSecret, url.Values{
		handlers.ParamSubjectToken:     {mcpTokens.AccessToken},
		handlers.ParamSubjectTokenType: {handlers.TokenTypeAccessToken},
	})
	assert.Assert(t, is.Equal(http.StatusOK, code), string(body))

	var exchanged handlers.OAuthExchangeResponse
	assert.NilError(t, json.Unmarshal(body, &exchanged))

	readCtx := auth.WithInternalReadCrossOrgContext(context.Background())

	_, err = store.Redeem(readCtx, suite.db, issuer, exchanged.AccessToken, iamoauth.KindAccess)
	assert.NilError(t, err)

	revokeOAuthToken(t, h, client.ID, mcpTokens.AccessToken)

	_, err = store.Redeem(readCtx, suite.db, issuer, mcpTokens.AccessToken, iamoauth.KindAccess)
	assert.Check(t, is.ErrorIs(err, store.ErrTokenConsumed))

	_, err = store.Redeem(readCtx, suite.db, issuer, exchanged.AccessToken, iamoauth.KindAccess)
	assert.Check(t, is.ErrorIs(err, store.ErrTokenConsumed))
}
