//go:build test

package eventstest_test

import (
	"context"
	"testing"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"github.com/samber/lo"
	"github.com/theopenlane/newman"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"

	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
)

const signedNDAAttachmentName = "signed_nda_file.pdf"

func TestNDAAttestationListener(t *testing.T) {
	setup, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, hooks.NDAAutoApprovalListeners())
	assert.NilError(t, err)

	t.Cleanup(setup.Teardown)

	t.Run("signed nda stamps file on the signed request and emails the signer", func(t *testing.T) {
		tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
		trustCenter := tcOrg.TrustCenter

		_, err := suite.Client.API.UpdateTrustCenter(tcOrg.Owner.UserCtx, trustCenter.ID, testclient.UpdateTrustCenterInput{
			UpdateTrustCenterSetting: &testclient.UpdateTrustCenterSettingInput{
				EnableAutoApproval: new(true),
				// the domain of the signer receives no mail, an address that cannot be verified waits for a user otherwise
				AccessApprovalRules: &models.TrustCenterNDARequestSetting{
					UseDomainAllowlist:      true,
					DomainAllowlist:         []string{"listenerpin.io"},
					ManualApprovalOnFailure: true,
				},
			},
		})
		assert.NilError(t, err)

		internalCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)

		signerEmail := "nda-signer@listenerpin.io"
		bystanderEmail := "nda-bystander@listenerpin.io"

		protectedDoc := (&th.TrustCenterDocBuilder{
			Client:        suite.Client,
			TrustCenterID: trustCenter.ID,
			Visibility:    enums.TrustCenterDocumentVisibilityProtected,
		}).MustNew(tcOrg.Owner.UserCtx, t)

		signerCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, signerEmail)
		bystanderCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, bystanderEmail)

		_, err = suite.Client.API.CreateTrustCenterNDARequest(signerCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     "Signer",
			LastName:      "User",
			CompanyName:   new("Signer Co"),
			Email:         signerEmail,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)

		_, err = suite.Client.API.CreateTrustCenterNDARequest(bystanderCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     "Bystander",
			LastName:      "User",
			CompanyName:   new("Bystander Co"),
			Email:         bystanderEmail,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)

		waitForEvents()
		mockEmailSender().Reset()
		th.ExpectAttestedUpload(t, suite.Client.MockProvider)

		// the signing link is minted for the request id, not the browsing session that made the request
		signerCtx, signerCaller := th.CreateAnonymousTrustCenterContextForSubject(trustCenter.ID, trustCenter.OwnerID, th.NDARequestID(tcOrg.Owner.UserCtx, t, trustCenter.ID, signerEmail), signerEmail)

		resp, err := suite.Client.API.SubmitTrustCenterNDAResponse(signerCtx, testclient.SubmitTrustCenterNDAResponseInput{
			TemplateID: *tcOrg.NDATemplateID,
			Response: map[string]any{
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
					"pdf_hash":   th.GetMD5Hash(t, th.PdfFilePath),
					"user_id":    signerCaller.SubjectID,
				},
				"pdf_file_id":     *tcOrg.NDAFileID,
				"trust_center_id": trustCenter.ID,
			},
		})
		assert.NilError(t, err)

		docDataID := resp.SubmitTrustCenterNDAResponse.DocumentData.ID

		waitForEvents()

		signed, err := suite.Client.DB.TrustCenterNDARequest.Query().Where(
			trustcenterndarequest.EmailEqualFold(signerEmail),
			trustcenterndarequest.TrustCenterID(trustCenter.ID),
		).Only(internalCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusSigned, signed.Status))
		assert.Assert(t, signed.FileID != nil)
		assert.Check(t, is.Equal(*tcOrg.NDAFileID, *signed.FileID))

		// the signed request produced an access grant, the grant is what gives access
		assert.Assert(t, signed.AccessGrantID != nil)

		signedDocCtx := th.CreateAccessGrantContext(trustCenter.ID, trustCenter.OwnerID, *signed.AccessGrantID)

		signerDocResp, err := suite.Client.API.GetTrustCenterDocByID(signedDocCtx, protectedDoc.ID)
		assert.NilError(t, err)
		assert.Check(t, signerDocResp.TrustCenterDoc.OriginalFile != nil)

		bystander, err := suite.Client.DB.TrustCenterNDARequest.Query().Where(
			trustcenterndarequest.EmailEqualFold(bystanderEmail),
			trustcenterndarequest.TrustCenterID(trustCenter.ID),
		).Only(internalCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusRequested, bystander.Status))
		assert.Check(t, bystander.FileID == nil)

		docData, err := suite.Client.DB.DocumentData.Get(internalCtx, docDataID)
		assert.NilError(t, err)

		attestedHash, _ := docData.Data["attested_pdf_hash"].(string)
		assert.Check(t, attestedHash != "")

		fileCount, err := suite.Client.DB.DocumentData.QueryFiles(docData).Count(internalCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(1, fileCount))

		signedEmails := lo.Filter(mockEmailSender().Messages(), func(msg *newman.EmailMessage, _ int) bool {
			return lo.Contains(msg.To, signerEmail) &&
				len(msg.Attachments) == 1 &&
				msg.Attachments[0].Filename == signedNDAAttachmentName
		})
		assert.Assert(t, is.Len(signedEmails, 1))
		assert.Check(t, len(signedEmails[0].Attachments[0].Content) > 0)

		th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
	})

	t.Run("document data for a non-nda template is skipped", func(t *testing.T) {
		docUser := suite.UserBuilder(context.Background(), t)
		ctx := th.SetInternalContext(docUser.UserCtx, suite.Client.DB)

		tmpl := (&th.TemplateBuilder{Client: suite.Client}).MustNew(docUser.UserCtx, t)

		docData, err := suite.Client.DB.DocumentData.Create().
			SetTemplateID(tmpl.ID).
			SetOwnerID(docUser.OrganizationID).
			SetData(map[string]any{"question": "answer"}).
			Save(ctx)
		assert.NilError(t, err)

		waitForEvents()

		reloaded, err := suite.Client.DB.DocumentData.Get(ctx, docData.ID)
		assert.NilError(t, err)

		_, hasAttestedHash := reloaded.Data["attested_pdf_hash"]
		assert.Check(t, !hasAttestedHash)

		fileCount, err := suite.Client.DB.DocumentData.QueryFiles(reloaded).Count(ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(0, fileCount))

		th.CleanupOrganizationDataWithContext(docUser.UserCtx, t)
	})
}
