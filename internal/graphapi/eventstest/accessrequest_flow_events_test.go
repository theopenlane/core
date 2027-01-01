package eventstest_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/samber/lo"
	"github.com/theopenlane/newman"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrantdocument"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
)

const (
	// requestEmailSubject is in the subject of the email carrying the link to confirm a request and sign its agreement
	requestEmailSubject = "Trust Center Access Request"
	// accessEmailSubjectPrefix starts the subject of the email carrying the access link
	accessEmailSubjectPrefix = "Access "
	// approverEmailSubject is in the subject of the email asking approvers to decide a request
	approverEmailSubject = "Pending Approval"
	// approvalAfterRevoke is waited so an approval falls after a revoke, the approval time has whole second precision
	approvalAfterRevoke = time.Second
)

// accessRequestFlow drives access requests against one trust center
type accessRequestFlow struct {
	org         *th.TrustCenterOrg
	trustCenter *generated.TrustCenter
	dbCtx       context.Context
	// agreementDoc is approved automatically and requires a signed agreement
	agreementDoc string
	// openDoc is approved automatically and requires no agreement
	openDoc string
	// manualDoc must be approved by a user and requires no agreement
	manualDoc string
}

// newAccessRequestFlow creates a trust center with an agreement template and one document of each kind
func newAccessRequestFlow(t *testing.T, approveFederalDomains bool) *accessRequestFlow {
	t.Helper()

	org := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate(), th.WithAllUserTypes())

	f := &accessRequestFlow{
		org:         org,
		trustCenter: org.TrustCenter,
		dbCtx:       th.SetInternalContext(org.Owner.UserCtx, suite.Client.DB),
	}

	assert.NilError(t, suite.Client.DB.TrustCenterSetting.Update().
		Where(trustcentersetting.TrustCenterID(f.trustCenter.ID)).
		SetAccessApprovalRules(models.TrustCenterNDARequestSetting{ApproveFederalDomains: approveFederalDomains}).
		Exec(f.dbCtx))

	newDoc := func(method enums.AccessGrantApprovalMethod, agreementRequired bool) string {
		doc := (&th.TrustCenterDocBuilder{Client: suite.Client, TrustCenterID: f.trustCenter.ID, Visibility: enums.TrustCenterDocumentVisibilityProtected}).MustNew(org.Owner.UserCtx, t)

		assert.NilError(t, suite.Client.DB.TrustCenterDoc.UpdateOneID(doc.ID).
			SetApprovalMethod(method).
			SetAgreementRequired(agreementRequired).
			Exec(f.dbCtx))

		return doc.ID
	}

	f.agreementDoc = newDoc(enums.AccessGrantApprovalMethodAutomatic, true)
	f.openDoc = newDoc(enums.AccessGrantApprovalMethodAutomatic, false)
	f.manualDoc = newDoc(enums.AccessGrantApprovalMethodManual, false)

	t.Cleanup(func() { th.CleanupOrganizationDataWithContext(org.Owner.UserCtx, t) })

	return f
}

// reset clears queued jobs, sent emails and notification cooldowns
func (f *accessRequestFlow) reset(t *testing.T) {
	t.Helper()

	assert.NilError(t, suite.Client.DB.Job.TruncateRiverTables(f.org.Owner.UserCtx))
	resetNDANotificationCooldowns(t)
	resetAccessGrantLinkCooldowns(t)
	mockEmailSender().Reset()
}

// request submits an access request as the visitor and returns it once its events settle, all protected documents when none are named
func (f *accessRequestFlow) request(t *testing.T, email string, docIDs ...string) *generated.TrustCenterNDARequest {
	t.Helper()

	f.reset(t)

	anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(f.trustCenter.ID, f.trustCenter.OwnerID, email)

	input := testclient.CreateTrustCenterNDARequestInput{
		CompanyName:       new("Test Company"),
		FirstName:         gofakeit.FirstName(),
		LastName:          gofakeit.LastName(),
		Email:             email,
		TrustCenterID:     &f.trustCenter.ID,
		TrustCenterDocIDs: docIDs,
	}

	if len(docIDs) > 0 {
		input.AccessLevel = new(enums.TrustCenterNDARequestAccessLevelLimited)
	}

	_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, input)
	assert.NilError(t, err)

	waitForEvents()

	return f.loadRequest(t, email)
}

