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
	"github.com/theopenlane/iam/providers/github"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
)

// TestConfirmLoginHandler verifies a signed in user who proves their password is reissued a session without the sso restriction
func TestConfirmLoginHandler(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "login/confirm", suite.h.ConfirmLoginHandler)

	ctx := auth.WithInternalOperationContext(context.Background())

	withPassword := suite.userBuilderWithInput(ctx, &userInput{password: validPassword, confirmedUser: true})
	withoutPassword := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	withTFA := suite.userBuilderWithInput(ctx, &userInput{password: validPassword, confirmedUser: true, tfaEnabled: true})

	suite.db.User.UpdateOneID(withoutPassword.ID).ClearPassword().ExecX(ent.NewContext(ctx, suite.db))

	testCases := []struct {
		name         string
		user         testUserDetails
		password     string
		expectedCode int
		tfaRequired  bool
	}{
		{
			name:         "correct password lifts the restriction",
			user:         withPassword,
			password:     validPassword,
			expectedCode: http.StatusOK,
		},
		{
			name:         "wrong password is rejected",
			user:         withPassword,
			password:     validPassword + "-wrong",
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "user without a password is rejected",
			user:         withoutPassword,
			password:     validPassword,
			expectedCode: http.StatusBadRequest,
		},
		{
			name:         "user with two factor enabled must complete it",
			user:         withTFA,
			password:     validPassword,
			expectedCode: http.StatusOK,
			tfaRequired:  true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(models.ConfirmLoginRequest{Password: tc.password})
			assert.NilError(t, err)

			req := httptest.NewRequest(http.MethodPost, "/login/confirm", strings.NewReader(string(body)))
			req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

			rec := httptest.NewRecorder()
			suite.e.ServeHTTP(rec, req.WithContext(auth.WithCallerSSOOrganization(tc.user.UserCtx, tc.user.OrganizationID)))

			assert.Assert(t, is.Equal(tc.expectedCode, rec.Code))

			if tc.expectedCode != http.StatusOK {
				return
			}

			var out models.LoginResponse
			assert.NilError(t, json.NewDecoder(rec.Body).Decode(&out))
			assert.Check(t, is.Equal(tc.tfaRequired, out.TFAEnabled))
			assert.Check(t, is.Equal(tc.tfaRequired, out.AccessToken == ""))

			if tc.tfaRequired {
				return
			}

			claims := accessTokenClaims(t, out.AccessToken)
			assert.Check(t, is.Equal(tc.user.OrganizationID, claims["org"]))

			_, restricted := claims["sso_org"]
			assert.Check(t, !restricted)
		})
	}
}

