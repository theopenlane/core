package hooks_test

import (
	"strings"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
)

// accessRequestTestDomain is a domain the approval rules of the tests name
const accessRequestTestDomain = "theopenlane.io"

// seedAccessRequest creates a request for the documents
func (s *HookTestSuite) seedAccessRequest(f accessGrantFixture, email string, docIDs ...string) *generated.TrustCenterNDARequest {
	request, err := s.client.TrustCenterNDARequest.Create().
		SetTrustCenterID(f.trustCenterID).
		SetFirstName(gofakeit.FirstName()).
		SetLastName(gofakeit.LastName()).
		SetEmail(email).
		SetAccessLevel(enums.TrustCenterNDARequestAccessLevelLimited).
		AddTrustCenterDocIDs(docIDs...).
		Save(f.ctx)
	assert.NilError(s.T(), err)

	return request
}

// liveSetting updates the live setting of the trust center
func (s *HookTestSuite) liveSetting(f accessGrantFixture) *generated.TrustCenterSettingUpdate {
	return s.client.TrustCenterSetting.Update().
		Where(
			trustcentersetting.TrustCenterID(f.trustCenterID),
			trustcentersetting.EnvironmentEQ(enums.TrustCenterEnvironmentLive),
		)
}

func TestProcessNDARequestApproval(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	ruleEmail := func() string { return strings.ToLower(gofakeit.Username()) + "@" + accessRequestTestDomain }

	assert.NilError(t, s.liveSetting(f).SetNdaApprovalRequired(false).SetEnableAutoApproval(false).Exec(f.ctx))

	t.Run("a request is left to the requester when approval is not required", func(t *testing.T) {
		request := s.withT(t).seedAccessRequest(f, gofakeit.Email(), f.autoDocID)

		decided, err := hooks.ProcessNDARequestApproval(f.ctx, s.client, request)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusRequested, decided.Status))
	})

	t.Run("a request naming a document a user must approve goes to a user", func(t *testing.T) {
		request := s.withT(t).seedAccessRequest(f, gofakeit.Email(), f.manualDocID)

		decided, err := hooks.ProcessNDARequestApproval(f.ctx, s.client, request)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusNeedsApproval, decided.Status))
		assert.Check(t, !decided.AutoApproved)
	})

	t.Run("a requester whose grant was revoked goes to a user", func(t *testing.T) {
		email := strings.ToLower(gofakeit.Email())

		grant, err := s.client.AccessGrant.Create().
			SetOwnerID(f.orgID).
			SetTrustCenterID(f.trustCenterID).
			SetEmail(email).
			SetScope(enums.AccessGrantScopeSelected).
			SetStatus(enums.AccessGrantStatusActive).
			AddTrustCenterDocIDs(f.autoDocID).
			Save(f.ctx)
		assert.NilError(t, err)
		assert.NilError(t, s.client.AccessGrant.UpdateOneID(grant.ID).SetStatus(enums.AccessGrantStatusRevoked).Exec(f.ctx))

		request := s.withT(t).seedAccessRequest(f, email, f.autoDocID)

		decided, err := hooks.ProcessNDARequestApproval(f.ctx, s.client, request)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusNeedsApproval, decided.Status))
	})

	t.Run("an allowed domain is approved by rule when approval is required", func(t *testing.T) {
		assert.NilError(t, s.liveSetting(f).
			SetNdaApprovalRequired(true).
			SetEnableAutoApproval(true).
			SetAutoApprovalRules(models.TrustCenterNDARequestSetting{UseDomainAllowlist: true, DomainAllowlist: []string{accessRequestTestDomain}}).
			Exec(f.ctx))

		request := s.withT(t).seedAccessRequest(f, ruleEmail(), f.autoDocID)

		decided, err := hooks.ProcessNDARequestApproval(f.ctx, s.client, request)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusApproved, decided.Status))
		assert.Check(t, decided.AutoApproved)
		assert.Check(t, decided.ApprovedAt != nil)
		assert.Check(t, decided.ApprovedByUserID == nil)
	})

	t.Run("a blocked domain is declined", func(t *testing.T) {
		assert.NilError(t, s.liveSetting(f).
			SetAutoApprovalRules(models.TrustCenterNDARequestSetting{UseDomainBlocklist: true, DomainBlocklist: []string{accessRequestTestDomain}}).
			Exec(f.ctx))

		request := s.withT(t).seedAccessRequest(f, ruleEmail(), f.autoDocID)

		decided, err := hooks.ProcessNDARequestApproval(f.ctx, s.client, request)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusDeclined, decided.Status))
		assert.Check(t, !decided.AutoApproved)
	})

	t.Run("a federal address is not decided when federal domains are approved", func(t *testing.T) {
		assert.NilError(t, s.liveSetting(f).
			SetAccessApprovalRules(models.TrustCenterNDARequestSetting{ApproveFederalDomains: true}).
			Exec(f.ctx))

		request := s.withT(t).seedAccessRequest(f, strings.ToLower(gofakeit.Username())+"@gsa.gov", f.manualDocID)

		decided, err := hooks.ProcessNDARequestApproval(f.ctx, s.client, request)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusRequested, decided.Status))
	})
}