// loadRequest returns the request of the email
func (f *accessRequestFlow) loadRequest(t *testing.T, email string) *generated.TrustCenterNDARequest {
	t.Helper()

	request, err := suite.Client.DB.TrustCenterNDARequest.Query().
		Where(trustcenterndarequest.TrustCenterID(f.trustCenter.ID), trustcenterndarequest.EmailEqualFold(email)).
		Only(f.dbCtx)
	assert.NilError(t, err)

	return request
}

// confirm opens the link sent to the requester
func (f *accessRequestFlow) confirm(t *testing.T, email string) *testclient.ConfirmAccessRequest_ConfirmAccessRequest {
	t.Helper()

	state := th.ConfirmAccessRequest(f.org.Owner.UserCtx, t, f.trustCenter.ID, f.trustCenter.OwnerID, email)

	waitForEvents()

	return state
}

// setStatus sets the request status as the trust center owner
func (f *accessRequestFlow) setStatus(t *testing.T, requestID string, status enums.TrustCenterNDARequestStatus) {
	t.Helper()

	_, err := suite.Client.API.UpdateTrustCenterNDARequest(f.org.Owner.UserCtx, requestID, testclient.UpdateTrustCenterNDARequestInput{Status: &status})
	assert.NilError(t, err)

	waitForEvents()
}

// approvedGrant creates a grant for the email that the owner approved
func (f *accessRequestFlow) approvedGrant(t *testing.T, email string) string {
	t.Helper()

	created, err := suite.Client.API.CreateAccessGrant(f.org.Owner.UserCtx, testclient.CreateAccessGrantInput{
		Email:         email,
		TrustCenterID: &f.trustCenter.ID,
	})
	assert.NilError(t, err)

	_, err = suite.Client.API.ApproveAccessGrant(f.org.Owner.UserCtx, created.CreateAccessGrant.AccessGrant.ID)
	assert.NilError(t, err)

	waitForEvents()

	return created.CreateAccessGrant.AccessGrant.ID
}

// revokedGrant creates a grant for the email that the owner approved and then revoked
func (f *accessRequestFlow) revokedGrant(t *testing.T, email string) string {
	t.Helper()

	grantID := f.approvedGrant(t, email)

	_, err := suite.Client.API.RevokeAccessGrant(f.org.Owner.UserCtx, grantID)
	assert.NilError(t, err)

	waitForEvents()

	return grantID
}

// grant returns the grant of the email and the status of each of its documents, nil when the email has none
func (f *accessRequestFlow) grant(t *testing.T, email string) (*generated.AccessGrant, map[string]enums.AccessGrantStatus) {
	t.Helper()

	grant, err := suite.Client.DB.AccessGrant.Query().
		Where(accessgrant.TrustCenterID(f.trustCenter.ID), accessgrant.Email(strings.ToLower(email))).
		Only(f.dbCtx)
	if generated.IsNotFound(err) {
		return nil, nil
	}

	assert.NilError(t, err)

	rows, err := suite.Client.DB.AccessGrantDocument.Query().
		Where(accessgrantdocument.AccessGrantID(grant.ID)).
		All(f.dbCtx)
	assert.NilError(t, err)

	return grant, lo.SliceToMap(rows, func(row *generated.AccessGrantDocument) (string, enums.AccessGrantStatus) {
		return row.TrustCenterDocID, row.Status
	})
}

// sentTo counts the emails sent to the address whose subject matches
func sentTo(email string, matches func(subject string) bool) int {
	return lo.CountBy(mockEmailSender().Messages(), func(msg *newman.EmailMessage) bool {
		return lo.ContainsBy(msg.To, func(to string) bool { return strings.EqualFold(to, email) }) && matches(msg.Subject)
	})
}

// requestEmails counts the emails asking the address to confirm a request and sign its agreement
func requestEmails(email string) int {
	return sentTo(email, func(subject string) bool { return strings.Contains(subject, requestEmailSubject) })
}

// accessEmails counts the access link emails sent to the address
func accessEmails(email string) int {
	return sentTo(email, func(subject string) bool { return strings.HasPrefix(subject, accessEmailSubjectPrefix) })
}

// approverEmails counts the emails asking approvers to decide a request
func approverEmails() int {
	return lo.CountBy(mockEmailSender().Messages(), func(msg *newman.EmailMessage) bool {
		return strings.Contains(msg.Subject, approverEmailSubject)
	})
}

