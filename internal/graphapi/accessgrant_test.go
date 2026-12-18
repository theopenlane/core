package graphapi_test

import (
	"context"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
)

func TestAccessGrantLifecycle(t *testing.T) {
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	protectedDoc := (&th.TrustCenterDocBuilder{
		Client:        suite.Client,
		TrustCenterID: trustCenter.ID,
		Visibility:    enums.TrustCenterDocumentVisibilityProtected,
	}).MustNew(tcOrg.Owner.UserCtx, t)

	email := gofakeit.Email()

	resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         email,
		TrustCenterID: &trustCenter.ID,
		Status:        new(enums.TrustCenterNDARequestStatusSigned),
	})
	assert.NilError(t, err)

	requestID := resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID
	dbCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)

	signed, err := suite.Client.DB.TrustCenterNDARequest.Get(dbCtx, requestID)
	assert.NilError(t, err)
	assert.Assert(t, signed.AccessGrantID != nil)

	grantID := *signed.AccessGrantID
	grantCtx := th.CreateAccessGrantContext(trustCenter.ID, trustCenter.OwnerID, grantID)

	canOpen := func(ctx context.Context) bool {
		docResp, err := suite.Client.API.GetTrustCenterDocByID(ctx, protectedDoc.ID)
		assert.NilError(t, err)

		return docResp.TrustCenterDoc.OriginalFile != nil
	}

	grant, err := suite.Client.DB.AccessGrant.Get(dbCtx, grantID)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
	assert.Check(t, is.Equal(enums.AccessGrantScopeAll, grant.Scope))
	assert.Check(t, grant.AgreementRequired)
	assert.Check(t, grant.AgreementSignedAt != nil)
	assert.Check(t, grant.GrantedAt != nil)
	assert.Check(t, canOpen(grantCtx))

	t.Run("the request identity gives no access", func(t *testing.T) {
		requestCtx, _ := th.CreateAnonymousTrustCenterContextForSubject(trustCenter.ID, trustCenter.OwnerID, requestID, "")
		assert.Check(t, !canOpen(requestCtx))
	})

	t.Run("a grantee cannot manage the grant", func(t *testing.T) {
		_, err := suite.Client.API.RevokeAccessGrant(grantCtx, grantID)
		assert.Assert(t, err != nil)
	})

	t.Run("a member cannot revoke", func(t *testing.T) {
		_, err := suite.Client.API.RevokeAccessGrant(tcOrg.Member.UserCtx, grantID)
		assert.Assert(t, err != nil)
		assert.Check(t, canOpen(grantCtx))
	})

	t.Run("revoking removes access and records who revoked", func(t *testing.T) {
		revoked, err := suite.Client.API.RevokeAccessGrant(tcOrg.Owner.UserCtx, grantID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusRevoked, revoked.RevokeAccessGrant.AccessGrant.Status))
		assert.Check(t, revoked.RevokeAccessGrant.AccessGrant.RevokedAt != nil)
		assert.Check(t, revoked.RevokeAccessGrant.AccessGrant.RevokedByUserID != nil)
		assert.Check(t, !canOpen(grantCtx))
	})

	t.Run("a repeat request after a revoke goes back for approval", func(t *testing.T) {
		_, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         email,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)

		reopened, err := suite.Client.DB.TrustCenterNDARequest.Get(dbCtx, requestID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusNeedsApproval, reopened.Status))
		assert.Check(t, !canOpen(grantCtx))
	})

	t.Run("approving the request restores the grant without a new signature", func(t *testing.T) {
		_, err := suite.Client.API.UpdateTrustCenterNDARequest(tcOrg.Owner.UserCtx, requestID, testclient.UpdateTrustCenterNDARequestInput{
			Status: new(enums.TrustCenterNDARequestStatusApproved),
		})
		assert.NilError(t, err)

		restored, err := suite.Client.DB.TrustCenterNDARequest.Get(dbCtx, requestID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusSigned, restored.Status))

		grant, err := suite.Client.DB.AccessGrant.Get(dbCtx, grantID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, grant.RevokedAt == nil)
		assert.Check(t, canOpen(grantCtx))
	})

	t.Run("narrowing the grant removes access to documents it no longer covers", func(t *testing.T) {
		_, err := suite.Client.API.UpdateAccessGrant(tcOrg.Owner.UserCtx, grantID, testclient.UpdateAccessGrantInput{
			Scope: new(enums.AccessGrantScopeSelected),
		})
		assert.NilError(t, err)
		assert.Check(t, !canOpen(grantCtx))

		_, err = suite.Client.API.UpdateAccessGrant(tcOrg.Owner.UserCtx, grantID, testclient.UpdateAccessGrantInput{
			AddTrustCenterDocIDs: []string{protectedDoc.ID},
		})
		assert.NilError(t, err)
		assert.Check(t, canOpen(grantCtx))
	})

	t.Run("a document limited to full access is not covered by a grant that names it", func(t *testing.T) {
		_, err := suite.Client.DB.TrustCenterDoc.UpdateOneID(protectedDoc.ID).SetAccessSetting(enums.AccessSettingFullOnly).Save(dbCtx)
		assert.NilError(t, err)
		assert.Check(t, !canOpen(grantCtx))

		_, err = suite.Client.DB.TrustCenterDoc.UpdateOneID(protectedDoc.ID).SetAccessSetting(enums.AccessSettingAllGrants).Save(dbCtx)
		assert.NilError(t, err)
		assert.Check(t, canOpen(grantCtx))
	})

	t.Run("a document of another trust center cannot be added", func(t *testing.T) {
		otherOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())

		otherDoc := (&th.TrustCenterDocBuilder{
			Client:        suite.Client,
			TrustCenterID: otherOrg.TrustCenter.ID,
			Visibility:    enums.TrustCenterDocumentVisibilityProtected,
		}).MustNew(otherOrg.Owner.UserCtx, t)

		_, err := suite.Client.API.UpdateAccessGrant(tcOrg.Owner.UserCtx, grantID, testclient.UpdateAccessGrantInput{
			AddTrustCenterDocIDs: []string{otherDoc.ID},
		})
		assert.Assert(t, err != nil)

		th.CleanupOrganizationDataWithContext(otherOrg.Owner.UserCtx, t)
	})

	t.Run("deleting the grant removes access", func(t *testing.T) {
		_, err := suite.Client.API.DeleteAccessGrant(tcOrg.Owner.UserCtx, grantID)
		assert.NilError(t, err)
		assert.Check(t, !canOpen(grantCtx))
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}
