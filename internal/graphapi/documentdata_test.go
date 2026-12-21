package graphapi_test

import (
	"context"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
)

func TestMutationDocumentData_Permissions(t *testing.T) {
	t.Parallel()

	org := suite.SeedFreshOrgUsers(t)
	t.Cleanup(func() {
		th.CleanupOrganizationDataWithContext(org.Owner.UserCtx, t)
	})

	template := (&th.TemplateBuilder{
		Client: suite.Client,
	}).MustNew(org.Owner.UserCtx, t)
	documentEditor := suite.OrgMemberWithFunctionalRoles(t, *org.Owner, "can_edit_document_data")
	templateEditor := suite.OrgMemberWithFunctionalRoles(t, *org.Owner, "can_edit_template")
	both := suite.OrgMemberWithFunctionalRoles(t, *org.Owner, "can_edit_template", "can_edit_document_data")

	input := testclient.CreateDocumentDataInput{
		TemplateID: &template.ID,
		OwnerID:    &org.Owner.OrganizationID,
		Data: map[string]any{
			"answer": "ok",
		},
	}

	testCases := []struct {
		name        string
		ctx         context.Context
		expectedErr string
	}{
		{
			name: "organization owner can create document data",
			ctx:  org.Owner.UserCtx,
		},
		{
			name: "organization super admin can create document data",
			ctx:  org.SuperAdmin.UserCtx,
		},
		{
			name: "organization admin can create document data",
			ctx:  org.Admin.UserCtx,
		},
		{
			name:        "member without edit permissions cannot create document data",
			ctx:         org.Member.UserCtx,
			expectedErr: th.NotAuthorizedErrorMsg,
		},
		{
			name:        "member with only document data edit permission cannot create document data",
			ctx:         documentEditor.UserCtx,
			expectedErr: th.NotAuthorizedErrorMsg,
		},
		{
			name: "member with only template edit permission can create document data",
			ctx:  templateEditor.UserCtx,
		},
		{
			name: "member with both template and document data edit permissions can create document data",
			ctx:  both.UserCtx,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := suite.Client.API.GetTemplateByID(tc.ctx, template.ID)
			assert.NilError(t, err)

			resp, err := suite.Client.API.CreateDocumentData(tc.ctx, input)
			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)
				return
			}

			assert.NilError(t, err)

			result, err := suite.Client.API.GetDocumentDataByID(org.Owner.UserCtx, resp.CreateDocumentData.DocumentData.ID)
			assert.NilError(t, err)
			assert.Check(t, is.DeepEqual(result.DocumentData.TemplateID, input.TemplateID))
			assert.Check(t, is.DeepEqual(result.DocumentData.OwnerID, input.OwnerID))
			assert.Check(t, is.DeepEqual(result.DocumentData.Data, input.Data))
		})
	}
}

func TestDocumentDataAnonymousTrustCenterAccess(t *testing.T) {
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	pdfHash := th.GetMD5Hash(t, th.PdfFilePath)

	// submitNDA requests access from a browsing session and signs with the link minted for the request
	submitNDA := func(email string) (context.Context, string) {
		requesterCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, email)

		_, err := suite.Client.API.CreateTrustCenterNDARequest(requesterCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     "Anon",
			LastName:      "User",
			CompanyName:   new("Test Company"),
			Email:         email,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)

		requestID := th.NDARequestID(tcOrg.Owner.UserCtx, t, trustCenter.ID, email)
		ctx, signer := th.CreateAnonymousTrustCenterContextForSubject(trustCenter.ID, trustCenter.OwnerID, requestID, email)
		anonUserID := signer.SubjectID

		th.ExpectAttestedUpload(t, suite.Client.MockProvider)

		resp, err := suite.Client.API.SubmitTrustCenterNDAResponse(ctx, testclient.SubmitTrustCenterNDAResponseInput{
			TemplateID: *tcOrg.NDATemplateID,
			Response: map[string]any{
				"signatory_info": map[string]any{
					"email": email,
				},
				"acknowledgment": map[string]any{
					"acknowledged": true,
					"fullName":     "Jane Doe",
					"signature":    "data:image/svg+xml;charset=utf-8",
					"signedAt":     "2026-11-16T14:30:00Z",
				},
				"signature_metadata": map[string]any{
					"ip_address": "192.168.1.100",
					"timestamp":  "2025-09-22T19:37:59.988Z",
					"pdf_hash":   pdfHash,
					"user_id":    anonUserID,
				},
				"pdf_file_id":     *tcOrg.NDAFileID,
				"trust_center_id": trustCenter.ID,
			},
		})
		assert.NilError(t, err)

		return ctx, resp.SubmitTrustCenterNDAResponse.DocumentData.ID
	}

	anonCtx1, docDataID1 := submitNDA("anon1@example.com")
	_, docDataID2 := submitNDA("anon2@example.com")

	testCases := []struct {
		name        string
		ctx         context.Context
		queryID     string
		expectedErr string
	}{
		{
			name:        "anon user cannot read their own document data",
			ctx:         anonCtx1,
			queryID:     docDataID1,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:        "anon user cannot read another user's document data",
			ctx:         anonCtx1,
			queryID:     docDataID2,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:    "org owner can read document data",
			ctx:     tcOrg.Owner.UserCtx,
			queryID: docDataID1,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := suite.Client.API.GetDocumentDataByID(tc.ctx, tc.queryID)
			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)
				return
			}

			assert.NilError(t, err)
			assert.Equal(t, tc.queryID, resp.DocumentData.ID)
		})
	}

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}
