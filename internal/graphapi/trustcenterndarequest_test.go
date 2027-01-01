package graphapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"github.com/99designs/gqlgen/graphql"
	"github.com/brianvoe/gofakeit/v7"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"

	"github.com/theopenlane/core/v2/internal/ent/historygenerated/trustcenterndarequesthistory"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
)

func TestQueryTrustCenterNDARequest(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate(), th.WithAllUserTypes())
	trustCenter := tcOrg.TrustCenter

	ndaRequest, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         gofakeit.Email(),
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	testCases := []struct {
		name     string
		queryID  string
		client   *testclient.TestClient
		ctx      context.Context
		errorMsg string
	}{
		{
			name:    "happy path",
			queryID: ndaRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID,
			client:  suite.Client.API,
			ctx:     tcOrg.Admin.UserCtx,
		},
		{
			name:    "happy path, view only user",
			queryID: ndaRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID,
			client:  suite.Client.API,
			ctx:     tcOrg.Member.UserCtx,
		},
		{
			name:     "not found, different org",
			queryID:  ndaRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID,
			client:   suite.Client.API,
			ctx:      th.SharedTestUser2.UserCtx,
			errorMsg: th.NotFoundErrorMsg,
		},
		{
			name:     "not found, invalid id",
			queryID:  ulids.New().String(),
			client:   suite.Client.API,
			ctx:      tcOrg.SuperAdmin.UserCtx,
			errorMsg: th.NotFoundErrorMsg,
		},
	}

	for _, tc := range testCases {
		t.Run("Get "+tc.name, func(t *testing.T) {
			resp, err := tc.client.GetTrustCenterNDARequestByID(tc.ctx, tc.queryID)
			if tc.errorMsg != "" {
				assert.ErrorContains(t, err, tc.errorMsg)
				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			assert.Equal(t, tc.queryID, resp.TrustCenterNDARequest.ID)
		})
	}

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestQueryTrustCenterNDARequests(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	_, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         gofakeit.Email(),
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	_, err = suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         gofakeit.Email(),
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	testCases := []struct {
		name        string
		client      *testclient.TestClient
		ctx         context.Context
		expectCount int
	}{
		{
			name:        "happy path",
			client:      suite.Client.API,
			ctx:         tcOrg.Admin.UserCtx,
			expectCount: 2,
		},
		{
			name:        "happy path, view only user",
			client:      suite.Client.API,
			ctx:         tcOrg.Member.UserCtx,
			expectCount: 2,
		},
		{
			name:        "different org, no results",
			client:      suite.Client.API,
			ctx:         th.SharedTestUser2.UserCtx,
			expectCount: 0,
		},
	}

	for _, tc := range testCases {
		t.Run("List "+tc.name, func(t *testing.T) {
			resp, err := tc.client.GetAllTrustCenterNDARequests(tc.ctx, nil, nil, nil, nil, nil)
			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			assert.Equal(t, tc.expectCount, len(resp.TrustCenterNdaRequests.Edges))
		})
	}

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestQueryTrustCenterNDARequestHistory(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())

	t.Cleanup(func() {
		th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
	})

	ndaRequest, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         gofakeit.Email(),
		TrustCenterID: &tcOrg.TrustCenter.ID,
	})
	assert.NilError(t, err)

	th.CheckHistoryOrgAccess(t, *tcOrg.Owner, func(ctx context.Context) (bool, error) {
		return suite.Client.DB.HistoryClient.TrustCenterNDARequestHistory.Query().Where(trustcenterndarequesthistory.Ref(ndaRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID)).Exist(ctx)
	})
}