func TestGrantAccessRequestWithoutAgreement(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	assert.NilError(t, s.client.TrustCenterDoc.UpdateOneID(f.autoDocID).SetAgreementRequired(false).Exec(f.ctx))

	openDocID := f.autoDocID

	approve := func(t *testing.T, request *generated.TrustCenterNDARequest) *generated.TrustCenterNDARequest {
		approved, err := s.client.TrustCenterNDARequest.UpdateOneID(request.ID).
			SetStatus(enums.TrustCenterNDARequestStatusApproved).
			Save(f.ctx)
		assert.NilError(t, err)

		return approved
	}

	grantOf := func(t *testing.T, request *generated.TrustCenterNDARequest) *generated.AccessGrant {
		settled, err := s.client.TrustCenterNDARequest.Get(f.ctx, request.ID)
		assert.NilError(t, err)
		assert.Assert(t, settled.AccessGrantID != nil)

		grant, err := s.client.AccessGrant.Get(f.ctx, *settled.AccessGrantID)
		assert.NilError(t, err)

		return grant
	}

	t.Run("a request that needs no approval and no agreement is given access", func(t *testing.T) {
		s := s.withT(t)

		request := s.seedAccessRequest(f, gofakeit.Email(), openDocID)

		settled, err := hooks.GrantAccessRequestWithoutAgreement(f.ctx, s.client, request)
		assert.NilError(t, err)
		assert.Check(t, settled)

		grant := grantOf(t, request)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, s.isGrantee(grant.ID, openDocID))
	})

	t.Run("an approved request for a document that needs an agreement is left to sign", func(t *testing.T) {
		request := approve(t, s.withT(t).seedAccessRequest(f, gofakeit.Email(), f.manualDocID))

		settled, err := hooks.GrantAccessRequestWithoutAgreement(f.ctx, s.client, request)
		assert.NilError(t, err)
		assert.Check(t, !settled)
	})

	t.Run("an approved request with no agreement to sign is given access", func(t *testing.T) {
		s := s.withT(t)

		request := approve(t, s.seedAccessRequest(f, gofakeit.Email(), openDocID))

		settled, err := hooks.GrantAccessRequestWithoutAgreement(f.ctx, s.client, request)
		assert.NilError(t, err)
		assert.Check(t, settled)

		grant := grantOf(t, request)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, grant.EmailVerifiedAt == nil)
		assert.Check(t, grant.AgreementSignedAt == nil)
		assert.Check(t, s.isGrantee(grant.ID, openDocID))
	})

	t.Run("a federal address is given access without approval or an agreement", func(t *testing.T) {
		s := s.withT(t)

		assert.NilError(t, s.liveSetting(f).
			SetAccessApprovalRules(models.TrustCenterNDARequestSetting{ApproveFederalDomains: true}).
			Exec(f.ctx))

		request := s.seedAccessRequest(f, strings.ToLower(gofakeit.Username())+"@gsa.gov", f.manualDocID)

		settled, err := hooks.GrantAccessRequestWithoutAgreement(f.ctx, s.client, request)
		assert.NilError(t, err)
		assert.Check(t, settled)

		grant := grantOf(t, request)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, is.Equal("General Services Administration", grant.Agency))
		assert.Check(t, grant.EmailVerifiedAt == nil)
		assert.Check(t, s.isGrantee(grant.ID, f.manualDocID))
	})
}