func newRequesterEmail(domain string) string {
	return strings.ToLower(gofakeit.LetterN(12)) + "@" + domain
}

// TestFederalAccessRequestIsNeverSentAnAgreement covers federal agency requesters on a trust center approving federal domains
func TestFederalAccessRequestIsNeverSentAnAgreement(t *testing.T) {
	setup, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, slices.Concat(hooks.NDAAutoApprovalListeners(), hooks.AccessGrantListeners()))
	assert.NilError(t, err)

	t.Cleanup(setup.Teardown)

	f := newAccessRequestFlow(t, true)

	for _, domain := range []string{"gsa.gov", "fedramp.gov", "agency.fedramp.gov"} {
		t.Run("a request for all documents from "+domain+" is given access", func(t *testing.T) {
			email := newRequesterEmail(domain)

			request := f.request(t, email)

			assert.Check(t, is.Equal(0, requestEmails(email)))
			assert.Check(t, is.Equal(1, accessEmails(email)))
			assert.Check(t, is.Equal(0, approverEmails()))
			assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusApproved, request.Status))

			grant, docs := f.grant(t, email)
			assert.Assert(t, grant != nil)
			assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
			assert.Check(t, grant.Agency != "")
			assert.Check(t, grant.AgreementSignedAt == nil)
			assert.Check(t, is.Equal(enums.AccessGrantStatusActive, docs[f.agreementDoc]))
			assert.Check(t, is.Equal(enums.AccessGrantStatusActive, docs[f.openDoc]))

			// a document a user must approve is left out of a request for all documents
			assert.Check(t, !lo.HasKey(docs, f.manualDoc))
		})
	}

	t.Run("a request from a federal domain outside the access domains is sent the agreement", func(t *testing.T) {
		email := newRequesterEmail("cisa.gov")

		request := f.request(t, email, f.agreementDoc)

		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusRequested, request.Status))
		assert.Check(t, is.Equal(1, requestEmails(email)))
		assert.Check(t, is.Equal(0, accessEmails(email)))

		state := f.confirm(t, email)

		assert.Check(t, state.SignatureRequired)
		assert.Check(t, !state.AccessGranted)

		grant, docs := f.grant(t, email)
		assert.Assert(t, grant != nil)
		assert.Check(t, is.Equal(enums.AccessGrantStatusPending, grant.Status))
		assert.Check(t, is.Equal("Department of Homeland Security", grant.Agency))
		assert.Check(t, is.Equal("Cybersecurity and Infrastructure Security Agency", grant.SubAgency))
		assert.Check(t, grant.AgreementSignedAt == nil)
		assert.Check(t, is.Equal(enums.AccessGrantStatusPending, docs[f.agreementDoc]))
	})

	t.Run("a request from a federal domain outside the access domains waits for a user", func(t *testing.T) {
		email := newRequesterEmail("cisa.gov")

		request := f.request(t, email, f.manualDoc)

		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusNeedsApproval, request.Status))
		assert.Check(t, is.Equal(0, accessEmails(email)))
		assert.Check(t, is.Equal(1, approverEmails()))
	})

	t.Run("a request for one document that requires an agreement is given access", func(t *testing.T) {
		email := newRequesterEmail("gsa.gov")

		f.request(t, email, f.agreementDoc)

		assert.Check(t, is.Equal(0, requestEmails(email)))
		assert.Check(t, is.Equal(1, accessEmails(email)))

		grant, docs := f.grant(t, email)
		assert.Assert(t, grant != nil)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.DeepEqual(map[string]enums.AccessGrantStatus{f.agreementDoc: enums.AccessGrantStatusActive}, docs))
	})

	t.Run("a repeat request and a reopened link send no agreement", func(t *testing.T) {
		email := newRequesterEmail("fedramp.gov")

		f.request(t, email)
		f.request(t, email, f.agreementDoc)

		assert.Check(t, is.Equal(0, requestEmails(email)))

		state := f.confirm(t, email)

		assert.Check(t, state.AccessGranted)
		assert.Check(t, !state.SignatureRequired)
		assert.Check(t, is.Equal(0, requestEmails(email)))
	})

	t.Run("a revoked requester waits for a user and is given access on approval", func(t *testing.T) {
		email := newRequesterEmail("gsa.gov")
		grantID := f.revokedGrant(t, email)

		request := f.request(t, email)

		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusNeedsApproval, request.Status))
		assert.Check(t, is.Equal(0, requestEmails(email)))
		assert.Check(t, is.Equal(0, accessEmails(email)))
		assert.Check(t, approverEmails() > 0)

		grant, _ := f.grant(t, email)
		assert.Check(t, is.Equal(enums.AccessGrantStatusRevoked, grant.Status))

		f.reset(t)
		f.setStatus(t, request.ID, enums.TrustCenterNDARequestStatusApproved)

		assert.Check(t, is.Equal(0, requestEmails(email)))
		assert.Check(t, is.Equal(1, accessEmails(email)))

		grant, docs := f.grant(t, email)
		assert.Check(t, is.Equal(grantID, grant.ID))
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, docs[f.agreementDoc]))
	})

	t.Run("a declined requester is given nothing", func(t *testing.T) {
		email := newRequesterEmail("gsa.gov")
		f.revokedGrant(t, email)

		request := f.request(t, email)

		f.reset(t)
		f.setStatus(t, request.ID, enums.TrustCenterNDARequestStatusDeclined)

		state := f.confirm(t, email)

		assert.Check(t, !state.AccessGranted)
		assert.Check(t, !state.SignatureRequired)
		assert.Check(t, is.Equal(0, requestEmails(email)))
		assert.Check(t, is.Equal(0, accessEmails(email)))

		grant, _ := f.grant(t, email)
		assert.Check(t, is.Equal(enums.AccessGrantStatusRevoked, grant.Status))
	})
}