// TestConfirmLoginHandlerSocial verifies a provider token only confirms the user whose verified email and linked account it belongs to
func TestConfirmLoginHandlerSocial(t *testing.T) {
	suite := suite.setupTest(t)

	suite.registerTestHandler("POST", "login/confirm", suite.h.ConfirmLoginHandler)

	// the mocked github account owns this address and this account id
	email := "antman@theopenlane.io"
	mockedGithubID := "1"

	ctx := ent.NewContext(auth.WithInternalOperationContext(context.Background()), suite.db)

	// the mocked github account is shared with other tests, so its holder is renamed and unlinked before and after
	releaseEmail := func() {
		holders, err := suite.db.User.Query().Where(user.Or(user.Email(email), user.GithubUserID(mockedGithubID))).All(auth.WithInternalReadContext(ctx))
		assert.NilError(t, err)

		for _, holder := range holders {
			assert.NilError(t, suite.db.User.UpdateOneID(holder.ID).SetEmail(strings.ToLower(ulids.New().String())+"@theopenlane.io").ClearGithubUserID().Exec(ctx))
		}
	}

	releaseEmail()
	t.Cleanup(releaseEmail)

	owner := suite.userBuilderWithInput(ctx, &userInput{email: email, confirmedUser: true})
	other := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	linkedElsewhere := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})

	confirmWithToken := func(t *testing.T, testUser testUserDetails, clientToken string) *httptest.ResponseRecorder {
		t.Helper()

		body, err := json.Marshal(models.ConfirmLoginRequest{AuthProvider: "github", ClientToken: clientToken})
		assert.NilError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/login/confirm", strings.NewReader(string(body)))
		req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

		rec := httptest.NewRecorder()
		suite.e.ServeHTTP(rec, req.WithContext(auth.WithCallerSSOOrganization(testUser.UserCtx, testUser.OrganizationID)))

		return rec
	}

	confirm := func(t *testing.T, testUser testUserDetails) *httptest.ResponseRecorder {
		t.Helper()

		return confirmWithToken(t, testUser, "token")
	}

	t.Run("token issued to another application is rejected", func(t *testing.T) {
		rec := confirmWithToken(t, owner, github.MockForeignClientToken)
		assert.Check(t, is.Equal(http.StatusBadRequest, rec.Code))

		unlinked := suite.db.User.GetX(ctx, owner.ID)
		assert.Check(t, unlinked.GithubUserID == nil)
	})

	t.Run("token for another email is rejected", func(t *testing.T) {
		rec := confirm(t, other)
		assert.Check(t, is.Equal(http.StatusBadRequest, rec.Code))

		unlinked := suite.db.User.GetX(ctx, other.ID)
		assert.Check(t, unlinked.GithubUserID == nil)
	})

	t.Run("token for the user's email links the account and lifts the restriction", func(t *testing.T) {
		rec := confirm(t, owner)
		assert.Assert(t, is.Equal(http.StatusOK, rec.Code))

		var out models.LoginResponse
		assert.NilError(t, json.NewDecoder(rec.Body).Decode(&out))

		_, restricted := accessTokenClaims(t, out.AccessToken)["sso_org"]
		assert.Check(t, !restricted)

		linked := suite.db.User.GetX(ctx, owner.ID)
		assert.Assert(t, linked.GithubUserID != nil)
		assert.Check(t, is.Equal(mockedGithubID, *linked.GithubUserID))
	})

	t.Run("already linked account confirms again", func(t *testing.T) {
		rec := confirm(t, owner)
		assert.Check(t, is.Equal(http.StatusOK, rec.Code))
	})

	t.Run("account linked to another user is rejected", func(t *testing.T) {
		suite.db.User.UpdateOneID(owner.ID).SetEmail(strings.ToLower(ulids.New().String()) + "@theopenlane.io").ExecX(ctx)
		suite.db.User.UpdateOneID(linkedElsewhere.ID).SetEmail(email).ExecX(ctx)

		rec := confirm(t, linkedElsewhere)
		assert.Check(t, is.Equal(http.StatusBadRequest, rec.Code))

		unlinked := suite.db.User.GetX(ctx, linkedElsewhere.ID)
		assert.Check(t, unlinked.GithubUserID == nil)
	})
}

// TestSwitchThroughSSOKeepsUnrestrictedSession verifies a user who switches into an sso organization from their own session is not restricted to it
func TestSwitchThroughSSOKeepsUnrestrictedSession(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "switch", suite.h.SwitchHandler)
	suite.registerTestHandler("GET", "v1/sso/callback", suite.h.SSOCallbackHandler)

	ctx := auth.WithInternalOperationContext(context.Background())

	member := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})

	oidc := newMockOIDCServer(t,
		withExpectedCode("code123"),
		withClientSecret("secret"),
		withUserInfo(member.UserInfo.Email, "SSO User", "https://example.com/avatar.png"),
	)
	defer oidc.Close()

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

	memberCtx := ent.NewContext(auth.WithInternalOperationContext(auth.NewTestContextWithOrgID(member.ID, org.ID)), suite.db)

	suite.db.OrgMembership.Create().SetInput(ent.CreateOrgMembershipInput{
		OrganizationID: org.ID,
		UserID:         member.ID,
		Role:           &enums.RoleMember,
	}).ExecX(memberCtx)

	testCases := []struct {
		name       string
		ctx        context.Context
		restricted bool
	}{
		{
			name: "switch from the user's own session stays unrestricted",
			ctx:  member.UserCtx,
		},
		{
			name:       "switch from an sso session is restricted to the new organization",
			ctx:        auth.WithCallerSSOOrganization(member.UserCtx, member.OrganizationID),
			restricted: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(models.SwitchOrganizationRequest{TargetOrganizationID: org.ID})
			assert.NilError(t, err)

			req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(string(body)))
			req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

			rec := httptest.NewRecorder()
			suite.e.ServeHTTP(rec, req.WithContext(tc.ctx))

			assert.Assert(t, is.Equal(http.StatusOK, rec.Code))

			var switched models.SwitchOrganizationResponse
			assert.NilError(t, json.NewDecoder(rec.Body).Decode(&switched))
			assert.Assert(t, switched.NeedsSSO)

			var state, nonce *http.Cookie

			for _, c := range rec.Result().Cookies() {
				switch c.Name {
				case "state":
					state = c
				case "nonce":
					nonce = c
				}
			}

			assert.Assert(t, state != nil)
			assert.Assert(t, nonce != nil)

			oidc.nonce = nonce.Value

			cbReq := httptest.NewRequest(http.MethodGet, "/v1/sso/callback?code=code123&state="+url.QueryEscape(state.Value)+"&organization_id="+org.ID, nil)
			cbReq.Header.Set("Cookie", "state="+state.Value+"; nonce="+nonce.Value+"; organization_id="+org.ID)

			cbRec := httptest.NewRecorder()
			suite.e.ServeHTTP(cbRec, cbReq)

			assert.Assert(t, is.Equal(http.StatusOK, cbRec.Code))

			var out models.LoginResponse
			assert.NilError(t, json.NewDecoder(cbRec.Body).Decode(&out))

			claims := accessTokenClaims(t, out.AccessToken)
			assert.Check(t, is.Equal(org.ID, claims["org"]))

			ssoOrg, restricted := claims["sso_org"]
			assert.Check(t, is.Equal(tc.restricted, restricted))

			if tc.restricted {
				assert.Check(t, is.Equal(org.ID, ssoOrg))
			}
		})
	}
}

