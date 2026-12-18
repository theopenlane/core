package eventstest_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	"github.com/theopenlane/core/v2/internal/httpserve/serveropts"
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
		Email:             email,
		TrustCenterID:     &trustCenter.ID,
		AgreementRequired: new(false),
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

func TestBackfillAccessGrants(t *testing.T) {
	setup, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, hooks.NDAAutoApprovalListeners())
	assert.NilError(t, err)

	t.Cleanup(setup.Teardown)

	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	protectedDoc := (&th.TrustCenterDocBuilder{
		Client:        suite.Client,
		TrustCenterID: trustCenter.ID,
		Visibility:    enums.TrustCenterDocumentVisibilityProtected,
	}).MustNew(tcOrg.Owner.UserCtx, t)

	resp, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         strings.ToLower(gofakeit.LetterN(12)) + ndaRequestEmailDomain,
		TrustCenterID: &trustCenter.ID,
		Status:        new(enums.TrustCenterNDARequestStatusSigned),
	})
	assert.NilError(t, err)

	waitForEvents()

	requestID := resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID
	dbCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)

	signed, err := suite.Client.DB.TrustCenterNDARequest.Get(dbCtx, requestID)
	assert.NilError(t, err)
	assert.Assert(t, signed.AccessGrantID != nil)

	// put the request and the document back to how they were before access grants existed: no grant,
	// no grant flags on the document, and the tuple the signing used to write
	assert.NilError(t, suite.Client.DB.TrustCenterNDARequest.UpdateOneID(requestID).ClearAccessGrantID().Exec(dbCtx))
	assert.NilError(t, suite.Client.DB.AccessGrant.DeleteOneID(*signed.AccessGrantID).Exec(dbCtx))

	flags, _ := hooks.TrustCenterDocGrantTuples(protectedDoc)
	assert.Assert(t, len(flags) > 0)

	legacyTuple := fgax.GetTupleKey(fgax.TupleRequest{
		SubjectID:   authmanager.AnonTrustCenterJWTPrefix + requestID,
		SubjectType: "user",
		ObjectID:    trustCenter.ID,
		ObjectType:  "trust_center",
		Relation:    "nda_signed",
	})

	_, err = suite.Client.DB.Authz.WriteTupleKeys(dbCtx, []fgax.TupleKey{legacyTuple}, flags)
	assert.NilError(t, err)

	canOpen := func(ctx context.Context) bool {
		docResp, err := suite.Client.API.GetTrustCenterDocByID(ctx, protectedDoc.ID)
		assert.NilError(t, err)

		return docResp.TrustCenterDoc.OriginalFile != nil
	}

	requestCtx, _ := th.CreateAnonymousTrustCenterContextForSubject(trustCenter.ID, trustCenter.OwnerID, requestID, "")

	// the old tuple is honoured until the request is converted
	assert.Assert(t, canOpen(requestCtx))

	backfillCtx := auth.WithCaller(context.Background(), serveropts.BackfillCaller())

	assert.NilError(t, serveropts.BackfillAccessGrants(backfillCtx, suite.Client.DB))

	converted, err := suite.Client.DB.TrustCenterNDARequest.Get(dbCtx, requestID)
	assert.NilError(t, err)
	assert.Assert(t, converted.AccessGrantID != nil)
	assert.Check(t, is.Equal(enums.TrustCenterNDARequestStatusSigned, converted.Status))

	grant, err := suite.Client.DB.AccessGrant.Get(dbCtx, *converted.AccessGrantID)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(enums.AccessGrantStatusActive, grant.Status))
	assert.Check(t, is.Equal(enums.AccessGrantScopeAll, grant.Scope))
	assert.Check(t, is.Equal(converted.Email, grant.Email))
	assert.Check(t, is.Equal(trustCenter.ID, grant.TrustCenterID))
	assert.Check(t, is.Equal(trustCenter.OwnerID, grant.OwnerID))
	assert.Check(t, grant.AgreementRequired)
	assert.Check(t, grant.AgreementSignedAt != nil && converted.SignedAt != nil && grant.AgreementSignedAt.Equal(time.Time(*converted.SignedAt)))
	assert.Check(t, grant.GrantedAt != nil)

	grantCtx := th.CreateAccessGrantContext(trustCenter.ID, trustCenter.OwnerID, grant.ID)

	assert.Check(t, canOpen(grantCtx))
	assert.Check(t, !canOpen(requestCtx))

	t.Run("a second run changes nothing", func(t *testing.T) {
		assert.NilError(t, serveropts.BackfillAccessGrants(backfillCtx, suite.Client.DB))

		again, err := suite.Client.DB.TrustCenterNDARequest.Get(dbCtx, requestID)
		assert.NilError(t, err)
		assert.Assert(t, again.AccessGrantID != nil)
		assert.Check(t, is.Equal(grant.ID, *again.AccessGrantID))
		assert.Check(t, canOpen(grantCtx))
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}