// TestFederalAccessRequestWithoutFederalApproval covers a federal agency requester on a trust center not approving federal domains
func TestFederalAccessRequestWithoutFederalApproval(t *testing.T) {
	setup, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, slices.Concat(hooks.NDAAutoApprovalListeners(), hooks.AccessGrantListeners()))
	assert.NilError(t, err)

	t.Cleanup(setup.Teardown)

	f := newAccessRequestFlow(t, false)

	email := newRequesterEmail("gsa.gov")

	request := f.request(t, email, f.agreementDoc)

	assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusRequested, request.Status))
	assert.Check(t, is.Equal(1, requestEmails(email)))
	assert.Check(t, is.Equal(0, accessEmails(email)))

	state := f.confirm(t, email)

	assert.Check(t, state.SignatureRequired)
	assert.Check(t, !state.AccessGranted)
}

// TestAccessRequestFlow covers the access a requester is given by each kind of document, approval and decision
func TestAccessRequestFlow(t *testing.T) {
	setup, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, slices.Concat(hooks.NDAAutoApprovalListeners(), hooks.AccessGrantListeners()))
	assert.NilError(t, err)

	t.Cleanup(setup.Teardown)

	f := newAccessRequestFlow(t, true)

	t.Run("a document that requires no agreement is granted on request and sent one access link", func(t *testing.T) {
		email := newRequesterEmail("theopenlane.io")

		request := f.request(t, email, f.openDoc)

		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusRequested, request.Status))
		assert.Check(t, is.Equal(0, requestEmails(email)))
		assert.Check(t, is.Equal(1, accessEmails(email)))

		grant, docs := f.grant(t, email)
		assert.Assert(t, grant != nil)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, grant.EmailVerifiedAt == nil)
		assert.Check(t, is.DeepEqual(map[string]enums.AccessGrantStatus{f.openDoc: enums.AccessGrantStatusActive}, docs))

		f.reset(t)

		state := f.confirm(t, email)

		assert.Check(t, state.AccessGranted)
		assert.Check(t, !state.SignatureRequired)
		assert.Check(t, !state.AwaitingApproval)
		assert.Check(t, is.Equal(0, requestEmails(email)))
		assert.Check(t, is.Equal(0, accessEmails(email)))

		grant, docs = f.grant(t, email)
		assert.Assert(t, grant != nil)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, grant.EmailVerifiedAt != nil)
		assert.Check(t, is.DeepEqual(map[string]enums.AccessGrantStatus{f.openDoc: enums.AccessGrantStatusActive}, docs))
	})

	t.Run("a document that requires an agreement waits for the signature", func(t *testing.T) {
		email := newRequesterEmail("theopenlane.io")

		f.request(t, email, f.agreementDoc)

		assert.Check(t, is.Equal(1, requestEmails(email)))

		f.reset(t)

		state := f.confirm(t, email)

		assert.Check(t, state.SignatureRequired)
		assert.Check(t, !state.AccessGranted)
		assert.Check(t, is.Equal(0, accessEmails(email)))

		grant, docs := f.grant(t, email)
		assert.Assert(t, grant != nil)
		assert.Check(t, is.Equal(enums.AccessGrantStatusPending, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantStatusPending, docs[f.agreementDoc]))

		f.reset(t)
		f.setStatus(t, f.loadRequest(t, email).ID, enums.TrustCenterNDARequestStatusSigned)

		assert.Check(t, is.Equal(1, accessEmails(email)))

		grant, docs = f.grant(t, email)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, grant.AgreementSignedAt != nil)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, docs[f.agreementDoc]))
	})

	t.Run("a document a user must approve waits for the request to be approved", func(t *testing.T) {
		email := newRequesterEmail("theopenlane.io")

		request := f.request(t, email, f.manualDoc)

		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusNeedsApproval, request.Status))
		assert.Check(t, is.Equal(0, requestEmails(email)))
		assert.Check(t, is.Equal(0, accessEmails(email)))
		assert.Check(t, is.Equal(1, approverEmails()))

		f.reset(t)
		f.setStatus(t, request.ID, enums.TrustCenterNDARequestStatusApproved)

		assert.Check(t, is.Equal(0, requestEmails(email)))
		assert.Check(t, is.Equal(1, accessEmails(email)))

		grant, docs := f.grant(t, email)
		assert.Assert(t, grant != nil)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, docs[f.manualDoc]))

		row, err := suite.Client.DB.AccessGrantDocument.Query().
			Where(accessgrantdocument.AccessGrantID(grant.ID), accessgrantdocument.TrustCenterDocID(f.manualDoc)).
			Only(f.dbCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantApprovalMethodManual, lo.FromPtr(row.ApprovalMethod)))
		assert.Check(t, is.Equal(f.org.Owner.ID, lo.FromPtr(row.GrantedByUserID)))
	})

	t.Run("a waiting document is approved when the request is approved after the link is opened", func(t *testing.T) {
		email := newRequesterEmail("theopenlane.io")

		request := f.request(t, email, f.manualDoc)

		state := f.confirm(t, email)

		assert.Check(t, state.AwaitingApproval)
		assert.Check(t, !state.AccessGranted)

		grant, docs := f.grant(t, email)
		assert.Assert(t, grant != nil)
		assert.Check(t, is.Equal(enums.AccessGrantStatusPending, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantStatusPending, docs[f.manualDoc]))

		f.reset(t)
		f.setStatus(t, request.ID, enums.TrustCenterNDARequestStatusApproved)

		assert.Check(t, is.Equal(1, accessEmails(email)))

		grant, docs = f.grant(t, email)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, docs[f.manualDoc]))
	})

	t.Run("a declined request gives nothing", func(t *testing.T) {
		email := newRequesterEmail("theopenlane.io")

		request := f.request(t, email, f.manualDoc)

		f.reset(t)
		f.setStatus(t, request.ID, enums.TrustCenterNDARequestStatusDeclined)

		state := f.confirm(t, email)

		assert.Check(t, !state.AccessGranted)
		assert.Check(t, !state.SignatureRequired)
		assert.Check(t, !state.AwaitingApproval)
		assert.Check(t, is.Equal(0, accessEmails(email)))
		assert.Check(t, is.Equal(0, requestEmails(email)))

		grant, _ := f.grant(t, email)
		assert.Check(t, grant == nil)
	})

	t.Run("reopening the link leaves a declined document declined", func(t *testing.T) {
		email := newRequesterEmail("theopenlane.io")

		f.request(t, email, f.openDoc)
		f.confirm(t, email)

		grant, _ := f.grant(t, email)
		assert.Assert(t, grant != nil)

		_, err := suite.Client.API.DeclineAccessGrantDocuments(f.org.Owner.UserCtx, grant.ID, []string{f.openDoc})
		assert.NilError(t, err)

		waitForEvents()
		f.reset(t)

		f.confirm(t, email)

		_, docs := f.grant(t, email)
		assert.Check(t, is.Equal(enums.AccessGrantStatusRevoked, docs[f.openDoc]))
		assert.Check(t, is.Equal(0, accessEmails(email)))
	})

	t.Run("reopening the link leaves an approved document as it was", func(t *testing.T) {
		email := newRequesterEmail("theopenlane.io")

		f.request(t, email, f.openDoc)
		f.confirm(t, email)

		grant, _ := f.grant(t, email)
		assert.Assert(t, grant != nil)

		before, err := suite.Client.DB.AccessGrantDocument.Query().
			Where(accessgrantdocument.AccessGrantID(grant.ID), accessgrantdocument.TrustCenterDocID(f.openDoc)).
			Only(f.dbCtx)
		assert.NilError(t, err)

		f.confirm(t, email)

		after, err := suite.Client.DB.AccessGrantDocument.Get(f.dbCtx, before.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, after.Status))
		assert.Check(t, lo.FromPtr(before.ApprovedAt).Equal(lo.FromPtr(after.ApprovedAt)))
		assert.Check(t, lo.FromPtr(before.GrantedAt).Equal(lo.FromPtr(after.GrantedAt)))
	})

	t.Run("a revoked requester waits for a user and is given access on approval", func(t *testing.T) {
		email := newRequesterEmail("theopenlane.io")
		grantID := f.revokedGrant(t, email)

		request := f.request(t, email, f.openDoc)

		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusNeedsApproval, request.Status))
		assert.Check(t, is.Equal(0, accessEmails(email)))
		assert.Check(t, is.Equal(1, approverEmails()))

		f.reset(t)

		time.Sleep(approvalAfterRevoke)
		f.setStatus(t, request.ID, enums.TrustCenterNDARequestStatusApproved)

		assert.Check(t, is.Equal(0, requestEmails(email)))
		assert.Check(t, is.Equal(1, accessEmails(email)))

		grant, docs := f.grant(t, email)
		assert.Check(t, is.Equal(grantID, grant.ID))
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, docs[f.openDoc]))
	})

	t.Run("a revoked requester whose request is not approved stays revoked", func(t *testing.T) {
		email := newRequesterEmail("theopenlane.io")
		f.revokedGrant(t, email)

		f.request(t, email, f.openDoc)

		state := f.confirm(t, email)

		assert.Check(t, !state.AccessGranted)
		assert.Check(t, state.AwaitingApproval)
		assert.Check(t, is.Equal(0, accessEmails(email)))

		grant, _ := f.grant(t, email)
		assert.Check(t, is.Equal(enums.AccessGrantStatusRevoked, grant.Status))
	})
}

