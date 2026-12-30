package graphapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	authmw "github.com/theopenlane/core/v2/pkg/middleware/auth"
)

// accessGrantTokenIssuer is the issuer and audience the test token manager signs with
const accessGrantTokenIssuer = "http://localhost:17608"

func TestAccessGrantTokenAuthentication(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	otherOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())

	// a grant made and approved by an editor, no nda request exists for it
	grantEmail := strings.ToLower(gofakeit.Email())

	created, err := suite.Client.API.CreateAccessGrant(tcOrg.Owner.UserCtx, testclient.CreateAccessGrantInput{
		Email:         grantEmail,
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	grantID := created.CreateAccessGrant.AccessGrant.ID
	assert.Equal(t, enums.AccessGrantStatusPending, created.CreateAccessGrant.AccessGrant.Status)

	keys, err := suite.Client.DB.TokenManager.Keys()
	assert.NilError(t, err)

	validator := tokens.NewJWKSValidator(keys, accessGrantTokenIssuer, accessGrantTokenIssuer)

	conf := authmw.NewAuthOptions(
		authmw.WithDBClient(suite.Client.DB),
		authmw.WithValidator(validator),
		authmw.WithAllowAnonymous(true),
	)

	// authenticateWith runs a signed token for the subject through the request authentication the
	// server uses and returns the request context it leaves behind
	authenticateWith := func(t *testing.T, opts *authmw.Options, subject, orgID, trustCenterID string) (context.Context, error) {
		t.Helper()

		token, _, err := suite.Client.DB.TokenManager.CreateTokenPair(&tokens.Claims{
			UserID:        subject,
			OrgID:         orgID,
			TrustCenterID: trustCenterID,
			Email:         grantEmail,
		})
		assert.NilError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token)

		ec := echo.New().NewContext(req, httptest.NewRecorder())
		err = authmw.AuthenticateRequest(ec, opts, validator)

		return ec.Request().Context(), err
	}

	authenticate := func(t *testing.T, subject, orgID, trustCenterID string) error {
		t.Helper()

		_, err := authenticateWith(t, &conf, subject, orgID, trustCenterID)

		return err
	}

	grantSubject := hooks.AccessGrantSubject(grantID)
	dbCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)

	t.Run("a pending grant is rejected", func(t *testing.T) {
		assert.ErrorIs(t, authenticate(t, grantSubject, trustCenter.OwnerID, trustCenter.ID), authmw.ErrAnonymousAccessNotAllowed)
	})

	approved, err := suite.Client.API.ApproveAccessGrant(tcOrg.Owner.UserCtx, grantID)
	assert.NilError(t, err)
	assert.Equal(t, enums.AccessGrantStatusActive, approved.ApproveAccessGrant.AccessGrant.Status)
	assert.Check(t, approved.ApproveAccessGrant.AccessGrant.GrantedAt != nil)
	assert.Check(t, approved.ApproveAccessGrant.AccessGrant.GrantedByUserID != nil)

	t.Run("the first use of the link verifies the grant email", func(t *testing.T) {
		grant, err := suite.Client.DB.AccessGrant.Get(dbCtx, grantID)
		assert.NilError(t, err)
		assert.Assert(t, grant.EmailVerifiedAt == nil)

		assert.NilError(t, authenticate(t, grantSubject, trustCenter.OwnerID, trustCenter.ID))

		grant, err = suite.Client.DB.AccessGrant.Get(dbCtx, grantID)
		assert.NilError(t, err)
		assert.Assert(t, grant.EmailVerifiedAt != nil)

		verifiedAt := *grant.EmailVerifiedAt

		assert.NilError(t, authenticate(t, grantSubject, trustCenter.OwnerID, trustCenter.ID))

		grant, err = suite.Client.DB.AccessGrant.Get(dbCtx, grantID)
		assert.NilError(t, err)
		assert.Check(t, grant.EmailVerifiedAt.Equal(verifiedAt))
	})

	t.Run("an active grant is accepted and its claims become the caller", func(t *testing.T) {
		ctx, err := authenticateWith(t, &conf, grantSubject, trustCenter.OwnerID, trustCenter.ID)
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

	t.Run("a rejected grant leaves no caller on the request", func(t *testing.T) {
		ctx, err := authenticateWith(t, &conf, grantSubject, trustCenter.OwnerID, otherOrg.TrustCenter.ID)
		assert.ErrorIs(t, err, authmw.ErrAnonymousAccessNotAllowed)

		_, ok := auth.CallerFromContext(ctx)
		assert.Check(t, !ok)

		_, ok = auth.ActiveTrustCenterIDKey.Get(ctx)
		assert.Check(t, !ok)
	})

	t.Run("an active grant is rejected when anonymous access is off", func(t *testing.T) {
		closed := authmw.NewAuthOptions(
			authmw.WithDBClient(suite.Client.DB),
			authmw.WithValidator(validator),
			authmw.WithAllowAnonymous(false),
		)

		_, err := authenticateWith(t, &closed, grantSubject, trustCenter.OwnerID, trustCenter.ID)
		assert.ErrorIs(t, err, authmw.ErrAnonymousAccessNotAllowed)
	})

	t.Run("a tampered token is rejected", func(t *testing.T) {
		token, _, err := suite.Client.DB.TokenManager.CreateTokenPair(&tokens.Claims{
			UserID:        grantSubject,
			OrgID:         trustCenter.OwnerID,
			TrustCenterID: trustCenter.ID,
		})
		assert.NilError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer "+token[:len(token)-2]+"xx")

		assert.Assert(t, authmw.AuthenticateRequest(echo.New().NewContext(req, httptest.NewRecorder()), &conf, validator) != nil)
	})

	t.Run("a token naming another trust center is rejected", func(t *testing.T) {
		assert.ErrorIs(t, authenticate(t, grantSubject, trustCenter.OwnerID, otherOrg.TrustCenter.ID), authmw.ErrAnonymousAccessNotAllowed)
	})

	t.Run("a token naming another organization is rejected", func(t *testing.T) {
		assert.ErrorIs(t, authenticate(t, grantSubject, otherOrg.TrustCenter.OwnerID, trustCenter.ID), authmw.ErrAnonymousAccessNotAllowed)
		assert.ErrorIs(t, authenticate(t, grantSubject, otherOrg.TrustCenter.OwnerID, otherOrg.TrustCenter.ID), authmw.ErrAnonymousAccessNotAllowed)
	})

	t.Run("a grant that does not exist is rejected", func(t *testing.T) {
		assert.ErrorIs(t, authenticate(t, hooks.AccessGrantSubject(ulids.New().String()), trustCenter.OwnerID, trustCenter.ID), authmw.ErrAnonymousAccessNotAllowed)
	})

	t.Run("an anonymous trust center token that names no grant is not checked", func(t *testing.T) {
		assert.NilError(t, authenticate(t, authmanager.AnonTrustCenterJWTPrefix+ulids.New().String(), trustCenter.OwnerID, trustCenter.ID))
	})

	t.Run("a link issued to a signed request before access grants existed", func(t *testing.T) {
		signed, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         strings.ToLower(gofakeit.Email()),
			TrustCenterID: &trustCenter.ID,
			Status:        new(enums.TrustCenterNDARequestStatusSigned),
		})
		assert.NilError(t, err)

		requestID := signed.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID
		requestSubject := authmanager.AnonTrustCenterJWTPrefix + requestID

		request, err := suite.Client.DB.TrustCenterNDARequest.Get(dbCtx, requestID)
		assert.NilError(t, err)
		assert.Assert(t, request.AccessGrantID != nil)

		linkedSubject := hooks.AccessGrantSubject(*request.AccessGrantID)

		setSignedAt := func(t *testing.T, signedAt time.Time) {
			t.Helper()

			assert.NilError(t, suite.Client.DB.TrustCenterNDARequest.UpdateOneID(requestID).SetSignedAt(models.DateTime(signedAt)).Exec(dbCtx))
		}

		subjectOf := func(t *testing.T, orgID, trustCenterID string) string {
			t.Helper()

			ctx, err := authenticateWith(t, &conf, requestSubject, orgID, trustCenterID)
			assert.NilError(t, err)

			caller, ok := auth.CallerFromContext(ctx)
			assert.Assert(t, ok)

			return caller.SubjectID
		}

		setSignedAt(t, time.Now().Add(-time.Minute))

		t.Run("acts as the access grant when issued after signing", func(t *testing.T) {
			assert.Check(t, is.Equal(linkedSubject, subjectOf(t, trustCenter.OwnerID, trustCenter.ID)))
		})

		t.Run("stays the request when it names another trust center or organization", func(t *testing.T) {
			assert.Check(t, is.Equal(requestSubject, subjectOf(t, trustCenter.OwnerID, otherOrg.TrustCenter.ID)))
			assert.Check(t, is.Equal(requestSubject, subjectOf(t, otherOrg.TrustCenter.OwnerID, trustCenter.ID)))
			assert.Check(t, is.Equal(requestSubject, subjectOf(t, otherOrg.TrustCenter.OwnerID, otherOrg.TrustCenter.ID)))
		})

		t.Run("stays the request when the token carries no email, as a browsing session does", func(t *testing.T) {
			token, _, err := suite.Client.DB.TokenManager.CreateTokenPair(&tokens.Claims{
				UserID:        requestSubject,
				OrgID:         trustCenter.OwnerID,
				TrustCenterID: trustCenter.ID,
			})
			assert.NilError(t, err)

			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.Header.Set("Authorization", "Bearer "+token)

			ec := echo.New().NewContext(req, httptest.NewRecorder())
			assert.NilError(t, authmw.AuthenticateRequest(ec, &conf, validator))

			caller, ok := auth.CallerFromContext(ec.Request().Context())
			assert.Assert(t, ok)
			assert.Check(t, is.Equal(requestSubject, caller.SubjectID))
		})

		t.Run("stays the request when issued before signing", func(t *testing.T) {
			setSignedAt(t, time.Now().Add(time.Minute))
			assert.Check(t, is.Equal(requestSubject, subjectOf(t, trustCenter.OwnerID, trustCenter.ID)))

			setSignedAt(t, time.Now().Add(-time.Minute))
		})

		t.Run("stays the request when the access grant has expired", func(t *testing.T) {
			assert.NilError(t, suite.Client.DB.AccessGrant.UpdateOneID(*request.AccessGrantID).SetExpiresAt(time.Now().Add(-time.Minute)).Exec(dbCtx))
			assert.Check(t, is.Equal(requestSubject, subjectOf(t, trustCenter.OwnerID, trustCenter.ID)))

			assert.NilError(t, suite.Client.DB.AccessGrant.UpdateOneID(*request.AccessGrantID).ClearExpiresAt().Exec(dbCtx))
		})

		t.Run("stays the request when the access grant is revoked", func(t *testing.T) {
			_, err := suite.Client.API.RevokeAccessGrant(tcOrg.Owner.UserCtx, *request.AccessGrantID)
			assert.NilError(t, err)
			assert.Check(t, is.Equal(requestSubject, subjectOf(t, trustCenter.OwnerID, trustCenter.ID)))
		})
	})

	t.Run("an expired grant is rejected", func(t *testing.T) {
		assert.NilError(t, suite.Client.DB.AccessGrant.UpdateOneID(grantID).SetExpiresAt(time.Now().Add(-time.Minute)).Exec(dbCtx))
		assert.ErrorIs(t, authenticate(t, grantSubject, trustCenter.OwnerID, trustCenter.ID), authmw.ErrAnonymousAccessNotAllowed)

		assert.NilError(t, suite.Client.DB.AccessGrant.UpdateOneID(grantID).ClearExpiresAt().Exec(dbCtx))
		assert.NilError(t, authenticate(t, grantSubject, trustCenter.OwnerID, trustCenter.ID))
	})

	t.Run("a revoked grant is rejected", func(t *testing.T) {
		_, err := suite.Client.API.RevokeAccessGrant(tcOrg.Owner.UserCtx, grantID)
		assert.NilError(t, err)
		assert.ErrorIs(t, authenticate(t, grantSubject, trustCenter.OwnerID, trustCenter.ID), authmw.ErrAnonymousAccessNotAllowed)
	})

	th.CleanupOrganizationDataWithContext(otherOrg.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}