func TestMutationCreateTrustCenterNDARequestDuplicateEmail(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	email := gofakeit.Email()

	originalRequest, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         email,
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	t.Run("duplicate email returns existing request with REQUESTED status", func(t *testing.T) {
		resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         email,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)
		assert.Equal(t, originalRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID, resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID)
	})

	t.Run("duplicate email returns existing request with NEEDS_APPROVAL status", func(t *testing.T) {
		_, err := suite.Client.API.UpdateTrustCenterNDARequest(tcOrg.Owner.UserCtx, originalRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID, testclient.UpdateTrustCenterNDARequestInput{
			Status: new(enums.TrustCenterNDARequestStatusNeedsApproval),
		})
		assert.NilError(t, err)

		resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         email,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)
		assert.Equal(t, originalRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID, resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID)
	})

	t.Run("duplicate email returns existing request with APPROVED status", func(t *testing.T) {
		_, err := suite.Client.API.UpdateTrustCenterNDARequest(tcOrg.Owner.UserCtx, originalRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID, testclient.UpdateTrustCenterNDARequestInput{
			Status: new(enums.TrustCenterNDARequestStatusApproved),
		})
		assert.NilError(t, err)

		resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         email,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)
		assert.Equal(t, originalRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID, resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID)
	})

	t.Run("different email creates new request", func(t *testing.T) {
		resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         gofakeit.Email(),
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)
		assert.Assert(t, originalRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID != resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID)
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestMutationDeleteTrustCenterNDARequest(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate(), th.WithAllUserTypes())
	trustCenter := tcOrg.TrustCenter

	ndaRequest1, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         gofakeit.Email(),
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	ndaRequest2, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         gofakeit.Email(),
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	_, err = suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         gofakeit.Email(),
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	testCases := []struct {
		name        string
		idToDelete  string
		client      *testclient.TestClient
		ctx         context.Context
		expectedErr string
	}{
		{
			name:        "member cannot delete",
			idToDelete:  ndaRequest1.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID,
			client:      suite.Client.API,
			ctx:         tcOrg.Member.UserCtx,
			expectedErr: th.NotAuthorizedErrorMsg,
		},
		{
			name:        "different org cannot delete",
			idToDelete:  ndaRequest1.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID,
			client:      suite.Client.API,
			ctx:         th.SharedTestUser2.UserCtx,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:       "admin can delete",
			idToDelete: ndaRequest1.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID,
			client:     suite.Client.API,
			ctx:        tcOrg.Admin.UserCtx,
		},
		{
			name:       "super admin can delete",
			idToDelete: ndaRequest2.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID,
			client:     suite.Client.API,
			ctx:        tcOrg.SuperAdmin.UserCtx,
		},
		{
			name:        "already deleted, not found",
			idToDelete:  ndaRequest1.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID,
			client:      suite.Client.API,
			ctx:         tcOrg.Owner.UserCtx,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:        "invalid id, not found",
			idToDelete:  ulids.New().String(),
			client:      suite.Client.API,
			ctx:         tcOrg.Owner.UserCtx,
			expectedErr: th.NotFoundErrorMsg,
		},
	}

	for _, tc := range testCases {
		t.Run("Delete "+tc.name, func(t *testing.T) {
			resp, err := tc.client.DeleteTrustCenterNDARequest(tc.ctx, tc.idToDelete)
			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)
				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			assert.Equal(t, tc.idToDelete, resp.DeleteTrustCenterNDARequest.DeletedID)
		})
	}

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestMutationRevokeNDARequestsRemovesDocAccess(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	protectedDoc := (&th.TrustCenterDocBuilder{
		Client:        suite.Client,
		TrustCenterID: trustCenter.ID,
		Visibility:    enums.TrustCenterDocumentVisibilityProtected,
	}).MustNew(tcOrg.Owner.UserCtx, t)

	// create two NDA requests
	ndaReq1, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         gofakeit.Email(),
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	ndaReq2, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         gofakeit.Email(),
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	ndaReqIDs := []string{
		ndaReq1.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID,
		ndaReq2.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID,
	}

	// simulate signed NDA access by creating anonymous contexts with subject IDs
	// matching the trust center JWT subject format: AnonTrustCenterJWTPrefix + ndaRequestID
	anonCtxs := make([]context.Context, 0, len(ndaReqIDs))

	for _, id := range ndaReqIDs {
		subjectID := fmt.Sprintf("%s%s", authmanager.AnonTrustCenterJWTPrefix, id)

		anonCaller := auth.NewTrustCenterCaller(trustCenter.OwnerID, subjectID, "Anonymous User", "")
		anonCtx := th.NewAnonTrustCenterCtxFromCaller(anonCaller, trustCenter.ID)

		anonCtxs = append(anonCtxs, anonCtx)

		tuple := fgax.GetTupleKey(fgax.TupleRequest{
			SubjectID:   subjectID,
			SubjectType: "user",
			ObjectID:    trustCenter.ID,
			ObjectType:  "trust_center",
			Relation:    "nda_signed",
		})

		_, err := suite.Client.DB.Authz.WriteTupleKeys(tcOrg.Owner.UserCtx, []fgax.TupleKey{tuple}, nil)
		assert.NilError(t, err)
	}

	// verify both anon users CAN see protected doc file details
	for _, ctx := range anonCtxs {
		resp, err := suite.Client.API.GetTrustCenterDocByID(ctx, protectedDoc.ID)
		assert.NilError(t, err)
		assert.Assert(t, resp.TrustCenterDoc.OriginalFile != nil, "anon user should see file details before revocation")
	}

	// now we are revoking the NDA requests
	revokeResp, err := suite.Client.API.DeleteBulkTrustCenterNDARequest(tcOrg.Owner.UserCtx, ndaReqIDs)
	assert.NilError(t, err)
	assert.Equal(t, len(ndaReqIDs), len(revokeResp.DeleteBulkTrustCenterNDARequest.DeletedIDs))

	// anon users should not be able to see the file after we revoked their access
	for _, anonCtx := range anonCtxs {
		resp, err := suite.Client.API.GetTrustCenterDocByID(anonCtx, protectedDoc.ID)
		assert.NilError(t, err)
		assert.Assert(t, resp.TrustCenterDoc.OriginalFile == nil, "anon user should NOT see file details after revocation")
	}

	// verify the NDA requests are actually deleted
	for _, id := range ndaReqIDs {
		_, err = suite.Client.API.GetTrustCenterNDARequestByID(tcOrg.Owner.UserCtx, id)
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	}

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestMutationBulkDeleteTrustCenterNDARequest(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	count := 5
	// members cannot bulk delete anymore
	expectedDeletedItems := 0

	ids := make([]string, 0, count)
	for range count {
		resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         gofakeit.Email(),
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)

		ids = append(ids, resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID)
	}

	resp, err := suite.Client.API.DeleteBulkTrustCenterNDARequest(tcOrg.Member.UserCtx, ids)
	assert.NilError(t, err)
	assert.Equal(t, expectedDeletedItems, len(resp.DeleteBulkTrustCenterNDARequest.DeletedIDs))

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestMutationCreateTrustCenterNDARequestRecordSigned(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	protectedDoc := (&th.TrustCenterDocBuilder{
		Client:        suite.Client,
		TrustCenterID: trustCenter.ID,
		Visibility:    enums.TrustCenterDocumentVisibilityProtected,
	}).MustNew(tcOrg.Owner.UserCtx, t)

	t.Run("recorded signed request grants document access", func(t *testing.T) {
		resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         gofakeit.Email(),
			TrustCenterID: &trustCenter.ID,
			Status:        new(enums.TrustCenterNDARequestStatusSigned),
		})
		assert.NilError(t, err)

		request := resp.CreateTrustCenterNDARequest.TrustCenterNDARequest
		assert.Assert(t, request.Status != nil)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusSigned, *request.Status))
		assert.Check(t, request.SignedAt != nil)

		// the signed request produced an access grant, the grant is what gives access
		signed, err := suite.Client.DB.TrustCenterNDARequest.Get(th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB), request.ID)
		assert.NilError(t, err)
		assert.Assert(t, signed.AccessGrantID != nil)

		anonCtx := th.CreateAccessGrantContext(trustCenter.ID, trustCenter.OwnerID, *signed.AccessGrantID)

		docResp, err := suite.Client.API.GetTrustCenterDocByID(anonCtx, protectedDoc.ID)
		assert.NilError(t, err)
		assert.Check(t, docResp.TrustCenterDoc.OriginalFile != nil)
	})

	t.Run("explicit signed timestamp is preserved", func(t *testing.T) {
		signedAt, err := models.ToDateTime("2024-01-15T10:30:00Z")
		assert.NilError(t, err)

		resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         gofakeit.Email(),
			TrustCenterID: &trustCenter.ID,
			Status:        new(enums.TrustCenterNDARequestStatusSigned),
			SignedAt:      signedAt,
		})
		assert.NilError(t, err)

		request := resp.CreateTrustCenterNDARequest.TrustCenterNDARequest
		assert.Assert(t, request.SignedAt != nil)
		assert.Check(t, time.Time(*request.SignedAt).Equal(time.Time(*signedAt)))
	})

	t.Run("recording signed upgrades an existing request", func(t *testing.T) {
		email := gofakeit.Email()

		existing, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         email,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)

		resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         email,
			TrustCenterID: &trustCenter.ID,
			Status:        new(enums.TrustCenterNDARequestStatusSigned),
		})
		assert.NilError(t, err)

		request := resp.CreateTrustCenterNDARequest.TrustCenterNDARequest
		assert.Check(t, is.Equal(existing.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID, request.ID))
		assert.Assert(t, request.Status != nil)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusSigned, *request.Status))

		// the signed request produced an access grant, the grant is what gives access
		signed, err := suite.Client.DB.TrustCenterNDARequest.Get(th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB), request.ID)
		assert.NilError(t, err)
		assert.Assert(t, signed.AccessGrantID != nil)

		anonCtx := th.CreateAccessGrantContext(trustCenter.ID, trustCenter.OwnerID, *signed.AccessGrantID)

		docResp, err := suite.Client.API.GetTrustCenterDocByID(anonCtx, protectedDoc.ID)
		assert.NilError(t, err)
		assert.Check(t, docResp.TrustCenterDoc.OriginalFile != nil)
	})

	anonStatuses := []enums.TrustCenterNDARequestStatus{
		enums.TrustCenterNDARequestStatusRequested,
		enums.TrustCenterNDARequestStatusSigned,
		enums.TrustCenterNDARequestStatusApproved,
		enums.TrustCenterNDARequestStatusNeedsApproval,
		enums.TrustCenterNDARequestStatusDeclined,
	}

	for _, status := range anonStatuses {
		t.Run("anonymous caller cannot set status "+status.String(), func(t *testing.T) {
			anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, gofakeit.Email())

			_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, testclient.CreateTrustCenterNDARequestInput{
				CompanyName:   new("Test Company"),
				FirstName:     gofakeit.FirstName(),
				LastName:      gofakeit.LastName(),
				Email:         gofakeit.Email(),
				TrustCenterID: &trustCenter.ID,
				Status:        new(status),
			})
			assert.ErrorContains(t, err, "not authorized")
		})
	}

	t.Run("anonymous caller gets the default requested status", func(t *testing.T) {
		anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, gofakeit.Email())

		resp, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, testclient.CreateTrustCenterNDARequestInput{
			CompanyName:   new("Test Company"),
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         gofakeit.Email(),
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)

		request := resp.CreateTrustCenterNDARequest.TrustCenterNDARequest
		assert.Assert(t, request.Status != nil)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusRequested, *request.Status))
	})

	t.Run("anonymous caller without a trust center key cannot submit", func(t *testing.T) {
		_, caller := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, gofakeit.Email())
		keylessCtx := th.NewAnonTrustCenterCtxFromCaller(caller, "")

		_, err := suite.Client.API.CreateTrustCenterNDARequest(keylessCtx, testclient.CreateTrustCenterNDARequestInput{
			CompanyName:   new("Test Company"),
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         gofakeit.Email(),
			TrustCenterID: &trustCenter.ID,
		})
		assert.Assert(t, err != nil)
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestMutationBulkTrustcenterNDARequest(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())

	trustCenter := tcOrg.TrustCenter

	createApprovedRequestFn := func(t *testing.T, email string) string {
		t.Helper()

		resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         email,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)

		id := resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID
		_, err = suite.Client.API.UpdateTrustCenterNDARequest(tcOrg.Owner.UserCtx, id, testclient.UpdateTrustCenterNDARequestInput{
			Status: new(enums.TrustCenterNDARequestStatusApproved),
		})
		assert.NilError(t, err)

		return id
	}

	t.Run("CSV marks an already approved request as signed and creates the next signer", func(t *testing.T) {
		email := gofakeit.Email()

		id := createApprovedRequestFn(t, email)
		newEmail := gofakeit.Email()

		data := fmt.Sprintf("FirstName,LastName,Email,TrustCenterID,Status\nJane,Doe,%s,%s,SIGNED\nJohn,Doe,%s,%s,SIGNED\n",
			email, trustCenter.ID, newEmail, trustCenter.ID)

		resp, err := suite.Client.API.CreateBulkCSVTrustCenterNDARequest(tcOrg.Owner.UserCtx, graphql.Upload{
			File:        strings.NewReader(data),
			Filename:    "signed.csv",
			Size:        int64(len(data)),
			ContentType: "text/csv",
		})
		assert.NilError(t, err)

		requests := resp.CreateBulkCSVTrustCenterNDARequest.TrustCenterNDARequests
		assert.Assert(t, is.Len(requests, 2))
		assert.Check(t, is.Equal(id, requests[0].ID))
		assert.Check(t, is.Equal(newEmail, requests[1].Email))

		for _, request := range requests {
			result, err := suite.Client.API.GetTrustCenterNDARequestByID(tcOrg.Owner.UserCtx, request.ID)
			assert.NilError(t, err)

			assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusSigned, *result.TrustCenterNDARequest.Status))
			assert.Check(t, result.TrustCenterNDARequest.SignedAt != nil)
			assert.Check(t, result.TrustCenterNDARequest.AccessGrantID != nil)
		}
	})

	t.Run("bulk create with an existing approved request", func(t *testing.T) {
		email := gofakeit.Email()
		id := createApprovedRequestFn(t, email)

		resp, err := suite.Client.API.CreateBulkTrustCenterNDARequest(tcOrg.Owner.UserCtx, []*testclient.CreateTrustCenterNDARequestInput{
			{
				FirstName:     gofakeit.FirstName(),
				LastName:      gofakeit.LastName(),
				Email:         email,
				TrustCenterID: &trustCenter.ID,
				Status:        new(enums.TrustCenterNDARequestStatusSigned),
			},
		})
		assert.NilError(t, err)

		requests := resp.CreateBulkTrustCenterNDARequest.TrustCenterNDARequests
		assert.Assert(t, is.Len(requests, 1))
		assert.Check(t, is.Equal(id, requests[0].ID))
		assert.Assert(t, requests[0].Status != nil)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusSigned, *requests[0].Status))
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