// TestAccessRequestCompanyName covers when a visitor may request access without naming a company
func TestAccessRequestCompanyName(t *testing.T) {
	approving := newAccessRequestFlow(t, true)
	notApproving := newAccessRequestFlow(t, false)

	tests := []struct {
		name        string
		flow        *accessRequestFlow
		domain      string
		expectedErr string
	}{
		{
			name:        "any other address must name a company",
			flow:        approving,
			domain:      "theopenlane.io",
			expectedErr: hooks.ErrCompanyNameRequired.Error(),
		},
		{
			name:        "a federal address outside the access domains must name a company",
			flow:        approving,
			domain:      "cisa.gov",
			expectedErr: hooks.ErrCompanyNameRequired.Error(),
		},
		{
			name:   "a fedramp.gov address needs no company",
			flow:   approving,
			domain: "fedramp.gov",
		},
		{
			name:   "a gsa.gov subdomain address needs no company",
			flow:   approving,
			domain: "mail.gsa.gov",
		},
		{
			name:        "a gsa.gov address must name a company when federal domains are not approved",
			flow:        notApproving,
			domain:      "gsa.gov",
			expectedErr: hooks.ErrCompanyNameRequired.Error(),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			email := newRequesterEmail(tc.domain)
			trustCenter := tc.flow.trustCenter

			anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, email)

			_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, testclient.CreateTrustCenterNDARequestInput{
				FirstName:         gofakeit.FirstName(),
				LastName:          gofakeit.LastName(),
				Email:             email,
				TrustCenterID:     &trustCenter.ID,
				AccessLevel:       new(enums.TrustCenterNDARequestAccessLevelLimited),
				TrustCenterDocIDs: []string{tc.flow.openDoc},
			})

			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)

				return
			}

			assert.NilError(t, err)
		})
	}
}
