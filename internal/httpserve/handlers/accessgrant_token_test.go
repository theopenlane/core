package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"
	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/core/v2/internal/ent/generated/oauthtoken"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	authmiddleware "github.com/theopenlane/core/v2/pkg/middleware/auth"
)

// accessGrantTokenPath is the test route of the token handler
const accessGrantTokenPath = "/trustcenter/auth/token"

func TestCreateAccessGrantToken(t *testing.T) {
	suite := suite.setupTest(t)

	suite.e.Add(http.MethodPost, accessGrantTokenPath, suite.h.CreateAccessGrantToken, suite.sharedAuthMiddleware, authmiddleware.BlockAnonymous(auth.CapTrustCenterAnonymous))

	internalCtx := auth.WithInternalOperationContext(suite.testUser1.UserCtx)

	tc, err := suite.db.TrustCenter.Create().
		SetSlug("access-grant-token").
		SetOwnerID(suite.testUser1.OrganizationID).
		Save(suite.testUser1.UserCtx)
	assert.NilError(t, err)
	t.Cleanup(func() { _ = suite.db.TrustCenter.DeleteOneID(tc.ID).Exec(internalCtx) })

	grantEmail := "holder@fedramp.gov"

	grant, err := suite.db.AccessGrant.Create().
		SetOwnerID(tc.OwnerID).
		SetTrustCenterID(tc.ID).
		SetEmail(grantEmail).
		SetScope(enums.AccessGrantScopeSelected).
		SetStatus(enums.AccessGrantStatusActive).
		Save(internalCtx)
	assert.NilError(t, err)

	setAPIAccess := func(t *testing.T, enabled bool) {
		updated, err := suite.db.TrustCenterSetting.Update().
			Where(trustcentersetting.TrustCenterID(tc.ID), trustcentersetting.EnvironmentEQ(enums.TrustCenterEnvironmentLive)).
			SetAPIAccessEnabled(enabled).
			Save(internalCtx)
		assert.NilError(t, err)
		assert.Assert(t, is.Equal(1, updated))
	}

	link := func(t *testing.T, subject, email string) string {
		token, _, err := suite.h.DBClient.TokenManager.CreateTokenPair(&tokens.Claims{
			Subject:       subject,
			UserID:        subject,
			OrgID:         tc.OwnerID,
			Email:         email,
			TrustCenterID: tc.ID,
		})
		assert.NilError(t, err)

		return token
	}

	createToken := func(t *testing.T, bearer string) (int, models.AccessGrantTokenReply) {
		req := httptest.NewRequest(http.MethodPost, accessGrantTokenPath, nil)
		req.Header.Set(httpsling.HeaderAuthorization, "Bearer "+bearer)

		recorder := httptest.NewRecorder()

		suite.e.ServeHTTP(recorder, req)

		var out models.AccessGrantTokenReply

		if recorder.Code == http.StatusCreated {
			assert.NilError(t, json.NewDecoder(recorder.Body).Decode(&out))
		}

		return recorder.Code, out
	}

	grantLink := link(t, authmanager.AnonAccessGrantJWTPrefix+grant.ID, grantEmail)

	t.Run("no token is created without a token issuer", func(t *testing.T) {
		status, reply := createToken(t, grantLink)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal("", reply.AccessToken))
	})

	suite.h.OAuthTokens = newTestOAuthTokenIssuer(t)

	t.Run("a browsing session cannot create a token", func(t *testing.T) {
		status, reply := createToken(t, link(t, authmanager.AnonTrustCenterJWTPrefix+ulids.New().String(), ""))
		assert.Check(t, is.Equal(http.StatusUnauthorized, status))
		assert.Check(t, is.Equal("", reply.AccessToken))
	})

	t.Run("a credential that is not for an access grant cannot create a token", func(t *testing.T) {
		status, reply := createToken(t, link(t, authmanager.AnonAccessRecordJWTPrefix+ulids.New().String(), grantEmail))
		assert.Check(t, is.Equal(http.StatusUnauthorized, status))
		assert.Check(t, is.Equal("", reply.AccessToken))
	})

	t.Run("no token is created while API access is off", func(t *testing.T) {
		status, reply := createToken(t, grantLink)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal("", reply.AccessToken))
	})

	setAPIAccess(t, true)

	t.Run("a grant held by a federal domain outside the access domains cannot create a token", func(t *testing.T) {
		otherEmail := "holder@cisa.gov"

		other, err := suite.db.AccessGrant.Create().
			SetOwnerID(tc.OwnerID).
			SetTrustCenterID(tc.ID).
			SetEmail(otherEmail).
			SetScope(enums.AccessGrantScopeSelected).
			SetStatus(enums.AccessGrantStatusActive).
			Save(internalCtx)
		assert.NilError(t, err)

		status, reply := createToken(t, link(t, authmanager.AnonAccessGrantJWTPrefix+other.ID, otherEmail))
		assert.Check(t, is.Equal(http.StatusForbidden, status))
		assert.Check(t, is.Equal("", reply.AccessToken))
	})

	t.Run("the link of an active grant creates a token tied to the grant, valid for a year", func(t *testing.T) {
		status, reply := createToken(t, grantLink)
		assert.Assert(t, is.Equal(http.StatusCreated, status))
		assert.Check(t, reply.Success)
		assert.Check(t, iamoauth.IsAccessToken(reply.AccessToken))
		assert.Check(t, is.Equal(iamoauth.TokenTypeBearer, reply.TokenType))
		assert.Check(t, time.Until(reply.ExpiresAt) > 364*24*time.Hour)
		assert.Check(t, time.Until(reply.ExpiresAt) <= 365*24*time.Hour)

		stored, err := suite.db.OauthToken.Query().
			Where(oauthtoken.AccessGrantID(grant.ID)).
			Only(auth.WithInternalReadCrossOrgContext(internalCtx))
		assert.NilError(t, err)
		assert.Check(t, is.Equal(tc.ID, stored.ClientID))
		assert.Check(t, is.Equal(iamoauth.KindAccess, stored.Kind))
		assert.Check(t, stored.ConsumedAt == nil)
	})

	t.Run("a token does not outlive its grant", func(t *testing.T) {
		expiresAt := time.Now().Add(time.Hour)

		assert.NilError(t, suite.db.AccessGrant.UpdateOneID(grant.ID).SetExpiresAt(expiresAt).Exec(internalCtx))

		status, reply := createToken(t, grantLink)
		assert.Assert(t, is.Equal(http.StatusCreated, status))
		assert.Check(t, reply.ExpiresAt.Sub(expiresAt).Abs() < time.Minute)
	})
}
