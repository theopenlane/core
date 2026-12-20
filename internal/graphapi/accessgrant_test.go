package graphapi_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrantdocument"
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

	t.Run("the document records who approved it for the grant", func(t *testing.T) {
		row, err := suite.Client.DB.AccessGrantDocument.Query().
			Where(accessgrantdocument.AccessGrantID(grantID), accessgrantdocument.TrustCenterDocID(protectedDoc.ID)).
			Only(dbCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, row.Status))
		assert.Check(t, is.Equal(enums.AccessGrantApprovalMethodManual, *row.ApprovalMethod))
		assert.Check(t, is.Equal(tcOrg.Owner.ID, *row.GrantedByUserID))
		assert.Check(t, row.ApprovedAt != nil && row.GrantedAt != nil)
	})

	t.Run("the documents of a grant are only listed to those who can view the grant", func(t *testing.T) {
		rows, err := suite.Client.DB.AccessGrantDocument.Query().All(tcOrg.Owner.UserCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Len(rows, 1))

		otherOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())

		rows, err = suite.Client.DB.AccessGrantDocument.Query().All(otherOrg.Owner.UserCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Len(rows, 0))

		th.CleanupOrganizationDataWithContext(otherOrg.Owner.UserCtx, t)

		_, err = suite.Client.DB.AccessGrantDocument.Query().All(grantCtx)
		assert.Assert(t, err != nil)
	})

	t.Run("a document a user must approve is left out of a grant for all documents", func(t *testing.T) {
		_, err := suite.Client.API.UpdateAccessGrant(tcOrg.Owner.UserCtx, grantID, testclient.UpdateAccessGrantInput{
			Scope:                   new(enums.AccessGrantScopeAll),
			RemoveTrustCenterDocIDs: []string{protectedDoc.ID},
		})
		assert.NilError(t, err)
		assert.Check(t, canOpen(grantCtx))

		_, err = suite.Client.DB.TrustCenterDoc.UpdateOneID(protectedDoc.ID).SetApprovalMethod(enums.AccessGrantApprovalMethodManual).Save(dbCtx)
		assert.NilError(t, err)
		assert.Check(t, !canOpen(grantCtx))

		_, err = suite.Client.DB.TrustCenterDoc.UpdateOneID(protectedDoc.ID).SetApprovalMethod(enums.AccessGrantApprovalMethodAutomatic).Save(dbCtx)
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

// approvalTimePrecision is the precision the approval time of a request is stored with
const approvalTimePrecision = time.Second

func TestAccessGrantFromSignedRequest(t *testing.T) {
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter
	ownerCtx := tcOrg.Owner.UserCtx
	dbCtx := th.SetInternalContext(ownerCtx, suite.Client.DB)

	newDoc := func() string {
		return (&th.TrustCenterDocBuilder{
			Client:        suite.Client,
			TrustCenterID: trustCenter.ID,
			Visibility:    enums.TrustCenterDocumentVisibilityProtected,
		}).MustNew(ownerCtx, t).ID
	}

	docA := newDoc()
	separateDoc := newDoc()

	_, err := suite.Client.DB.TrustCenterDoc.UpdateOneID(separateDoc).SetApprovalMethod(enums.AccessGrantApprovalMethodManual).Save(dbCtx)
	assert.NilError(t, err)

	newGrant := func(t *testing.T, email string, docIDs ...string) string {
		t.Helper()

		created, err := suite.Client.API.CreateAccessGrant(ownerCtx, testclient.CreateAccessGrantInput{
			Email:             email,
			TrustCenterID:     &trustCenter.ID,
			Scope:             new(enums.AccessGrantScopeSelected),
			TrustCenterDocIDs: docIDs,
		})
		assert.NilError(t, err)

		return created.CreateAccessGrant.AccessGrant.ID
	}

	newRequest := func(t *testing.T, email string, status *enums.TrustCenterNDARequestStatus) string {
		t.Helper()

		resp, err := suite.Client.API.CreateTrustCenterNDARequest(ownerCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         email,
			TrustCenterID: &trustCenter.ID,
			Status:        status,
		})
		assert.NilError(t, err)

		return resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID
	}

	setStatus := func(t *testing.T, requestID string, status enums.TrustCenterNDARequestStatus) {
		t.Helper()

		_, err := suite.Client.API.UpdateTrustCenterNDARequest(ownerCtx, requestID, testclient.UpdateTrustCenterNDARequestInput{Status: &status})
		assert.NilError(t, err)
	}

	loadGrant := func(t *testing.T, grantID string) (*ent.AccessGrant, []string) {
		t.Helper()

		grant, err := suite.Client.DB.AccessGrant.Get(dbCtx, grantID)
		assert.NilError(t, err)

		docIDs, err := grant.QueryTrustCenterDocs().IDs(dbCtx)
		assert.NilError(t, err)

		return grant, docIDs
	}

	linkedGrant := func(t *testing.T, requestID string) string {
		t.Helper()

		request, err := suite.Client.DB.TrustCenterNDARequest.Get(dbCtx, requestID)
		assert.NilError(t, err)
		assert.Assert(t, request.AccessGrantID != nil)

		return *request.AccessGrantID
	}

	t.Run("a signed full access request widens an approved grant and keeps its documents", func(t *testing.T) {
		email := strings.ToLower(gofakeit.Email())
		grantID := newGrant(t, email, docA)

		_, err := suite.Client.API.ApproveAccessGrant(ownerCtx, grantID)
		assert.NilError(t, err)

		requestID := newRequest(t, email, new(enums.TrustCenterNDARequestStatusSigned))
		assert.Check(t, is.Equal(grantID, linkedGrant(t, requestID)))

		grant, docIDs := loadGrant(t, grantID)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantScopeAll, grant.Scope))
		assert.Check(t, is.DeepEqual([]string{docA}, docIDs))
		assert.Check(t, grant.AgreementSignedAt != nil)
	})

	t.Run("a grant nobody approved becomes what the signed request covers", func(t *testing.T) {
		email := strings.ToLower(gofakeit.Email())
		grantID := newGrant(t, email, separateDoc)

		requestID := newRequest(t, email, new(enums.TrustCenterNDARequestStatusSigned))
		assert.Check(t, is.Equal(grantID, linkedGrant(t, requestID)))

		grant, docIDs := loadGrant(t, grantID)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantScopeAll, grant.Scope))
		assert.Check(t, is.Len(docIDs, 0))
	})

	t.Run("the documents of a signed request are recorded as approved the way the request was", func(t *testing.T) {
		email := strings.ToLower(gofakeit.Email())

		resp, err := suite.Client.API.CreateTrustCenterNDARequest(ownerCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:         gofakeit.FirstName(),
			LastName:          gofakeit.LastName(),
			Email:             email,
			TrustCenterID:     &trustCenter.ID,
			AccessLevel:       new(enums.TrustCenterNDARequestAccessLevelLimited),
			TrustCenterDocIDs: []string{docA},
			Status:            new(enums.TrustCenterNDARequestStatusSigned),
		})
		assert.NilError(t, err)

		grantID := linkedGrant(t, resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID)

		grant, docIDs := loadGrant(t, grantID)
		assert.Check(t, is.Equal(enums.AccessGrantScopeSelected, grant.Scope))
		assert.Check(t, is.DeepEqual([]string{docA}, docIDs))

		row, err := suite.Client.DB.AccessGrantDocument.Query().
			Where(accessgrantdocument.AccessGrantID(grantID), accessgrantdocument.TrustCenterDocID(docA)).
			Only(dbCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, row.Status))
		assert.Check(t, is.Equal(enums.AccessGrantApprovalMethodAutomatic, *row.ApprovalMethod))
		assert.Check(t, row.GrantedByUserID == nil)
	})

	t.Run("a revoked grant stays revoked when the new request was not approved", func(t *testing.T) {
		email := strings.ToLower(gofakeit.Email())
		grantID := newGrant(t, email, docA)

		_, err := suite.Client.API.ApproveAccessGrant(ownerCtx, grantID)
		assert.NilError(t, err)

		_, err = suite.Client.API.RevokeAccessGrant(ownerCtx, grantID)
		assert.NilError(t, err)

		requestID := newRequest(t, email, nil)
		setStatus(t, requestID, enums.TrustCenterNDARequestStatusSigned)

		grant, _ := loadGrant(t, grantID)
		assert.Check(t, is.Equal(enums.AccessGrantStatusRevoked, grant.Status))
		assert.Check(t, grant.AgreementSignedAt != nil)
	})

	t.Run("a revoked grant is active again once the new request is approved and signed", func(t *testing.T) {
		email := strings.ToLower(gofakeit.Email())
		grantID := newGrant(t, email, docA)

		_, err := suite.Client.API.ApproveAccessGrant(ownerCtx, grantID)
		assert.NilError(t, err)

		_, err = suite.Client.API.RevokeAccessGrant(ownerCtx, grantID)
		assert.NilError(t, err)

		requestID := newRequest(t, email, nil)

		// the approval time has whole second precision and must fall after the revoke
		time.Sleep(approvalTimePrecision)
		setStatus(t, requestID, enums.TrustCenterNDARequestStatusApproved)
		setStatus(t, requestID, enums.TrustCenterNDARequestStatusSigned)

		assert.Check(t, is.Equal(grantID, linkedGrant(t, requestID)))

		grant, docIDs := loadGrant(t, grantID)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantScopeAll, grant.Scope))
		assert.Check(t, is.Len(docIDs, 0))
		assert.Check(t, grant.RevokedAt == nil)
		assert.Check(t, grant.GrantedByUserID != nil)
	})

	th.CleanupOrganizationDataWithContext(ownerCtx, t)
}