// TestAccessRequestAgreementTemplate covers when a request needs the trust center to hold an agreement to sign
func TestAccessRequestAgreementTemplate(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter
	dbCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)

	newDoc := func(agreementRequired bool) string {
		doc := (&th.TrustCenterDocBuilder{Client: suite.Client, TrustCenterID: trustCenter.ID, Visibility: enums.TrustCenterDocumentVisibilityProtected}).MustNew(tcOrg.Owner.UserCtx, t)

		assert.NilError(t, suite.Client.DB.TrustCenterDoc.UpdateOneID(doc.ID).SetAgreementRequired(agreementRequired).Exec(dbCtx))

		return doc.ID
	}

	request := func(docID string) error {
		email := gofakeit.Email()
		anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, email)

		_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, testclient.CreateTrustCenterNDARequestInput{
			CompanyName:       new("Test Company"),
			FirstName:         gofakeit.FirstName(),
			LastName:          gofakeit.LastName(),
			Email:             email,
			TrustCenterID:     &trustCenter.ID,
			AccessLevel:       new(enums.TrustCenterNDARequestAccessLevelLimited),
			TrustCenterDocIDs: []string{docID},
		})

		return err
	}

	noAgreementDoc, agreementDoc := newDoc(false), newDoc(true)

	t.Run("a document that needs no agreement is requested without a template", func(t *testing.T) {
		assert.NilError(t, request(noAgreementDoc))
	})

	t.Run("a document that needs an agreement is not", func(t *testing.T) {
		assert.ErrorContains(t, request(agreementDoc), hooks.ErrNDATemplateRequired.Error())
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}