func TestConfirmAccessRequestDecisions(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	assert.NilError(t, s.client.TrustCenterDoc.UpdateOneID(f.autoDocID).SetAgreementRequired(false).Exec(f.ctx))
	assert.NilError(t, s.client.TrustCenterDoc.UpdateOneID(f.manualDocID).SetAgreementRequired(false).Exec(f.ctx))

	confirm := func(request *generated.TrustCenterNDARequest) (*hooks.AccessRequestState, error) {
		link := authmanager.AnonTrustCenterJWTPrefix + request.ID

		return hooks.ConfirmAccessRequest(f.requesterCtx(link, request.Email), s.client, link, f.trustCenterID, request.Email)
	}

	t.Run("a credential that is not an access link cannot confirm", func(t *testing.T) {
		email := gofakeit.Email()
		subjectID := authmanager.AnonAccessRecordJWTPrefix + ulids.New().String()

		_, err := hooks.ConfirmAccessRequest(f.requesterCtx(subjectID, email), s.client, subjectID, f.trustCenterID, email)
		assert.Check(t, is.ErrorIs(err, hooks.ErrAccessRequestLinkRequired))
	})

	t.Run("a declined request gives nothing", func(t *testing.T) {
		request := s.withT(t).seedAccessRequest(f, gofakeit.Email(), f.autoDocID)

		assert.NilError(t, s.client.TrustCenterNDARequest.UpdateOneID(request.ID).SetStatus(enums.TrustCenterNDARequestStatusDeclined).Exec(f.ctx))

		state, err := confirm(request)
		assert.NilError(t, err)
		assert.Check(t, is.DeepEqual(hooks.AccessRequestState{}, *state))
	})

	t.Run("confirming verifies the email of a grant the requester already has", func(t *testing.T) {
		email := strings.ToLower(gofakeit.Email())

		grant, err := s.client.AccessGrant.Create().
			SetOwnerID(f.orgID).
			SetTrustCenterID(f.trustCenterID).
			SetEmail(email).
			SetScope(enums.AccessGrantScopeSelected).
			Save(f.ctx)
		assert.NilError(t, err)
		assert.Check(t, grant.EmailVerifiedAt == nil)

		_, err = confirm(s.withT(t).seedAccessRequest(f, email, f.autoDocID))
		assert.NilError(t, err)

		grant, err = s.client.AccessGrant.Get(f.ctx, grant.ID)
		assert.NilError(t, err)
		assert.Check(t, grant.EmailVerifiedAt != nil)
	})

	t.Run("approving a request approves the document its grant waits on and restores the grant once revoked", func(t *testing.T) {
		s := s.withT(t)

		request := s.seedAccessRequest(f, gofakeit.Email(), f.manualDocID)

		state, err := confirm(request)
		assert.NilError(t, err)
		assert.Check(t, state.AwaitingApproval)
		assert.Check(t, !state.AccessGranted)

		approve := s.client.TrustCenterNDARequest.UpdateOneID(request.ID).SetStatus(enums.TrustCenterNDARequestStatusApproved)
		assert.NilError(t, approve.Exec(f.ctx))

		confirmed, err := s.client.TrustCenterNDARequest.Get(f.ctx, request.ID)
		assert.NilError(t, err)
		assert.Assert(t, confirmed.AccessGrantID != nil)

		grantID := *confirmed.AccessGrantID

		grant, err := s.client.AccessGrant.Get(f.ctx, grantID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, s.isGrantee(grantID, f.manualDocID))

		assert.NilError(t, s.client.AccessGrant.UpdateOneID(grantID).SetStatus(enums.AccessGrantStatusRevoked).Exec(f.ctx))
		assert.Check(t, !s.isGrantee(grantID, f.manualDocID))

		assert.NilError(t, s.client.TrustCenterNDARequest.UpdateOneID(request.ID).SetStatus(enums.TrustCenterNDARequestStatusApproved).Exec(f.ctx))

		grant, err = s.client.AccessGrant.Get(f.ctx, grantID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
		assert.Check(t, s.isGrantee(grantID, f.manualDocID))
	})

	t.Run("a requester the approval rules exclude is declined the documents", func(t *testing.T) {
		s := s.withT(t)

		assert.NilError(t, s.liveSetting(f).
			SetAccessApprovalRules(models.TrustCenterNDARequestSetting{UseDomainBlocklist: true, DomainBlocklist: []string{accessRequestTestDomain}}).
			Exec(f.ctx))

		request := s.seedAccessRequest(f, strings.ToLower(gofakeit.Username())+"@"+accessRequestTestDomain, f.autoDocID)

		state, err := confirm(request)
		assert.NilError(t, err)
		assert.Check(t, !state.AccessGranted)

		confirmed, err := s.client.TrustCenterNDARequest.Get(f.ctx, request.ID)
		assert.NilError(t, err)
		assert.Assert(t, confirmed.AccessGrantID != nil)
		assert.Check(t, is.Len(s.activeGrantDocIDs(f.ctx, *confirmed.AccessGrantID), 0))
	})
}
