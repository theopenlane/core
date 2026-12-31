package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
)

// ssoEnforcedOrganization creates an organization that enforces login through the mocked identity provider
func (suite *HandlerTestSuite) ssoEnforcedOrganization(t *testing.T, oidc *mockOIDCServer) *ent.Organization {
	t.Helper()

	setupCtx := ent.NewContext(auth.WithInternalOperationContext(suite.testUser1.UserCtx), suite.db)

	discovery := oidc.server.URL + "/.well-known/openid-configuration"
	setting := suite.db.OrganizationSetting.Create().SetInput(ent.CreateOrganizationSettingInput{
		IdentityProviderLoginEnforced: new(true),
		IdentityProvider:              new(enums.SSOProviderOkta),
		OidcDiscoveryEndpoint:         &discovery,
		IdentityProviderClientID:      new("client"),
		IdentityProviderClientSecret:  new("secret"),
	}).SaveX(setupCtx)

	org := suite.db.Organization.Create().SetInput(ent.CreateOrganizationInput{
		Name:      ulids.New().String(),
		SettingID: &setting.ID,
	}).SaveX(setupCtx)

	suite.db.OrganizationSetting.UpdateOneID(setting.ID).SetIdentityProviderAuthTested(true).ExecX(setupCtx)
	suite.db.OrganizationSetting.UpdateOneID(setting.ID).SetIdentityProviderLoginEnforced(true).ExecX(setupCtx)

	return org
}

// addOrganizationMember adds the user to the organization as a member
func (suite *HandlerTestSuite) addOrganizationMember(orgID, userID string) {
	memberCtx := ent.NewContext(auth.WithInternalOperationContext(auth.NewTestContextWithOrgID(userID, orgID)), suite.db)

	suite.db.OrgMembership.Create().SetInput(ent.CreateOrgMembershipInput{
		OrganizationID: orgID,
		UserID:         userID,
		Role:           &enums.RoleMember,
	}).ExecX(memberCtx)
}

// switchThroughSSO switches the session into the organization and completes the identity provider callback
func (suite *HandlerTestSuite) switchThroughSSO(t *testing.T, sessionCtx context.Context, orgID string, oidc *mockOIDCServer) *httptest.ResponseRecorder {
	t.Helper()

	return suite.ssoSwitchCallback(t, sessionCtx, orgID, oidc, true)
}

// ssoSwitchCallback switches into the organization and completes the callback, from the same browser or from a client that only knows what the identity provider was sent
func (suite *HandlerTestSuite) ssoSwitchCallback(t *testing.T, sessionCtx context.Context, orgID string, oidc *mockOIDCServer, sameBrowser bool) *httptest.ResponseRecorder {
	t.Helper()

	body, err := json.Marshal(models.SwitchOrganizationRequest{TargetOrganizationID: orgID})
	assert.NilError(t, err)

	req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(string(body)))
	req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

	rec := httptest.NewRecorder()
	suite.e.ServeHTTP(rec, req.WithContext(sessionCtx))

	assert.Assert(t, is.Equal(http.StatusOK, rec.Code))

	var switched models.SwitchOrganizationResponse
	assert.NilError(t, json.NewDecoder(rec.Body).Decode(&switched))
	assert.Assert(t, switched.NeedsSSO)

	return suite.completeSSOCallback(t, rec, orgID, oidc, sameBrowser)
}

func (suite *HandlerTestSuite) completeSSOCallback(t *testing.T, rec *httptest.ResponseRecorder, orgID string, oidc *mockOIDCServer, sameBrowser bool) *httptest.ResponseRecorder {
	t.Helper()

	var state, nonce *http.Cookie

	cookieHeader := "organization_id=" + orgID

	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case "state":
			state = c
		case "nonce":
			nonce = c
		case "sso_confirmed":
			if !sameBrowser {
				continue
			}
		default:
			continue
		}

		cookieHeader += "; " + c.Name + "=" + c.Value
	}

	assert.Assert(t, state != nil)
	assert.Assert(t, nonce != nil)

	oidc.nonce = nonce.Value

	cbReq := httptest.NewRequest(http.MethodGet, "/v1/sso/callback?code=code123&state="+url.QueryEscape(state.Value)+"&organization_id="+orgID, nil)
	cbReq.Header.Set("Cookie", cookieHeader)

	cbRec := httptest.NewRecorder()
	suite.e.ServeHTTP(cbRec, cbReq)

	return cbRec
}

