package eventstest_test

import (
	"strings"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
)

// resetAccessGrantLinkCooldowns clears the per-grant access link windows held in the integrations redis
func resetAccessGrantLinkCooldowns(t *testing.T) {
	t.Helper()

	ctx := t.Context()

	keys, err := suite.IntegrationsRedis.Keys(ctx, "integrations:ratelimit:accessgrant:link:*").Result()
	assert.NilError(t, err)

	if len(keys) == 0 {
		return
	}

	assert.NilError(t, suite.IntegrationsRedis.Del(ctx, keys...).Err())
}

func TestRequestNewTrustCenterTokenForAccessGrant(t *testing.T) {
	setup, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, hooks.NDAAutoApprovalListeners())
	assert.NilError(t, err)

	t.Cleanup(setup.Teardown)

	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	email := strings.ToLower(gofakeit.LetterN(12)) + ndaRequestEmailDomain

	// the grant is made and approved by an editor, the person never made an nda request
	created, err := suite.Client.API.CreateAccessGrant(tcOrg.Owner.UserCtx, testclient.CreateAccessGrantInput{
		Email:         email,
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	grantID := created.CreateAccessGrant.AccessGrant.ID

	_, err = suite.Client.API.ApproveAccessGrant(tcOrg.Owner.UserCtx, grantID)
	assert.NilError(t, err)

	waitForEvents()

	anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, email)

	request := func(t *testing.T, requestedEmail string) int {
		t.Helper()

		assert.NilError(t, suite.Client.DB.Job.TruncateRiverTables(anonCtx))
		mockEmailSender().Reset()

		resp, err := suite.Client.API.RequestNewTrustCenterToken(anonCtx, requestedEmail)
		assert.NilError(t, err)
		assert.Check(t, resp.RequestNewTrustCenterToken.Success)

		waitForEvents()

		return len(mockEmailSender().Messages())
	}

	t.Run("an active grant is sent an access link", func(t *testing.T) {
		resetAccessGrantLinkCooldowns(t)

		assert.Assert(t, is.Equal(1, request(t, email)))

		msg := mockEmailSender().Messages()[0]
		assert.Check(t, strings.Contains(msg.Subject, "Access") || strings.Contains(msg.HTML, "Access"))
	})

	t.Run("the email is matched without regard to case", func(t *testing.T) {
		resetAccessGrantLinkCooldowns(t)

		assert.Check(t, is.Equal(1, request(t, strings.ToUpper(email))))
	})

	t.Run("a repeat inside the cooldown sends nothing", func(t *testing.T) {
		assert.Check(t, is.Equal(0, request(t, email)))
	})

	t.Run("a revoked grant is sent nothing", func(t *testing.T) {
		_, err := suite.Client.API.RevokeAccessGrant(tcOrg.Owner.UserCtx, grantID)
		assert.NilError(t, err)

		waitForEvents()
		resetAccessGrantLinkCooldowns(t)

		assert.Check(t, is.Equal(0, request(t, email)))
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestNDARequestForcedToManualApproval(t *testing.T) {
	setup, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, hooks.NDAAutoApprovalListeners())
	assert.NilError(t, err)

	t.Cleanup(setup.Teardown)

	// approval of nda requests is off for this trust center
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter
	dbCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)

	// requestStatus requests access, opens the link and returns the status and whether a user must approve
	requestStatus := func(t *testing.T, email string, docIDs ...string) (enums.TrustCenterNDARequestStatus, bool) {
		t.Helper()

		anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, email)

		input := testclient.CreateTrustCenterNDARequestInput{
			CompanyName:       new("Test Company"),
			FirstName:         gofakeit.FirstName(),
			LastName:          gofakeit.LastName(),
			Email:             email,
			TrustCenterID:     &trustCenter.ID,
			TrustCenterDocIDs: docIDs,
		}

		if len(docIDs) > 0 {
			input.AccessLevel = new(enums.TrustCenterNDARequestAccessLevelLimited)
		}

		_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, input)
		assert.NilError(t, err)

		waitForEvents()

		state := th.ConfirmAccessRequest(tcOrg.Owner.UserCtx, t, trustCenter.ID, trustCenter.OwnerID, email)

		waitForEvents()

		request, err := suite.Client.DB.TrustCenterNDARequest.Query().
			Where(trustcenterndarequest.TrustCenterID(trustCenter.ID), trustcenterndarequest.EmailEqualFold(email)).
			Only(dbCtx)
		assert.NilError(t, err)

		return request.Status, state.AwaitingApproval
	}

	assertRequest := func(t *testing.T, wantStatus enums.TrustCenterNDARequestStatus, wantAwaiting bool, email string, docIDs ...string) {
		t.Helper()

		status, awaiting := requestStatus(t, email, docIDs...)
		assert.Check(t, is.Equal(wantStatus, status))
		assert.Check(t, is.Equal(wantAwaiting, awaiting))
	}

	revokedEmail := strings.ToLower(gofakeit.LetterN(12)) + ndaRequestEmailDomain

	created, err := suite.Client.API.CreateAccessGrant(tcOrg.Owner.UserCtx, testclient.CreateAccessGrantInput{
		Email:         revokedEmail,
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)

	_, err = suite.Client.API.ApproveAccessGrant(tcOrg.Owner.UserCtx, created.CreateAccessGrant.AccessGrant.ID)
	assert.NilError(t, err)

	_, err = suite.Client.API.RevokeAccessGrant(tcOrg.Owner.UserCtx, created.CreateAccessGrant.AccessGrant.ID)
	assert.NilError(t, err)

	waitForEvents()

	assertRequest(t, enums.TrustCenterNDARequestStatusNeedsApproval, true, revokedEmail)
	assertRequest(t, enums.TrustCenterNDARequestStatusApproved, false, strings.ToLower(gofakeit.LetterN(12))+ndaRequestEmailDomain)

	newDoc := func(method enums.AccessGrantApprovalMethod) string {
		doc := (&th.TrustCenterDocBuilder{Client: suite.Client, TrustCenterID: trustCenter.ID, Visibility: enums.TrustCenterDocumentVisibilityProtected}).MustNew(tcOrg.Owner.UserCtx, t)

		_, err := suite.Client.DB.TrustCenterDoc.UpdateOneID(doc.ID).SetApprovalMethod(method).Save(dbCtx)
		assert.NilError(t, err)

		return doc.ID
	}

	assertRequest(t, enums.TrustCenterNDARequestStatusNeedsApproval, true, strings.ToLower(gofakeit.LetterN(12))+ndaRequestEmailDomain, newDoc(enums.AccessGrantApprovalMethodManual))
	assertRequest(t, enums.TrustCenterNDARequestStatusApproved, false, strings.ToLower(gofakeit.LetterN(12))+ndaRequestEmailDomain, newDoc(enums.AccessGrantApprovalMethodAutomatic))

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

// TestAccessGrantLinkAPIToken covers which grant holders are sent the API token link with their access link
func TestAccessGrantLinkAPIToken(t *testing.T) {
	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter
	dbCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)

	const apiTokenPath = "/access/api-token"

	// linkEmail approves a grant for the email and returns the access link email it is sent on request
	linkEmail := func(t *testing.T, email string) string {
		t.Helper()

		created, err := suite.Client.API.CreateAccessGrant(tcOrg.Owner.UserCtx, testclient.CreateAccessGrantInput{
			Email:         email,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)

		_, err = suite.Client.API.ApproveAccessGrant(tcOrg.Owner.UserCtx, created.CreateAccessGrant.AccessGrant.ID)
		assert.NilError(t, err)

		waitForEvents()

		anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, email)

		assert.NilError(t, suite.Client.DB.Job.TruncateRiverTables(anonCtx))
		resetAccessGrantLinkCooldowns(t)
		mockEmailSender().Reset()

		_, err = suite.Client.API.RequestNewTrustCenterToken(anonCtx, email)
		assert.NilError(t, err)

		waitForEvents()

		messages := mockEmailSender().Messages()
		assert.Assert(t, is.Len(messages, 1))

		return messages[0].HTML
	}

	federalEmail := func() string { return strings.ToLower(gofakeit.LetterN(12)) + "@gsa.gov" }

	t.Run("a federal agency grant is not offered a token while api access is off", func(t *testing.T) {
		assert.Check(t, !strings.Contains(linkEmail(t, federalEmail()), apiTokenPath))
	})

	assert.NilError(t, suite.Client.DB.TrustCenterSetting.Update().
		Where(trustcentersetting.TrustCenterID(trustCenter.ID)).
		SetAPIAccessEnabled(true).
		Exec(dbCtx))

	t.Run("a federal agency grant is sent the api token link", func(t *testing.T) {
		assert.Check(t, strings.Contains(linkEmail(t, federalEmail()), apiTokenPath+"?token="))
	})

	t.Run("any other grant is sent the access link alone", func(t *testing.T) {
		assert.Check(t, !strings.Contains(linkEmail(t, strings.ToLower(gofakeit.LetterN(12))+ndaRequestEmailDomain), apiTokenPath))
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}
