package graphapi_test

import (
	"context"
	"testing"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"github.com/99designs/gqlgen/graphql"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	"github.com/theopenlane/core/v2/pkg/objects/storage"
)

func TestCreateTrustCenterNDA(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter

	testCases := []struct {
		name     string
		ctx      context.Context
		input    testclient.CreateTrustCenterNDAInput
		errorMsg string
		uploads  []string
	}{
		{
			name: "happy path",
			ctx:  tcOrg.Admin.UserCtx,
			input: testclient.CreateTrustCenterNDAInput{
				TrustCenterID: trustCenter.ID,
			},
			uploads: []string{th.PdfFilePath},
		},
		{
			name: "missing upload",
			ctx:  tcOrg.Owner.UserCtx,
			input: testclient.CreateTrustCenterNDAInput{
				TrustCenterID: trustCenter.ID,
			},
			errorMsg: "one NDA file is required",
		},
		{
			name: "Other user cannot create NDA",
			ctx:  th.SharedTestUser2.UserCtx,
			input: testclient.CreateTrustCenterNDAInput{
				TrustCenterID: trustCenter.ID,
			},
			uploads:  []string{th.PdfFilePath},
			errorMsg: th.NotFoundErrorMsg,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			uploads := []*graphql.Upload{}
			expectUploads := []graphql.Upload{}
			for _, file := range tc.uploads {
				uploadFile, err := storage.NewUploadFile(file)
				assert.NilError(t, err)
				up := graphql.Upload{
					File:        uploadFile.RawFile,
					Filename:    uploadFile.OriginalName,
					Size:        uploadFile.Size,
					ContentType: uploadFile.ContentType,
				}

				expectUploads = append(expectUploads, up)
				uploads = append(uploads, &up)
			}
			if len(uploads) > 0 {
				th.ExpectUpload(t, suite.Client.MockProvider, expectUploads)
			}

			if tc.errorMsg != "" {
				th.ExpectDelete(t, suite.Client.MockProvider, expectUploads)
			}

			resp, err := suite.Client.API.CreateTrustCenterNda(tc.ctx, tc.input, uploads)

			if tc.errorMsg != "" {
				assert.ErrorContains(t, err, tc.errorMsg)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			(&th.Cleanup[*generated.TemplateDeleteOne]{Client: suite.Client.DB.Template, ID: resp.CreateTrustCenterNda.Template.ID}).MustDelete(tc.ctx, t)
		})
	}

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestAnonymousUserCanQueryTrustCenterNDA(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter

	tcOrg2 := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter2 := tcOrg2.TrustCenter

	input := testclient.CreateTrustCenterNDAInput{
		TrustCenterID: trustCenter.ID,
	}

	uploadFiles := []string{th.PdfFilePath}
	uploads := []*graphql.Upload{}
	expectUploads := []graphql.Upload{}

	for _, file := range uploadFiles {
		up := th.UploadFile(t, file)
		expectUploads = append(expectUploads, *up)
		uploads = append(uploads, up)
	}

	if len(uploads) > 0 {
		th.ExpectUpload(t, suite.Client.MockProvider, expectUploads)
	}

	resp, err := suite.Client.API.CreateTrustCenterNda(tcOrg.Owner.UserCtx, input, uploads)

	assert.NilError(t, err)
	assert.Assert(t, resp != nil)

	// check we can't create a second NDA
	// expect an upload and a delete since the upload will be rolled back on error
	th.ExpectUpload(t, suite.Client.MockProvider, expectUploads)
	th.ExpectDelete(t, suite.Client.MockProvider, expectUploads)
	_, err = suite.Client.API.CreateTrustCenterNda(tcOrg.Owner.UserCtx, input, uploads)
	assert.ErrorContains(t, err, "template already exists")

	// check an anonymous user for this trust center can query the NDA
	queryResp, err := suite.Client.API.GetAllTemplates(th.CreateAnonymousTrustCenterContext(trustCenter.ID, tcOrg.OrganizationID))
	assert.NilError(t, err)
	assert.Assert(t, queryResp != nil)
	assert.Check(t, len(queryResp.Templates.Edges) == 1)
	assert.Check(t, queryResp.Templates.Edges[0].Node.ID == resp.CreateTrustCenterNda.Template.ID)

	// ... and that an anonymous user for a different trust center cannot query the NDA
	queryResp2, err := suite.Client.API.GetAllTemplates(th.CreateAnonymousTrustCenterContext(trustCenter2.ID, tcOrg2.OrganizationID))

	assert.NilError(t, err)
	assert.Assert(t, queryResp2 != nil)
	assert.Check(t, len(queryResp2.Templates.Edges) == 0)

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(tcOrg2.Owner.UserCtx, t)
}

func TestSubmitTrustCenterNDAResponse(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter

	tcOrg2 := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter2 := tcOrg2.TrustCenter

	up := th.UploadFile(t, th.PdfFilePath)
	pdfHash := th.GetMD5Hash(t, th.PdfFilePath)

	// the happy path triggers attestNDADocument which uploads the attested PDF
	th.ExpectAttestedUpload(t, suite.Client.MockProvider)

	trustCenterNDA, err := suite.Client.API.CreateTrustCenterNda(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDAInput{
		TrustCenterID: trustCenter.ID,
	}, []*graphql.Upload{up})

	assert.NilError(t, err)
	assert.Assert(t, trustCenterNDA != nil)

	signerEmail := "test@example.com"

	requesterCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, signerEmail)
	anonCtx2, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter2.ID, trustCenter2.OwnerID, "testother@example.com")

	_, err = suite.Client.API.CreateTrustCenterNDARequest(requesterCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     "Test",
		LastName:      "User",
		CompanyName:   new("Test Company"),
		Email:         signerEmail,
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	// the signing link is minted for the request id, not the browsing session that made the request
	requestID := th.NDARequestID(tcOrg.Owner.UserCtx, t, trustCenter.ID, signerEmail)
	anonCtx, signer := th.CreateAnonymousTrustCenterContextForSubject(trustCenter.ID, trustCenter.OwnerID, requestID, signerEmail)
	anonUserID := signer.SubjectID

	// a link for another request and a credential for an access grant both carry the signer's email
	otherLinkCtx, otherLink := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, signerEmail)
	grantCredential := auth.NewTrustCenterCaller(trustCenter.OwnerID, hooks.AccessGrantSubject(ulids.New().String()), "Anonymous User", signerEmail)
	grantCtx := th.NewAnonTrustCenterCtxFromCaller(grantCredential, trustCenter.ID)

	// signedResponse is a complete response that only differs by the identity that signs it
	signedResponse := func(subjectID string) map[string]any {
		return map[string]any{
			"signatory_info": map[string]any{
				"email": signerEmail,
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
				"user_id":    subjectID,
			},
			"pdf_file_id":     trustCenterNDA.CreateTrustCenterNda.Template.Files.Edges[0].Node.ID,
			"trust_center_id": trustCenter.ID,
		}
	}

	testCases := []struct {
		name     string
		ctx      context.Context
		input    testclient.SubmitTrustCenterNDAResponseInput
		errorMsg string
	}{
		{
			name: "Does not conform to format",
			ctx:  anonCtx,
			input: testclient.SubmitTrustCenterNDAResponseInput{
				TemplateID: trustCenterNDA.CreateTrustCenterNda.Template.ID,
				Response: map[string]any{
					"signatory_info": map[string]any{
						"email": "test@example.com",
					},
				},
			},
			errorMsg: "validation failed:",
		},
		{
			name: "authed to wrong trust center",
			ctx:  anonCtx2,
			input: testclient.SubmitTrustCenterNDAResponseInput{
				TemplateID: trustCenterNDA.CreateTrustCenterNda.Template.ID,
				Response: map[string]any{
					"signatory_info": map[string]any{
						"email": "test@example.com",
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
					"pdf_file_id":     trustCenterNDA.CreateTrustCenterNda.Template.Files.Edges[0].Node.ID,
					"trust_center_id": trustCenter.ID,
				},
			},
			errorMsg: th.NotFoundErrorMsg,
		},
		{
			name: "wrong trust center ID",
			ctx:  anonCtx,
			input: testclient.SubmitTrustCenterNDAResponseInput{
				TemplateID: trustCenterNDA.CreateTrustCenterNda.Template.ID,
				Response: map[string]any{
					"signatory_info": map[string]any{
						"email": "test@example.com",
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
					"pdf_file_id":     trustCenterNDA.CreateTrustCenterNda.Template.Files.Edges[0].Node.ID,
					"trust_center_id": "test123",
				},
			},
			errorMsg: "NDA submission does not match authenticated user",
		},
		{
			name: "email mismatch",
			ctx:  anonCtx,
			input: testclient.SubmitTrustCenterNDAResponseInput{
				TemplateID: trustCenterNDA.CreateTrustCenterNda.Template.ID,
				Response: map[string]any{
					"signatory_info": map[string]any{
						"email": "wrongemail@yahoo.com",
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
					"pdf_file_id":     trustCenterNDA.CreateTrustCenterNda.Template.Files.Edges[0].Node.ID,
					"trust_center_id": trustCenter.ID,
				},
			},
			errorMsg: "NDA submission does not match authenticated user",
		},
		{
			name: "wrong user ID",
			ctx:  anonCtx,
			input: testclient.SubmitTrustCenterNDAResponseInput{
				TemplateID: trustCenterNDA.CreateTrustCenterNda.Template.ID,
				Response: map[string]any{
					"signatory_info": map[string]any{
						"email": "test@example.com",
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
						"user_id":    "abc123",
					},
					"pdf_file_id":     trustCenterNDA.CreateTrustCenterNda.Template.Files.Edges[0].Node.ID,
					"trust_center_id": trustCenter.ID,
				},
			},
			errorMsg: "NDA submission does not match authenticated user",
		},
		{
			name: "invalid pdf file ID",
			ctx:  anonCtx,
			input: testclient.SubmitTrustCenterNDAResponseInput{
				TemplateID: trustCenterNDA.CreateTrustCenterNda.Template.ID,
				Response: map[string]any{
					"signatory_info": map[string]any{
						"email": "test@example.com",
					},
					"acknowledgment": map[string]any{
						"acknowledged": true,
						"fullName":     "Jane Doe",
						"signature":    "data:image/svg+xml;charset=utf-8",
						"signedAt":     "2026-11-16T14:30:00Z",
					},
					"signature_metadata": map[string]any{
						"ip_address": "192.168.1.100",
						"timestamp":  "2026-06-29T19:37:59.988Z",
						"pdf_hash":   pdfHash,
						"user_id":    anonUserID,
					},
					"pdf_file_id":     "non-existent-id",
					"trust_center_id": trustCenter.ID,
				},
			},
			errorMsg: "NDA PDF file does not match the template",
		},
		{
			name: "invalid pdf hash",
			ctx:  anonCtx,
			input: testclient.SubmitTrustCenterNDAResponseInput{
				TemplateID: trustCenterNDA.CreateTrustCenterNda.Template.ID,
				Response: map[string]any{
					"signatory_info": map[string]any{
						"email": "test@example.com",
					},
					"acknowledgment": map[string]any{
						"acknowledged": true,
						"fullName":     "Jane Doe",
						"signature":    "data:image/svg+xml;charset=utf-8",
						"signedAt":     "2026-11-16T14:30:00Z",
					},
					"signature_metadata": map[string]any{
						"ip_address": "192.168.1.100",
						"timestamp":  "2026-06-29T20:37:59.988Z",
						"pdf_hash":   "invalid hash",
						"user_id":    anonUserID,
					},
					"pdf_file_id":     trustCenterNDA.CreateTrustCenterNda.Template.Files.Edges[0].Node.ID,
					"trust_center_id": trustCenter.ID,
				},
			},
			errorMsg: "NDA PDF hash does not match template",
		},
		{
			name: "a signing link for another request cannot sign",
			ctx:  otherLinkCtx,
			input: testclient.SubmitTrustCenterNDAResponseInput{
				TemplateID: trustCenterNDA.CreateTrustCenterNda.Template.ID,
				Response:   signedResponse(otherLink.SubjectID),
			},
			errorMsg: hooks.ErrNDASigningLinkRequired.Error(),
		},
		{
			name: "an access grant credential cannot sign",
			ctx:  grantCtx,
			input: testclient.SubmitTrustCenterNDAResponseInput{
				TemplateID: trustCenterNDA.CreateTrustCenterNda.Template.ID,
				Response:   signedResponse(grantCredential.SubjectID),
			},
			errorMsg: hooks.ErrNDASigningLinkRequired.Error(),
		},
		{
			name: "happy path",
			ctx:  anonCtx,
			input: testclient.SubmitTrustCenterNDAResponseInput{
				TemplateID: trustCenterNDA.CreateTrustCenterNda.Template.ID,
				Response: map[string]any{
					"signatory_info": map[string]any{
						"email": "test@example.com",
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
					"pdf_file_id":     trustCenterNDA.CreateTrustCenterNda.Template.Files.Edges[0].Node.ID,
					"trust_center_id": trustCenter.ID,
				},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := suite.Client.API.SubmitTrustCenterNDAResponse(tc.ctx, tc.input)

			if tc.errorMsg != "" {
				assert.ErrorContains(t, err, tc.errorMsg)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			(&th.Cleanup[*generated.DocumentDataDeleteOne]{Client: suite.Client.DB.DocumentData, ID: resp.SubmitTrustCenterNDAResponse.DocumentData.ID}).MustDelete(tcOrg.Owner.UserCtx, t)
		})
	}

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(tcOrg2.Owner.UserCtx, t)
}

func TestUpdateTrustCenterNDA(t *testing.T) {
	t.Parallel()
	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter

	up1 := th.UploadFile(t, th.PdfFilePath)
	th.ExpectUpload(t, suite.Client.MockProvider, []graphql.Upload{*up1})

	createResp, err := suite.Client.API.CreateTrustCenterNda(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDAInput{
		TrustCenterID: trustCenter.ID,
	}, []*graphql.Upload{up1})

	assert.NilError(t, err)
	assert.Assert(t, createResp != nil)
	assert.Check(t, len(createResp.CreateTrustCenterNda.Template.Files.Edges) == 1)

	fileID := createResp.CreateTrustCenterNda.Template.Files.Edges[0].Node.ID

	secondUpload := th.UploadFile(t, th.LogoFilePath)
	th.ExpectUpload(t, suite.Client.MockProvider, []graphql.Upload{*secondUpload})

	updateResp, err := suite.Client.API.UpdateTrustCenterNda(tcOrg.Owner.UserCtx, trustCenter.ID, []*graphql.Upload{secondUpload})

	assert.NilError(t, err)
	assert.Assert(t, updateResp != nil)

	assert.Check(t, len(updateResp.UpdateTrustCenterNda.Template.Files.Edges) == 1)

	newFileID := updateResp.UpdateTrustCenterNda.Template.Files.Edges[0].Node.ID
	assert.Check(t, newFileID != fileID)

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}
