package graphapi_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/auth"
	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/utils/rout"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/core/v2/internal/ent/generated/oauthtoken"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
	authmw "github.com/theopenlane/core/v2/pkg/middleware/auth"
)

// accessGrantTokenExpiryTolerance is the clock difference allowed when comparing token expiry times
const accessGrantTokenExpiryTolerance = time.Minute

// newAccessGrantTokenIssuer returns an OAuth token issuer for the access grant token tests
func newAccessGrantTokenIssuer(t *testing.T) *iamoauth.TokenIssuer {
	t.Helper()

	version, secret, err := tokens.GenerateAPITokenKeyMaterial()
	assert.NilError(t, err)

	_, key, err := ed25519.GenerateKey(rand.Reader)
	assert.NilError(t, err)

	tm, err := tokens.NewWithKey(key, tokens.Config{
		Audience:        accessGrantTokenIssuer,
		Issuer:          accessGrantTokenIssuer,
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

// TestAccessGrantAPIToken covers an API token from the link that creates it to the documents it reads
func TestAccessGrantAPIToken(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	otherOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter

	dbCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)

	newDoc := func(org *th.TrustCenterOrg, visibility enums.TrustCenterDocumentVisibility) string {
		return (&th.TrustCenterDocBuilder{Client: suite.Client, TrustCenterID: org.TrustCenter.ID, Visibility: visibility}).MustNew(org.Owner.UserCtx, t).ID
	}

	grantedDocID := newDoc(tcOrg, enums.TrustCenterDocumentVisibilityProtected)
	withheldDocID := newDoc(tcOrg, enums.TrustCenterDocumentVisibilityProtected)
	publicDocID := newDoc(tcOrg, enums.TrustCenterDocumentVisibilityPubliclyVisible)
	hiddenDocID := newDoc(tcOrg, enums.TrustCenterDocumentVisibilityNotVisible)
	foreignDocID := newDoc(otherOrg, enums.TrustCenterDocumentVisibilityProtected)

	issuer := newAccessGrantTokenIssuer(t)
	h := &handlers.Handler{DBClient: suite.Client.DB, OAuthTokens: issuer}

	keys, err := suite.Client.DB.TokenManager.Keys()
	assert.NilError(t, err)

	validator := tokens.NewJWKSValidator(keys, accessGrantTokenIssuer, accessGrantTokenIssuer)

	conf := authmw.NewAuthOptions(
		authmw.WithDBClient(suite.Client.DB),
		authmw.WithValidator(validator),
		authmw.WithAllowAnonymous(true),
		authmw.WithOAuthTokenIssuer(issuer, accessGrantTokenIssuer),
	)

	setAPIAccess := func(t *testing.T, enabled bool) {
		t.Helper()

		updated, err := suite.Client.DB.TrustCenterSetting.Update().
			Where(trustcentersetting.TrustCenterID(trustCenter.ID), trustcentersetting.EnvironmentEQ(enums.TrustCenterEnvironmentLive)).
			SetAPIAccessEnabled(enabled).
			Save(dbCtx)
		assert.NilError(t, err)
		assert.Equal(t, 1, updated)
	}

	// request runs the bearer credential through the request authentication the server uses
	request := func(t *testing.T, opts *authmw.Options, bearer string) (echo.Context, *httptest.ResponseRecorder, error) {
		t.Helper()

		req := httptest.NewRequest(http.MethodPost, "/trustcenter/auth/token", nil)
		req.Header.Set("Authorization", "Bearer "+bearer)

		rec := httptest.NewRecorder()
		ec := echo.New().NewContext(req, rec)

		return ec, rec, authmw.AuthenticateRequest(ec, opts, validator)
	}

	authenticate := func(t *testing.T, bearer string) (context.Context, error) {
		t.Helper()

		ec, _, err := request(t, &conf, bearer)

		return ec.Request().Context(), err
	}

	// link signs the credential an emailed link carries
	link := func(t *testing.T, subject, email string) string {
		t.Helper()

		token, _, err := suite.Client.DB.TokenManager.CreateTokenPair(&tokens.Claims{
			UserID:        subject,
			OrgID:         trustCenter.OwnerID,
			TrustCenterID: trustCenter.ID,
			Email:         email,
		})
		assert.NilError(t, err)

		return token
	}

	// createToken asks for an API token with the bearer credential
	createToken := func(t *testing.T, bearer string) (int, models.AccessGrantTokenReply) {
		t.Helper()

		ec, rec, err := request(t, &conf, bearer)
		assert.NilError(t, err)
		assert.NilError(t, h.CreateAccessGrantToken(ec))

		var reply models.AccessGrantTokenReply

		assert.NilError(t, json.Unmarshal(rec.Body.Bytes(), &reply))

		return rec.Code, reply
	}

	// fileShown reports whether the caller is given the file of the document
	fileShown := func(t *testing.T, ctx context.Context, docID string) bool {
		t.Helper()

		resp, err := suite.Client.API.GetTrustCenterDocByID(ctx, docID)
		assert.NilError(t, err)

		return resp.TrustCenterDoc.OriginalFile != nil && *resp.TrustCenterDoc.OriginalFile.PresignedURL != ""
	}

	grantEmail := strings.ToLower(gofakeit.LetterN(12)) + "@fedramp.gov"

	created, err := suite.Client.API.CreateAccessGrant(tcOrg.Owner.UserCtx, testclient.CreateAccessGrantInput{
		Email:             grantEmail,
		TrustCenterID:     &trustCenter.ID,
		Scope:             &enums.AccessGrantScopeSelected,
		TrustCenterDocIDs: []string{grantedDocID},
	})
	assert.NilError(t, err)

	grantID := created.CreateAccessGrant.AccessGrant.ID
	grantSubject := hooks.AccessGrantSubject(grantID)
	grantLink := link(t, grantSubject, grantEmail)

	setAPIAccess(t, true)

	t.Run("a visitor without a grant is not given the file of a protected document", func(t *testing.T) {
		visitor := th.CreateAnonymousTrustCenterContext(trustCenter.ID, trustCenter.OwnerID)

		assert.Check(t, !fileShown(t, visitor, grantedDocID))
		assert.Check(t, !fileShown(t, visitor, withheldDocID))
		assert.Check(t, fileShown(t, visitor, publicDocID))
	})

	t.Run("a browsing session cannot create a token", func(t *testing.T) {
		code, reply := createToken(t, link(t, authmanager.AnonTrustCenterJWTPrefix+ulids.New().String(), ""))
		assert.Check(t, is.Equal(http.StatusUnauthorized, code))
		assert.Check(t, is.Equal("", reply.AccessToken))
	})

	t.Run("the link of a pending grant is rejected", func(t *testing.T) {
		_, err := authenticate(t, grantLink)
		assert.ErrorIs(t, err, authmw.ErrAnonymousAccessNotAllowed)
	})

	_, err = suite.Client.API.ApproveAccessGrant(tcOrg.Owner.UserCtx, grantID)
	assert.NilError(t, err)

	t.Run("no token is created while API access is off", func(t *testing.T) {
		setAPIAccess(t, false)

		code, reply := createToken(t, grantLink)
		assert.Check(t, is.Equal(http.StatusBadRequest, code))
		assert.Check(t, is.Equal("", reply.AccessToken))

		setAPIAccess(t, true)
	})

	code, reply := createToken(t, grantLink)
	assert.Assert(t, is.Equal(http.StatusCreated, code))

	apiToken := reply.AccessToken

	t.Run("the link of an active grant creates a token tied to the grant, valid for a year", func(t *testing.T) {
		assert.Check(t, reply.Success)
		assert.Check(t, iamoauth.IsAccessToken(apiToken))
		assert.Check(t, is.Equal(iamoauth.TokenTypeBearer, reply.TokenType))
		assert.Check(t, time.Until(reply.ExpiresAt) > 364*24*time.Hour)
		assert.Check(t, time.Until(reply.ExpiresAt) <= 365*24*time.Hour)

		stored, err := suite.Client.DB.OauthToken.Query().Where(oauthtoken.AccessGrantID(grantID)).Only(auth.WithInternalReadCrossOrgContext(dbCtx))
		assert.NilError(t, err)
		assert.Check(t, is.Equal(trustCenter.ID, stored.ClientID))
		assert.Check(t, is.Equal(iamoauth.KindAccess, stored.Kind))
		assert.Check(t, stored.ConsumedAt == nil)
		assert.Check(t, stored.ExpiresAt.Sub(reply.ExpiresAt).Abs() < accessGrantTokenExpiryTolerance)
	})

	t.Run("a token cannot create another token", func(t *testing.T) {
		code, reply := createToken(t, apiToken)
		assert.Check(t, is.Equal(http.StatusUnauthorized, code))
		assert.Check(t, is.Equal("", reply.AccessToken))
	})

	t.Run("the token acts as the grant, limited to its trust center", func(t *testing.T) {
		ctx, err := authenticate(t, apiToken)
		assert.NilError(t, err)

		caller, ok := auth.CallerFromContext(ctx)
		assert.Assert(t, ok)
		assert.Check(t, is.Equal(grantSubject, caller.SubjectID))
		assert.Check(t, is.Equal(trustCenter.OwnerID, caller.OrganizationID))
		assert.Check(t, is.Equal(grantEmail, caller.SubjectEmail))
		assert.Check(t, caller.IsAnonymous())
		assert.Check(t, auth.IsTrustCenterFromContext(ctx))
		assert.Check(t, !auth.HasCrossOrgCapabilities(ctx))

		activeTrustCenterID, ok := auth.ActiveTrustCenterIDKey.Get(ctx)
		assert.Assert(t, ok)
		assert.Check(t, is.Equal(trustCenter.ID, activeTrustCenterID))
	})

	t.Run("the token reads the files of the documents its grant names and no others", func(t *testing.T) {
		ctx, err := authenticate(t, apiToken)
		assert.NilError(t, err)

		assert.Check(t, fileShown(t, ctx, grantedDocID))
		assert.Check(t, !fileShown(t, ctx, withheldDocID))
		assert.Check(t, fileShown(t, ctx, publicDocID))

		_, err = suite.Client.API.GetTrustCenterDocByID(ctx, hiddenDocID)
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)

		_, err = suite.Client.API.GetTrustCenterDocByID(ctx, foreignDocID)
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	})

	t.Run("the token cannot change or list what the organization manages", func(t *testing.T) {
		ctx, err := authenticate(t, apiToken)
		assert.NilError(t, err)

		_, err = suite.Client.API.UpdateAccessGrant(ctx, grantID, testclient.UpdateAccessGrantInput{AddTrustCenterDocIDs: []string{withheldDocID}})
		assert.Check(t, err != nil)

		_, err = suite.Client.API.RevokeAccessGrant(ctx, grantID)
		assert.Check(t, err != nil)

		_, err = suite.Client.API.UpdateTrustCenterDoc(ctx, grantedDocID, testclient.UpdateTrustCenterDocInput{Title: new("changed by a token")}, nil, nil)
		assert.Check(t, err != nil)

		grants, err := suite.Client.API.GetAllAccessGrants(ctx, nil, nil, nil, nil, nil)
		assert.Check(t, err != nil || len(grants.AccessGrants.Edges) == 0)

		assert.Check(t, !fileShown(t, ctx, withheldDocID))
	})

	t.Run("a document added to the grant is readable with the same token", func(t *testing.T) {
		_, err := suite.Client.API.UpdateAccessGrant(tcOrg.Owner.UserCtx, grantID, testclient.UpdateAccessGrantInput{AddTrustCenterDocIDs: []string{withheldDocID}})
		assert.NilError(t, err)

		ctx, err := authenticate(t, apiToken)
		assert.NilError(t, err)
		assert.Check(t, fileShown(t, ctx, withheldDocID))
	})

	t.Run("declining a document of the grant takes it from the token, approving it gives it back", func(t *testing.T) {
		ctx, err := authenticate(t, apiToken)
		assert.NilError(t, err)

		_, err = suite.Client.API.DeclineAccessGrantDocuments(ctx, grantID, []string{withheldDocID})
		assert.Check(t, err != nil)

		_, err = suite.Client.API.DeclineAccessGrantDocuments(tcOrg.Owner.UserCtx, grantID, []string{withheldDocID})
		assert.NilError(t, err)
		assert.Check(t, !fileShown(t, ctx, withheldDocID))
		assert.Check(t, fileShown(t, ctx, grantedDocID))

		_, err = suite.Client.API.ApproveAccessGrantDocuments(ctx, grantID, []string{withheldDocID})
		assert.Check(t, err != nil)
		assert.Check(t, !fileShown(t, ctx, withheldDocID))

		resp, err := suite.Client.API.ApproveAccessGrantDocuments(tcOrg.Owner.UserCtx, grantID, []string{withheldDocID})
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, resp.ApproveAccessGrantDocuments.AccessGrant.Status))
		assert.Check(t, fileShown(t, ctx, withheldDocID))

		_, err = suite.Client.API.ApproveAccessGrantDocuments(tcOrg.Owner.UserCtx, grantID, []string{publicDocID})
		assert.Check(t, err != nil)
	})

	t.Run("the token is rejected where anonymous access is off", func(t *testing.T) {
		closed := authmw.NewAuthOptions(
			authmw.WithDBClient(suite.Client.DB),
			authmw.WithValidator(validator),
			authmw.WithAllowAnonymous(false),
			authmw.WithOAuthTokenIssuer(issuer, accessGrantTokenIssuer),
		)

		_, _, err := request(t, &closed, apiToken)
		assert.ErrorIs(t, err, authmw.ErrAnonymousAccessNotAllowed)
	})

	t.Run("the token is rejected where OAuth tokens are not set up", func(t *testing.T) {
		unset := authmw.NewAuthOptions(
			authmw.WithDBClient(suite.Client.DB),
			authmw.WithValidator(validator),
			authmw.WithAllowAnonymous(true),
		)

		_, _, err := request(t, &unset, apiToken)
		assert.ErrorIs(t, err, rout.ErrInvalidCredentials)
	})

	t.Run("a token that was never issued is rejected", func(t *testing.T) {
		_, err := authenticate(t, apiToken[:len(apiToken)-4]+"0000")
		assert.Check(t, err != nil)
	})

	t.Run("the token stops working while API access is off", func(t *testing.T) {
		setAPIAccess(t, false)

		_, err := authenticate(t, apiToken)
		assert.ErrorIs(t, err, authmw.ErrAccessGrantInactive)

		setAPIAccess(t, true)

		_, err = authenticate(t, apiToken)
		assert.NilError(t, err)
	})

	t.Run("the token stops working once the grant expires", func(t *testing.T) {
		assert.NilError(t, suite.Client.DB.AccessGrant.UpdateOneID(grantID).SetExpiresAt(time.Now().Add(-time.Minute)).Exec(dbCtx))

		_, err := authenticate(t, apiToken)
		assert.ErrorIs(t, err, authmw.ErrAccessGrantInactive)

		assert.NilError(t, suite.Client.DB.AccessGrant.UpdateOneID(grantID).ClearExpiresAt().Exec(dbCtx))

		_, err = authenticate(t, apiToken)
		assert.NilError(t, err)
	})

	t.Run("a token lasts no longer than its grant and reports when it expired", func(t *testing.T) {
		const grantLifetime = 3 * time.Second

		expiresAt := time.Now().Add(grantLifetime)

		shortLived, err := suite.Client.API.CreateAccessGrant(tcOrg.Owner.UserCtx, testclient.CreateAccessGrantInput{
			Email:         strings.ToLower(gofakeit.LetterN(12)) + "@gsa.gov",
			TrustCenterID: &trustCenter.ID,
			ExpiresAt:     &expiresAt,
		})
		assert.NilError(t, err)

		shortLivedID := shortLived.CreateAccessGrant.AccessGrant.ID

		_, err = suite.Client.API.ApproveAccessGrant(tcOrg.Owner.UserCtx, shortLivedID)
		assert.NilError(t, err)

		code, reply := createToken(t, link(t, hooks.AccessGrantSubject(shortLivedID), shortLived.CreateAccessGrant.AccessGrant.Email))
		assert.Assert(t, is.Equal(http.StatusCreated, code))
		assert.Check(t, reply.ExpiresAt.Sub(expiresAt).Abs() < time.Second)

		time.Sleep(time.Until(expiresAt) + time.Second)

		_, err = authenticate(t, reply.AccessToken)
		assert.ErrorIs(t, err, authmw.ErrAccessGrantTokenExpired)
	})

	t.Run("revoking the grant ends its token and the access it gave", func(t *testing.T) {
		_, err := suite.Client.API.RevokeAccessGrant(tcOrg.Owner.UserCtx, grantID)
		assert.NilError(t, err)

		_, err = authenticate(t, apiToken)
		assert.ErrorIs(t, err, authmw.ErrAccessGrantInactive)

		stored, err := suite.Client.DB.OauthToken.Query().Where(oauthtoken.AccessGrantID(grantID)).Only(auth.WithInternalReadCrossOrgContext(dbCtx))
		assert.NilError(t, err)
		assert.Check(t, stored.ConsumedAt != nil)

		_, err = authenticate(t, grantLink)
		assert.ErrorIs(t, err, authmw.ErrAnonymousAccessNotAllowed)
	})

	th.CleanupOrganizationDataWithContext(otherOrg.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}