// TestSSORestrictionSurvivesSecondFactor verifies a session issued by an identity provider is still restricted after the second factor
func TestSSORestrictionSurvivesSecondFactor(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "switch", suite.h.SwitchHandler)
	suite.registerTestHandler("GET", "v1/sso/callback", suite.h.SSOCallbackHandler)
	suite.registerTestHandler(http.MethodPost, tfaLoginValidatePath, suite.h.ValidateLoginTOTP)

	ctx := auth.WithInternalOperationContext(context.Background())

	member := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true, tfaEnabled: true})
	tfaSetting := suite.verifiedTFASetting(t, member)
	assert.Assert(t, tfaSetting.TfaSecret != nil)

	oidc := newMockOIDCServer(t,
		withExpectedCode("code123"),
		withClientSecret("secret"),
		withUserInfo(member.UserInfo.Email, "SSO User", "https://example.com/avatar.png"),
	)
	defer oidc.Close()

	org := suite.ssoEnforcedOrganization(t, oidc)
	suite.addOrganizationMember(org.ID, member.ID)

	cbRec := suite.switchThroughSSO(t, auth.WithCallerSSOOrganization(member.UserCtx, member.OrganizationID), org.ID, oidc)
	assert.Assert(t, is.Equal(http.StatusOK, cbRec.Code), cbRec.Body.String())

	var pending models.LoginResponse
	assert.NilError(t, json.NewDecoder(cbRec.Body).Decode(&pending))
	assert.Assert(t, pending.TFAEnabled)
	assert.Assert(t, is.Equal("", pending.AccessToken))

	code, err := totpGenerator(*tfaSetting.TfaSecret)
	assert.NilError(t, err)

	res, out := suite.postTFAValidate(t, tfaLoginValidatePath, models.TFARequest{TOTPCode: code}, cbRec.Result().Cookies(), "")
	assert.Assert(t, is.Equal(http.StatusOK, res.StatusCode))
	assert.Assert(t, out.AccessToken != "")

	claims := accessTokenClaims(t, out.AccessToken)
	assert.Check(t, is.Equal(org.ID, claims["org"]))
	assert.Check(t, is.Equal(org.ID, claims["sso_org"]))
}

// TestSSOAttackerProviderCannotTakeOverUser verifies an identity provider asserting another user's email never yields an unrestricted session for them
func TestSSOAttackerProviderCannotTakeOverUser(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "switch", suite.h.SwitchHandler)
	suite.registerTestHandler("GET", "v1/sso/callback", suite.h.SSOCallbackHandler)

	ctx := auth.WithInternalOperationContext(context.Background())

	attacker := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	victim := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})

	// the attacker controls the identity provider, so it asserts the victim's email
	oidc := newMockOIDCServer(t,
		withExpectedCode("code123"),
		withClientSecret("secret"),
		withUserInfo(victim.UserInfo.Email, "Victim", "https://example.com/avatar.png"),
	)
	defer oidc.Close()

	org := suite.ssoEnforcedOrganization(t, oidc)
	suite.addOrganizationMember(org.ID, attacker.ID)

	t.Run("victim outside the organization gets no session", func(t *testing.T) {
		cbRec := suite.switchThroughSSO(t, attacker.UserCtx, org.ID, oidc)
		assert.Check(t, cbRec.Code != http.StatusOK)

		var out models.LoginResponse
		_ = json.NewDecoder(cbRec.Body).Decode(&out)
		assert.Check(t, is.Equal("", out.AccessToken))
	})

	t.Run("victim inside the organization only gets a session restricted to it", func(t *testing.T) {
		suite.addOrganizationMember(org.ID, victim.ID)

		// the flow starts from the attacker's own unrestricted session, which must not lift the restriction for the victim
		cbRec := suite.switchThroughSSO(t, attacker.UserCtx, org.ID, oidc)
		assert.Assert(t, is.Equal(http.StatusOK, cbRec.Code), cbRec.Body.String())

		var out models.LoginResponse
		assert.NilError(t, json.NewDecoder(cbRec.Body).Decode(&out))

		claims := accessTokenClaims(t, out.AccessToken)
		assert.Check(t, is.Equal(victim.ID, claims["user_id"]))
		assert.Check(t, is.Equal(org.ID, claims["org"]))
		assert.Check(t, is.Equal(org.ID, claims["sso_org"]))

		// the restricted session cannot reach the victim's own organization
		victimCtx := auth.WithCallerSSOOrganization(auth.NewTestContextWithOrgID(victim.ID, org.ID), org.ID)

		body, err := json.Marshal(models.SwitchOrganizationRequest{TargetOrganizationID: victim.OrganizationID})
		assert.NilError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(string(body)))
		req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

		rec := httptest.NewRecorder()
		suite.e.ServeHTTP(rec, req.WithContext(victimCtx))

		var switched models.SwitchOrganizationResponse
		assert.NilError(t, json.NewDecoder(rec.Body).Decode(&switched))
		assert.Check(t, switched.NeedsLogin)
		assert.Check(t, is.Equal("", switched.AccessToken))
	})

	t.Run("provider completing the victim's own switch from another client only gets a restricted session", func(t *testing.T) {
		cbRec := suite.ssoSwitchCallback(t, victim.UserCtx, org.ID, oidc, false)
		assert.Assert(t, is.Equal(http.StatusOK, cbRec.Code), cbRec.Body.String())

		var out models.LoginResponse
		assert.NilError(t, json.NewDecoder(cbRec.Body).Decode(&out))

		claims := accessTokenClaims(t, out.AccessToken)
		assert.Check(t, is.Equal(victim.ID, claims["user_id"]))
		assert.Check(t, is.Equal(org.ID, claims["sso_org"]))
	})

	t.Run("victim completing their own switch in the same browser stays unrestricted", func(t *testing.T) {
		cbRec := suite.switchThroughSSO(t, victim.UserCtx, org.ID, oidc)
		assert.Assert(t, is.Equal(http.StatusOK, cbRec.Code), cbRec.Body.String())

		var out models.LoginResponse
		assert.NilError(t, json.NewDecoder(cbRec.Body).Decode(&out))

		_, restricted := accessTokenClaims(t, out.AccessToken)["sso_org"]
		assert.Check(t, !restricted)
	})
}