// TestSSOCallbackRejectsSupportEmail verifies an identity provider cannot sign in or create a user with the support identity email
func TestSSOCallbackRejectsSupportEmail(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("GET", "v1/sso/login", suite.h.SSOLoginHandler)
	suite.registerTestHandler("GET", "v1/sso/callback", suite.h.SSOCallbackHandler)

	suite.h.SupportAccessConfig.Email = "support@theopenlane.io"

	supportEmail := strings.ToUpper(suite.h.SupportAccessConfig.Email)

	oidc := newMockOIDCServer(t,
		withExpectedCode("code123"),
		withClientSecret("secret"),
		withUserInfo(supportEmail, "Openlane Support", "https://example.com/avatar.png"),
	)
	defer oidc.Close()

	ctx := ent.NewContext(auth.WithInternalOperationContext(suite.testUser1.UserCtx), suite.db)

	discovery := oidc.server.URL + "/.well-known/openid-configuration"
	setting := suite.db.OrganizationSetting.Create().SetInput(ent.CreateOrganizationSettingInput{
		IdentityProviderLoginEnforced: new(true),
		IdentityProvider:              new(enums.SSOProviderOkta),
		OidcDiscoveryEndpoint:         &discovery,
		IdentityProviderClientID:      new("client"),
		IdentityProviderClientSecret:  new("secret"),
	}).SaveX(ctx)

	org := suite.db.Organization.Create().SetInput(ent.CreateOrganizationInput{
		Name:      ulids.New().String(),
		SettingID: &setting.ID,
	}).SaveX(ctx)

	req := httptest.NewRequest(http.MethodGet, "/v1/sso/login?organization_id="+org.ID, nil)
	rec := httptest.NewRecorder()
	suite.e.ServeHTTP(rec, req)

	assert.Assert(t, is.Equal(http.StatusOK, rec.Code))

	var state, nonce *http.Cookie

	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case "state":
			state = c
		case "nonce":
			nonce = c
		}
	}

	assert.Assert(t, state != nil)
	assert.Assert(t, nonce != nil)

	oidc.nonce = nonce.Value

	cbReq := httptest.NewRequest(http.MethodGet, "/v1/sso/callback?code=code123&state="+url.QueryEscape(state.Value)+"&organization_id="+org.ID, nil)
	cbReq.Header.Set("Cookie", "state="+state.Value+"; nonce="+nonce.Value+"; organization_id="+org.ID)

	cbRec := httptest.NewRecorder()
	suite.e.ServeHTTP(cbRec, cbReq)

	assert.Check(t, is.Equal(http.StatusForbidden, cbRec.Code))

	created, err := suite.db.User.Query().Where(user.EmailEqualFold(supportEmail)).Exist(ctx)
	assert.NilError(t, err)
	assert.Check(t, !created)
}
