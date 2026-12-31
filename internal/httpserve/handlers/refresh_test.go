package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/theopenlane/echox/middleware/echocontext"
	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/tokens"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	apimodels "github.com/theopenlane/core/common/openapi"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/ent/generated/organizationsetting"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/testutils"
	authmw "github.com/theopenlane/core/v2/pkg/middleware/auth"
)

func TestRefreshHandler(t *testing.T) {
	suite := suite.setupParallelTest(t).withTestUsers()

	// add modules for the user
	modulesEnabled := []models.OrgModule{models.CatalogBaseModule, models.CatalogComplianceModule, models.CatalogEntityManagementModule}

	suite.enableModules(suite.testUser1.ID, suite.testUser1.OrganizationID, modulesEnabled)

	// add handler
	suite.registerTestHandler("POST", "refresh", suite.h.RefreshHandler)

	// Set full overlap of the refresh and access token so the refresh token is immediately valid
	tm, err := testutils.CreateTokenManager(-60 * time.Minute) //nolint:mnd
	assert.NilError(t, err)

	suite.h.TokenManager = tm

	owner := suite.testUser1
	user := suite.orgMemberBuilder(t, owner.UserCtx, owner, enums.RoleMember)

	claims := &tokens.Claims{
		Subject: user.ID,
		UserID:  user.ID,
		OrgID:   suite.testUser1.OrganizationID,
	}

	access, refresh, err := tm.CreateTokenPair(claims)
	assert.NilError(t, err)

	_, restrictedRefresh, err := tm.CreateTokenPair(&tokens.Claims{
		Subject:  user.ID,
		UserID:   user.ID,
		OrgID:    suite.testUser1.OrganizationID,
		SSOOrgID: suite.testUser1.OrganizationID,
	})
	assert.NilError(t, err)

	_, mismatchedSSORefreshToken, err := tm.CreateTokenPair(&tokens.Claims{
		Subject:  user.ID,
		UserID:   user.ID,
		OrgID:    owner.OrganizationID,
		SSOOrgID: user.PersonalOrgID,
	})
	assert.NilError(t, err)

	// Ensure refresh token is valid by waiting until its NotBefore time instead of a fixed sleep.
	nbf, err := tokens.NotBefore(mismatchedSSORefreshToken)
	assert.NilError(t, err)
	if !nbf.IsZero() {
		if wait := time.Until(nbf); wait > 0 {
			time.Sleep(wait + 10*time.Millisecond)
		}
	}

	testCases := []struct {
		name               string
		refresh            string
		expectedSSOOrgID   string
		expectedErrMessage string
		expectedStatus     int
	}{
		{
			name:           "happy path, valid credentials",
			refresh:        refresh,
			expectedStatus: http.StatusOK,
		},
		{
			name:             "sso session stays restricted to its organization",
			refresh:          restrictedRefresh,
			expectedSSOOrgID: suite.testUser1.OrganizationID,
			expectedStatus:   http.StatusOK,
		},
		{
			name:           "SSO restriction belongs to another organization",
			refresh:        mismatchedSSORefreshToken,
			expectedStatus: http.StatusUnauthorized,
		},
		{
			name:               "empty refresh",
			refresh:            "",
			expectedStatus:     http.StatusBadRequest,
			expectedErrMessage: "refresh_token is required",
		},
		{
			name:           "access token cannot be used as a refresh token",
			refresh:        access,
			expectedStatus: http.StatusBadRequest,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			refreshJSON := apimodels.RefreshRequest{
				RefreshToken: tc.refresh,
			}

			body, err := json.Marshal(refreshJSON)
			assert.NilError(t, err)

			req := httptest.NewRequest(http.MethodPost, "/refresh", strings.NewReader(string(body)))
			req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

			// Set writer for tests that write on the response
			recorder := httptest.NewRecorder()

			// Using the ServerHTTP on echo will trigger the router and middleware
			suite.e.ServeHTTP(recorder, req)

			res := recorder.Result()
			defer res.Body.Close()

			var out *apimodels.RefreshResponse

			// parse request body
			err = json.NewDecoder(res.Body).Decode(&out)
			assert.NilError(t, err)

			assert.Check(t, is.Equal(tc.expectedStatus, recorder.Code))

			if tc.expectedStatus == http.StatusOK {
				assert.Check(t, out.Success)

				jwt, err := tokens.ParseUnverifiedTokenClaims(out.AccessToken)
				assert.NilError(t, err)

				// ensure the claims contain the modules
				assert.Check(t, len(jwt.Modules) > 0)
				assert.Check(t, is.Equal(tc.expectedSSOOrgID, jwt.SSOOrgID))
			} else {
				assert.Check(t, is.Contains(out.Error, tc.expectedErrMessage))
			}
		})
	}

	ctx := owner.UserCtx

	setting := suite.db.OrganizationSetting.Query().
		Where(organizationsetting.OrganizationID(owner.OrganizationID)).
		OnlyX(ctx)

	checkRefresh := func(t *testing.T, token string, status int) (apimodels.RefreshResponse, *httptest.ResponseRecorder) {
		t.Helper()

		body, err := json.Marshal(apimodels.RefreshRequest{RefreshToken: token})
		assert.NilError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/refresh", strings.NewReader(string(body)))
		req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

		rec := httptest.NewRecorder()
		suite.e.ServeHTTP(rec, req)

		assert.Assert(t, is.Equal(status, rec.Code))

		var out apimodels.RefreshResponse
		assert.NilError(t, json.NewDecoder(rec.Body).Decode(&out))
		assert.Check(t, is.Equal(status == http.StatusOK, out.Success))

		if status != http.StatusOK || out.NeedsSSO {
			assert.Check(t, is.Equal("", out.AccessToken))
			assert.Check(t, is.Equal("", out.RefreshToken))
			assert.Check(t, is.Equal("", out.Session))
		}

		return out, rec
	}

	t.Run("new two-factor requirement", func(t *testing.T) {
		suite.db.OrganizationSetting.UpdateOne(setting).SetMultifactorAuthEnforced(true).ExecX(ctx)
		defer suite.db.OrganizationSetting.UpdateOne(setting).SetMultifactorAuthEnforced(false).ExecX(ctx)

		testCases := []struct {
			token    string
			ssoOrgID string
		}{
			{
				token:    refresh,
				ssoOrgID: "",
			},
			{
				token:    restrictedRefresh,
				ssoOrgID: owner.OrganizationID,
			},
		}

		for _, tc := range testCases {
			out, _ := checkRefresh(t, tc.token, http.StatusOK)
			assert.Check(t, out.TFASetupRequired)
			assert.Check(t, !out.NeedsSSO)
			assert.Check(t, out.Session != "")

			for _, token := range []string{out.AccessToken, out.RefreshToken} {
				claims, err := tokens.ParseUnverifiedTokenClaims(token)
				assert.NilError(t, err)
				assert.Check(t, claims.TFAEnrollmentRequired)
				assert.Check(t, is.Equal(owner.OrganizationID, claims.OrgID))
				assert.Check(t, is.Equal(tc.ssoOrgID, claims.SSOOrgID))
			}
		}
	})

	t.Run("new SSO requirement", func(t *testing.T) {
		suite.registerTestHandler(http.MethodGet, "v1/sso/callback", suite.h.SSOCallbackHandler)

		oidc := newMockOIDCServer(t,
			withExpectedCode("code123"),
			withClientSecret("secret"),
			withUserInfo(user.UserInfo.Email, "SSO User", "https://example.com/avatar.png"),
		)
		defer oidc.Close()

		suite.db.OrganizationSetting.UpdateOneID(setting.ID).
			SetIdentityProvider(enums.SSOProviderOkta).
			SetIdentityProviderClientID("client").
			SetIdentityProviderClientSecret("secret").
			SetOidcDiscoveryEndpoint(oidc.server.URL + "/.well-known/openid-configuration").
			ExecX(ctx)

		suite.db.OrganizationSetting.UpdateOneID(setting.ID).SetIdentityProviderAuthTested(true).ExecX(ctx)
		suite.db.OrganizationSetting.UpdateOneID(setting.ID).SetIdentityProviderLoginEnforced(true).ExecX(ctx)
		defer suite.db.OrganizationSetting.UpdateOneID(setting.ID).SetIdentityProviderLoginEnforced(false).ExecX(ctx)

		restricted, _ := checkRefresh(t, restrictedRefresh, http.StatusOK)
		assert.Check(t, !restricted.NeedsSSO)

		for _, token := range []string{restricted.AccessToken, restricted.RefreshToken} {
			claims, err := tokens.ParseUnverifiedTokenClaims(token)
			assert.NilError(t, err)
			assert.Check(t, is.Equal(owner.OrganizationID, claims.SSOOrgID))
		}

		out, rec := checkRefresh(t, refresh, http.StatusOK)
		assert.Check(t, out.NeedsSSO)
		assert.Check(t, !out.TFASetupRequired)
		assert.Check(t, is.Contains(out.RedirectURI, oidc.server.URL+"/auth"))

		callback := suite.completeSSOCallback(t, rec, owner.OrganizationID, oidc, true)
		assert.Assert(t, is.Equal(http.StatusOK, callback.Code), callback.Body.String())

		var login apimodels.LoginResponse
		assert.NilError(t, json.NewDecoder(callback.Body).Decode(&login))

		claims, err := tokens.ParseUnverifiedTokenClaims(login.AccessToken)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(user.ID, claims.UserID))
		assert.Check(t, is.Equal(owner.OrganizationID, claims.OrgID))
		assert.Check(t, is.Equal("", claims.SSOOrgID))
	})

	t.Run("removed member", func(t *testing.T) {
		membership := suite.db.OrgMembership.Query().
			Where(
				orgmembership.UserID(user.ID),
				orgmembership.OrganizationID(owner.OrganizationID),
			).
			OnlyX(ctx)

		opts := authmw.NewAuthOptions(authmw.WithDBClient(suite.db), authmw.WithValidator(tm))

		authenticate := func(token string) error {
			c := echocontext.NewTestEchoContext()
			c.Request().Header.Set("Authorization", "Bearer "+token)

			return authmw.AuthenticateRequest(c, &opts, tm)
		}

		personalAccess, _, err := tm.CreateTokenPair(&tokens.Claims{
			Subject: user.ID,
			UserID:  user.ID,
			OrgID:   user.PersonalOrgID,
		})
		assert.NilError(t, err)

		assert.NilError(t, authenticate(access))

		payload := transport.InitPayload{"Authorization": "Bearer " + access}
		socket, err := authmw.AuthenticateTransport(t.Context(), payload, &opts)
		assert.NilError(t, err)

		suite.db.OrgMembership.DeleteOne(membership).ExecX(ctx)

		checkRefresh(t, refresh, http.StatusUnauthorized)
		checkRefresh(t, restrictedRefresh, http.StatusUnauthorized)

		assert.Check(t, authenticate(access) != nil)

		authmw.CheckUserAccess(socket, func(context.Context) graphql.ResponseHandler {
			t.Fatal("removed member reached a resolver")
			return nil
		})
		assert.ErrorIs(t, socket.Err(), context.Canceled)

		_, err = authmw.AuthenticateTransport(t.Context(), payload, &opts)
		assert.ErrorIs(t, err, authmw.ErrUnableToAuthenticateTransport)

		assert.NilError(t, authenticate(personalAccess))
	})
}
