package graphapi_test

import (
	"context"
	"testing"
	"time"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/samber/lo"
	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestTemplateAnonymousTrustCenterAccess(t *testing.T) {
	t.Parallel()

	// two orgs each with a trust center and NDA template
	tcOrg1 := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	tcOrg2 := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())

	trustCenter1 := tcOrg1.TrustCenter
	trustCenter2 := tcOrg2.TrustCenter

	// a regular questionnaire template in org1 with no trust_center_id
	regularTemplate := (&th.TemplateBuilder{
		Client: suite.Client,
		Kind:   enums.TemplateKindQuestionnaire,
	}).MustNew(tcOrg1.Owner.UserCtx, t)

	// a questionnaire template linked to tc1 — accessible to tc1 anon users but not cross-org
	questionnaireTemplate := (&th.TemplateBuilder{
		Client:        suite.Client,
		Kind:          enums.TemplateKindQuestionnaire,
		TrustCenterID: trustCenter1.ID,
	}).MustNew(tcOrg1.Owner.UserCtx, t)

	anonCtxOrg1 := th.CreateAnonymousTrustCenterContext(trustCenter1.ID, trustCenter1.OwnerID)
	anonCtxOrg2 := th.CreateAnonymousTrustCenterContext(trustCenter2.ID, trustCenter2.OwnerID)

	testCases := []struct {
		name        string
		ctx         context.Context
		queryID     string
		expectedErr string
	}{
		{
			name:    "anon TC user can access NDA template for their trust center",
			ctx:     anonCtxOrg1,
			queryID: *tcOrg1.NDATemplateID,
		},
		{
			name:        "anon TC user cannot access regular org template (no trust_center_id)",
			ctx:         anonCtxOrg1,
			queryID:     regularTemplate.ID,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:        "anon TC user from org1 cannot access org2 NDA template",
			ctx:         anonCtxOrg1,
			queryID:     *tcOrg2.NDATemplateID,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:    "anon TC user can access questionnaire template linked to their trust center",
			ctx:     anonCtxOrg1,
			queryID: questionnaireTemplate.ID,
		},
		{
			name:        "anon TC user from org2 cannot access org1 questionnaire template",
			ctx:         anonCtxOrg2,
			queryID:     questionnaireTemplate.ID,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:    "org owner can access their NDA template",
			ctx:     tcOrg1.Owner.UserCtx,
			queryID: *tcOrg1.NDATemplateID,
		},
		{
			name:    "org owner can access regular org template",
			ctx:     tcOrg1.Owner.UserCtx,
			queryID: regularTemplate.ID,
		},
		{
			name:        "org2 owner cannot access org1 NDA template",
			ctx:         tcOrg2.Owner.UserCtx,
			queryID:     *tcOrg1.NDATemplateID,
			expectedErr: th.NotFoundErrorMsg,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := suite.Client.API.GetTemplateByID(tc.ctx, tc.queryID)
			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)
				return
			}

			assert.NilError(t, err)
			assert.Equal(t, tc.queryID, resp.Template.ID)
		})
	}

	t.Run("anon TC user list templates only returns their trust center templates", func(t *testing.T) {
		resp, err := suite.Client.API.GetAllTemplates(anonCtxOrg1)
		assert.NilError(t, err)
		// should see both NDA template and questionnaire template linked to tc1
		ids := make([]string, 0, len(resp.Templates.Edges))
		for _, edge := range resp.Templates.Edges {
			ids = append(ids, edge.Node.ID)
		}
		assert.Check(t, lo.Contains(ids, *tcOrg1.NDATemplateID), "anon TC user should see NDA template")
		assert.Check(t, lo.Contains(ids, questionnaireTemplate.ID), "anon TC user should see tc-linked questionnaire template")
		assert.Check(t, !lo.Contains(ids, regularTemplate.ID), "anon TC user should not see regular template without trust_center_id")
		assert.Check(t, !lo.Contains(ids, *tcOrg2.NDATemplateID), "anon TC user should not see org2 templates")
	})

	t.Run("anon TC user from org2 cannot see org1 templates in list", func(t *testing.T) {
		resp, err := suite.Client.API.GetAllTemplates(anonCtxOrg2)
		assert.NilError(t, err)
		for _, edge := range resp.Templates.Edges {
			assert.Check(t, edge.Node.ID != *tcOrg1.NDATemplateID, "org2 anon user should not see org1 NDA template")
			assert.Check(t, edge.Node.ID != regularTemplate.ID, "org2 anon user should not see org1 regular template")
			assert.Check(t, edge.Node.ID != questionnaireTemplate.ID, "org2 anon user should not see org1 questionnaire template")
		}
	})

	t.Run("org owner list templates sees all their templates", func(t *testing.T) {
		resp, err := suite.Client.API.GetAllTemplates(tcOrg1.Owner.UserCtx)
		assert.NilError(t, err)

		ids := make([]string, 0, len(resp.Templates.Edges))
		for _, edge := range resp.Templates.Edges {
			ids = append(ids, edge.Node.ID)
		}

		assert.Check(t, lo.Contains(ids, *tcOrg1.NDATemplateID), "org owner should see NDA template")
		assert.Check(t, lo.Contains(ids, regularTemplate.ID), "org owner should see regular template")
		assert.Check(t, lo.Contains(ids, questionnaireTemplate.ID), "org owner should see questionnaire template")
		assert.Check(t, !lo.Contains(ids, *tcOrg2.NDATemplateID), "org owner should not see other org NDA template")
	})

	th.CleanupOrganizationDataWithContext(tcOrg1.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(tcOrg2.Owner.UserCtx, t)
}

func TestSubscriberAnonymousTrustCenterAccess(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter

	subscriberEmail := gofakeit.Email()
	anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, subscriberEmail)

	// confirm create path works for anon TC users
	createResp, err := suite.Client.API.CreateSubscriber(anonCtx, testclient.CreateSubscriberInput{
		Email:         subscriberEmail,
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)
	assert.Equal(t, subscriberEmail, createResp.CreateSubscriber.Subscriber.Email)

	// a regular org subscriber for comparison
	orgSubscriber := (&th.SubscriberBuilder{Client: suite.Client}).MustNew(tcOrg.Owner.UserCtx, t)

	t.Run("anon TC user cannot list subscribers", func(t *testing.T) {
		_, err := suite.Client.API.GetAllSubscribers(anonCtx, nil, nil, nil, nil, nil)
		assert.Check(t, err != nil, "anon TC user should be denied from listing subscribers")
	})

	t.Run("anon TC user cannot get subscriber by email", func(t *testing.T) {
		_, err := suite.Client.API.GetSubscriberByEmail(anonCtx, subscriberEmail)
		assert.Check(t, err != nil, "anon TC user should not be able to read subscriber data")
	})

	t.Run("anon TC user cannot get org subscriber by email", func(t *testing.T) {
		_, err := suite.Client.API.GetSubscriberByEmail(anonCtx, orgSubscriber.Email)
		assert.Check(t, err != nil, "anon TC user should not be able to read org subscriber data")
	})

	t.Run("org owner can list subscribers", func(t *testing.T) {
		resp, err := suite.Client.API.GetAllSubscribers(tcOrg.Owner.UserCtx, nil, nil, nil, nil, nil)
		assert.NilError(t, err)
		assert.Check(t, len(resp.Subscribers.Edges) >= 1)
	})

	// org cleanup handles all subscriber deletion
	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestSubscriberAnonymousTrustCenterOnlyAcceptsEmail(t *testing.T) {
	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter

	subscriberEmail := gofakeit.Email()
	anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, subscriberEmail)

	resp, err := suite.Client.API.CreateSubscriber(anonCtx, testclient.CreateSubscriberInput{
		Email:         subscriberEmail,
		TrustCenterID: &trustCenter.ID,
	})
	assert.NilError(t, err)
	assert.Check(t, resp.CreateSubscriber.Subscriber.Email == subscriberEmail)
	assert.Check(t, !resp.CreateSubscriber.Subscriber.Active)

	testCases := []struct {
		name  string
		input testclient.CreateSubscriberInput
	}{
		{name: "verified email", input: testclient.CreateSubscriberInput{VerifiedEmail: new(true)}},
		{name: "verified phone", input: testclient.CreateSubscriberInput{VerifiedPhone: new(true)}},
		{name: "phone number", input: testclient.CreateSubscriberInput{PhoneNumber: new("+12025550123")}},
		{name: "tags", input: testclient.CreateSubscriberInput{Tags: []string{"injected"}}},
		{name: "user", input: testclient.CreateSubscriberInput{UserID: &th.SharedTestUser1.ID}},
		{name: "owner", input: testclient.CreateSubscriberInput{OwnerID: &th.SharedTestUser1.OrganizationID}},
	}

	for _, tc := range testCases {
		t.Run("anon TC user cannot set "+tc.name, func(t *testing.T) {
			tc.input.Email = gofakeit.Email()
			tc.input.TrustCenterID = &trustCenter.ID

			_, err := suite.Client.API.CreateSubscriber(anonCtx, tc.input)
			assert.ErrorContains(t, err, "not authorized")
		})
	}

	t.Run("anon TC user cannot bulk create subscribers", func(t *testing.T) {
		_, err := suite.Client.API.CreateBulkSubscriber(anonCtx, []*testclient.CreateSubscriberInput{
			{Email: gofakeit.Email(), TrustCenterID: &trustCenter.ID},
		})
		assert.ErrorContains(t, err, "not authorized")
	})

	t.Run("anon TC user cannot bulk create subscribers from csv", func(t *testing.T) {
		_, err := suite.Client.API.CreateBulkCSVSubscriber(anonCtx, *th.UploadFile(t, "testdata/uploads/emails.csv"))
		assert.ErrorContains(t, err, "not authorized")
	})

	t.Run("anon TC user cannot delete subscribers", func(t *testing.T) {
		_, err := suite.Client.API.DeleteSubscriber(anonCtx, subscriberEmail, &trustCenter.OwnerID)
		assert.ErrorContains(t, err, "not authorized")
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestTrustCenterNDARequestAnonymousAllowedFields(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	trustCenter := tcOrg.TrustCenter

	protectedDoc := (&th.TrustCenterDocBuilder{
		Client:        suite.Client,
		TrustCenterID: trustCenter.ID,
		Visibility:    enums.TrustCenterDocumentVisibilityProtected,
	}).MustNew(tcOrg.Owner.UserCtx, t)

	publicDoc := (&th.TrustCenterDocBuilder{
		Client:        suite.Client,
		TrustCenterID: trustCenter.ID,
		Visibility:    enums.TrustCenterDocumentVisibilityPubliclyVisible,
	}).MustNew(tcOrg.Owner.UserCtx, t)

	anonEmail := gofakeit.Email()
	anonCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, anonEmail)

	resp, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, testclient.CreateTrustCenterNDARequestInput{
		FirstName:         gofakeit.FirstName(),
		LastName:          gofakeit.LastName(),
		Email:             anonEmail,
		CompanyName:       new(gofakeit.Company()),
		Reason:            new("audit"),
		TrustCenterID:     &trustCenter.ID,
		AccessLevel:       new(enums.TrustCenterNDARequestAccessLevelLimited),
		TrustCenterDocIDs: []string{protectedDoc.ID},
	})
	assert.NilError(t, err)

	req := resp.CreateTrustCenterNDARequest.TrustCenterNDARequest
	assert.Check(t, req.AccessLevel != nil && *req.AccessLevel == enums.TrustCenterNDARequestAccessLevelLimited)

	// an anonymous create does not return the request id
	requestID := th.NDARequestID(tcOrg.Owner.UserCtx, t, trustCenter.ID, anonEmail)

	t.Run("a repeat for an email that has a request shows nothing of that request", func(t *testing.T) {
		otherCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, gofakeit.Email())
		submittedFirstName := gofakeit.FirstName()

		repeat, err := suite.Client.API.CreateTrustCenterNDARequest(otherCtx, testclient.CreateTrustCenterNDARequestInput{
			FirstName:     submittedFirstName,
			LastName:      gofakeit.LastName(),
			Email:         anonEmail,
			TrustCenterID: &trustCenter.ID,
		})
		assert.NilError(t, err)

		got := repeat.CreateTrustCenterNDARequest.TrustCenterNDARequest
		// neither reply carries an id, so a repeat cannot be told apart from a first request
		assert.Check(t, req.ID == "")
		assert.Check(t, got.ID == "")
		assert.Check(t, req.CreatedAt == nil)
		assert.Check(t, got.CreatedAt == nil)
		assert.Check(t, is.Equal(submittedFirstName, got.FirstName))
		assert.Check(t, got.CompanyName == nil)
		assert.Check(t, got.Reason == nil)
		assert.Check(t, got.AccessGrantID == nil)
		assert.Check(t, got.SignedAt == nil)
		assert.Check(t, got.Status != nil && *got.Status == enums.TrustCenterNDARequestStatusRequested)

		count, err := suite.Client.DB.TrustCenterNDARequest.Query().
			Where(trustcenterndarequest.TrustCenterID(trustCenter.ID), trustcenterndarequest.EmailEqualFold(anonEmail)).
			Count(th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB))
		assert.NilError(t, err)
		assert.Check(t, is.Equal(1, count))
	})

	t.Run("limited access without a document is rejected", func(t *testing.T) {
		_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, testclient.CreateTrustCenterNDARequestInput{
			CompanyName:   new("Test Company"),
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         gofakeit.Email(),
			TrustCenterID: &trustCenter.ID,
			AccessLevel:   new(enums.TrustCenterNDARequestAccessLevelLimited),
		})
		assert.ErrorContains(t, err, "limited access requires at least one document")
	})

	t.Run("a document that is not protected cannot be requested", func(t *testing.T) {
		_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, testclient.CreateTrustCenterNDARequestInput{
			CompanyName:       new("Test Company"),
			FirstName:         gofakeit.FirstName(),
			LastName:          gofakeit.LastName(),
			Email:             gofakeit.Email(),
			TrustCenterID:     &trustCenter.ID,
			TrustCenterDocIDs: []string{publicDoc.ID},
		})
		assert.ErrorContains(t, err, "cannot be granted individually")
	})

	t.Run("a document of another trust center cannot be requested", func(t *testing.T) {
		otherOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())

		otherDoc := (&th.TrustCenterDocBuilder{
			Client:        suite.Client,
			TrustCenterID: otherOrg.TrustCenter.ID,
			Visibility:    enums.TrustCenterDocumentVisibilityProtected,
		}).MustNew(otherOrg.Owner.UserCtx, t)

		_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, testclient.CreateTrustCenterNDARequestInput{
			CompanyName:       new("Test Company"),
			FirstName:         gofakeit.FirstName(),
			LastName:          gofakeit.LastName(),
			Email:             gofakeit.Email(),
			TrustCenterID:     &trustCenter.ID,
			TrustCenterDocIDs: []string{otherDoc.ID},
		})
		assert.Assert(t, err != nil)

		th.CleanupOrganizationDataWithContext(otherOrg.Owner.UserCtx, t)
	})

	t.Run("anon TC user gets the trust center from the JWT when omitted", func(t *testing.T) {
		omittedEmail := gofakeit.Email()
		omittedCtx, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter.ID, trustCenter.OwnerID, omittedEmail)

		resp, err := suite.Client.API.CreateTrustCenterNDARequest(omittedCtx, testclient.CreateTrustCenterNDARequestInput{
			CompanyName: new("Test Company"),
			FirstName:   gofakeit.FirstName(),
			LastName:    gofakeit.LastName(),
			Email:       omittedEmail,
		})
		assert.NilError(t, err)
		assert.Check(t, lo.FromPtr(resp.CreateTrustCenterNDARequest.TrustCenterNDARequest.TrustCenterID) == trustCenter.ID)
	})

	t.Run("anon TC user cannot use another trust center", func(t *testing.T) {
		_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, testclient.CreateTrustCenterNDARequestInput{
			CompanyName:   new("Test Company"),
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         gofakeit.Email(),
			TrustCenterID: new(ulids.New().String()),
		})
		assert.ErrorContains(t, err, "not authorized")
	})

	now := models.DateTime(time.Now())

	testCases := []struct {
		name  string
		input testclient.CreateTrustCenterNDARequestInput
	}{
		{name: "status", input: testclient.CreateTrustCenterNDARequestInput{CompanyName: new("Test Company"), Status: new(enums.TrustCenterNDARequestStatusRequested)}},
		{name: "approved at", input: testclient.CreateTrustCenterNDARequestInput{CompanyName: new("Test Company"), ApprovedAt: &now}},
		{name: "signed at", input: testclient.CreateTrustCenterNDARequestInput{CompanyName: new("Test Company"), SignedAt: &now}},
		{name: "approved by user", input: testclient.CreateTrustCenterNDARequestInput{CompanyName: new("Test Company"), ApprovedByUserID: &tcOrg.Owner.ID}},
		{name: "tags", input: testclient.CreateTrustCenterNDARequestInput{CompanyName: new("Test Company"), Tags: []string{"injected"}}},
	}

	for _, tc := range testCases {
		t.Run("anon TC user cannot set "+tc.name, func(t *testing.T) {
			tc.input.FirstName = gofakeit.FirstName()
			tc.input.LastName = gofakeit.LastName()
			tc.input.Email = gofakeit.Email()
			tc.input.TrustCenterID = &trustCenter.ID

			_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtx, tc.input)
			assert.ErrorContains(t, err, "not authorized")
		})
	}

	t.Run("anon TC user cannot bulk create NDA requests", func(t *testing.T) {
		_, err := suite.Client.API.CreateBulkTrustCenterNDARequest(anonCtx, []*testclient.CreateTrustCenterNDARequestInput{
			{FirstName: gofakeit.FirstName(), LastName: gofakeit.LastName(), Email: gofakeit.Email(), TrustCenterID: &trustCenter.ID},
		})
		assert.ErrorContains(t, err, "not authorized")
	})

	t.Run("anon TC user cannot bulk create NDA requests from csv", func(t *testing.T) {
		_, err := suite.Client.API.CreateBulkCSVTrustCenterNDARequest(anonCtx, *th.UploadFile(t, "testdata/uploads/emails.csv"))
		assert.ErrorContains(t, err, "not authorized")
	})

	t.Run("anon TC user cannot bulk delete NDA requests", func(t *testing.T) {
		_, err := suite.Client.API.DeleteBulkTrustCenterNDARequest(anonCtx, []string{requestID})
		assert.ErrorContains(t, err, "not authorized")

		_, err = suite.Client.API.GetTrustCenterNDARequestByID(tcOrg.Owner.UserCtx, requestID)
		assert.NilError(t, err)
	})

	t.Run("anon TC user cannot delete NDA requests", func(t *testing.T) {
		_, err := suite.Client.API.DeleteTrustCenterNDARequest(anonCtx, requestID)
		assert.ErrorContains(t, err, "not authorized")

		_, err = suite.Client.API.GetTrustCenterNDARequestByID(tcOrg.Owner.UserCtx, requestID)
		assert.NilError(t, err)
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

func TestTrustCenterNDARequestAnonymousDataIsolation(t *testing.T) {
	t.Parallel()

	tcOrg1 := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	tcOrg2 := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())

	trustCenter1 := tcOrg1.TrustCenter
	trustCenter2 := tcOrg2.TrustCenter

	anonEmail1 := gofakeit.Email()
	anonEmail2 := gofakeit.Email()
	anonCtxOrg1, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter1.ID, trustCenter1.OwnerID, anonEmail1)
	anonCtxOrg2, _ := th.CreateAnonymousTrustCenterContextWithEmail(trustCenter2.ID, trustCenter2.OwnerID, anonEmail2)

	_, err := suite.Client.API.CreateTrustCenterNDARequest(anonCtxOrg1, testclient.CreateTrustCenterNDARequestInput{
		CompanyName:   new("Test Company"),
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         anonEmail1,
		TrustCenterID: &trustCenter1.ID,
	})
	assert.NilError(t, err)

	_, err = suite.Client.API.CreateTrustCenterNDARequest(anonCtxOrg2, testclient.CreateTrustCenterNDARequestInput{
		CompanyName:   new("Test Company"),
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         anonEmail2,
		TrustCenterID: &trustCenter2.ID,
	})
	assert.NilError(t, err)

	// an anonymous create does not return the request id
	ndaID1 := th.NDARequestID(tcOrg1.Owner.UserCtx, t, trustCenter1.ID, anonEmail1)
	ndaID2 := th.NDARequestID(tcOrg2.Owner.UserCtx, t, trustCenter2.ID, anonEmail2)

	t.Run("anon TC user from org1 cannot retrieve own NDA request by ID", func(t *testing.T) {
		_, err := suite.Client.API.GetTrustCenterNDARequestByID(anonCtxOrg1, ndaID1)
		assert.Check(t, err != nil, "anon TC user should not be able to read NDA requests")
	})

	t.Run("anon TC user from org1 cannot retrieve org2 NDA request by ID", func(t *testing.T) {
		_, err := suite.Client.API.GetTrustCenterNDARequestByID(anonCtxOrg1, ndaID2)
		assert.Check(t, err != nil, "anon TC user should not be able to read other org NDA requests")
	})

	t.Run("anon TC user cannot list NDA requests", func(t *testing.T) {
		_, err := suite.Client.API.GetAllTrustCenterNDARequests(anonCtxOrg1, nil, nil, nil, nil, nil)
		assert.Check(t, err != nil, "anon TC user should be denied from listing NDA requests")
	})

	t.Run("anon TC user from org2 cannot list NDA requests", func(t *testing.T) {
		_, err := suite.Client.API.GetAllTrustCenterNDARequests(anonCtxOrg2, nil, nil, nil, nil, nil)
		assert.Check(t, err != nil, "anon TC user should be denied from listing NDA requests")
	})

	t.Run("org1 owner can retrieve org1 NDA request", func(t *testing.T) {
		resp, err := suite.Client.API.GetTrustCenterNDARequestByID(tcOrg1.Owner.UserCtx, ndaID1)
		assert.NilError(t, err)
		assert.Equal(t, ndaID1, resp.TrustCenterNDARequest.ID)
	})

	t.Run("org2 owner cannot retrieve org1 NDA request", func(t *testing.T) {
		_, err := suite.Client.API.GetTrustCenterNDARequestByID(tcOrg2.Owner.UserCtx, ndaID1)
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	})

	t.Run("org1 owner list sees only their NDA requests", func(t *testing.T) {
		resp, err := suite.Client.API.GetAllTrustCenterNDARequests(tcOrg1.Owner.UserCtx, nil, nil, nil, nil, nil)
		assert.NilError(t, err)

		ids := make([]string, 0, len(resp.TrustCenterNdaRequests.Edges))
		for _, edge := range resp.TrustCenterNdaRequests.Edges {
			ids = append(ids, edge.Node.ID)
		}

		assert.Check(t, lo.Contains(ids, ndaID1), "org1 owner should see org1 NDA request")
		assert.Check(t, !lo.Contains(ids, ndaID2), "org1 owner should not see org2 NDA request")
	})

	th.CleanupOrganizationDataWithContext(tcOrg1.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(tcOrg2.Owner.UserCtx, t)
}

func TestControlAnonymousTrustCenterAccess(t *testing.T) {
	t.Parallel()

	tcOrg1 := th.CreateFreshOrgWithTrustCenter(t)
	tcOrg2 := th.CreateFreshOrgWithTrustCenter(t)

	org1DBCtx := th.SetInternalContext(tcOrg1.Owner.UserCtx, suite.Client.DB)
	org2DBCtx := th.SetInternalContext(tcOrg2.Owner.UserCtx, suite.Client.DB)

	// public TC control for org1
	tcControl1, err := suite.Client.DB.Control.Create().
		SetRefCode("OTS-TC-" + ulids.New().String()).
		SetTitle("Public TC Control Org1").
		SetSource(enums.ControlSourceUserDefined).
		SetIsTrustCenterControl(true).
		SetOwnerID(tcOrg1.OrganizationID).
		Save(org1DBCtx)
	assert.NilError(t, err)

	_, err = suite.Client.API.UpdateControl(tcOrg1.Owner.UserCtx, tcControl1.ID, testclient.UpdateControlInput{
		TrustCenterVisibility: new(enums.TrustCenterControlVisibilityPubliclyVisible),
	})
	assert.NilError(t, err)

	// private (not publicly visible) TC control for org1 — anon users must not see this
	tcControlPrivate, err := suite.Client.DB.Control.Create().
		SetRefCode("OTS-TC-" + ulids.New().String()).
		SetTitle("Private TC Control Org1").
		SetSource(enums.ControlSourceUserDefined).
		SetIsTrustCenterControl(true).
		SetOwnerID(tcOrg1.OrganizationID).
		Save(org1DBCtx)
	assert.NilError(t, err)

	// public TC control for org2 — org1 anon users must not see this
	tcControl2, err := suite.Client.DB.Control.Create().
		SetRefCode("OTS-TC-" + ulids.New().String()).
		SetTitle("Public TC Control Org2").
		SetSource(enums.ControlSourceUserDefined).
		SetIsTrustCenterControl(true).
		SetOwnerID(tcOrg2.OrganizationID).
		Save(org2DBCtx)
	assert.NilError(t, err)

	_, err = suite.Client.API.UpdateControl(tcOrg2.Owner.UserCtx, tcControl2.ID, testclient.UpdateControlInput{
		TrustCenterVisibility: new(enums.TrustCenterControlVisibilityPubliclyVisible),
	})
	assert.NilError(t, err)

	// regular non-TC compliance control for org1 — must never be visible to anon TC users
	regularControl, err := suite.Client.DB.Control.Create().
		SetRefCode("REG-" + ulids.New().String()).
		SetTitle("Regular Compliance Control Org1").
		SetSource(enums.ControlSourceUserDefined).
		SetOwnerID(tcOrg1.OrganizationID).
		Save(org1DBCtx)
	assert.NilError(t, err)

	systemControl, err := suite.Client.DB.Control.Create().
		SetRefCode("SYS-TC-" + ulids.New().String()).
		SetTitle("System Owned Public TC Control").
		SetSource(enums.ControlSourceUserDefined).
		SetIsTrustCenterControl(true).
		SetSystemOwned(true).
		SetTrustCenterVisibility(enums.TrustCenterControlVisibilityPubliclyVisible).
		Save(th.SharedSystemAdminUser.UserCtx)
	assert.NilError(t, err)
	assert.Check(t, systemControl.OwnerID == "")
	t.Cleanup(func() {
		(&th.Cleanup[*generated.ControlDeleteOne]{Client: suite.Client.DB.Control, ID: systemControl.ID}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)
	})

	anonCtxOrg1 := th.CreateAnonymousTrustCenterContext(tcOrg1.TrustCenter.ID, tcOrg1.OrganizationID)
	anonCtxOrg2 := th.CreateAnonymousTrustCenterContext(tcOrg2.TrustCenter.ID, tcOrg2.OrganizationID)

	// GetTrustCenterControlByID: minimal query (no org-member edges) — anon TC users should succeed
	tcControlTestCases := []struct {
		name        string
		ctx         context.Context
		queryID     string
		expectedErr string
	}{
		{
			name:    "anon TC user (org1) can see publicly visible TC control via TC query",
			ctx:     anonCtxOrg1,
			queryID: tcControl1.ID,
		},
		{
			name:        "anon TC user (org1) cannot see private TC control via TC query",
			ctx:         anonCtxOrg1,
			queryID:     tcControlPrivate.ID,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:        "anon TC user (org1) cannot see org2 TC control via TC query",
			ctx:         anonCtxOrg1,
			queryID:     tcControl2.ID,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:        "anon TC user (org1) cannot see non-TC compliance control via TC query",
			ctx:         anonCtxOrg1,
			queryID:     regularControl.ID,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:        "anon TC user (org2) cannot see org1 TC control via TC query",
			ctx:         anonCtxOrg2,
			queryID:     tcControl1.ID,
			expectedErr: th.NotFoundErrorMsg,
		},
		{
			name:    "anon TC user (org2) can see their own publicly visible TC control via TC query",
			ctx:     anonCtxOrg2,
			queryID: tcControl2.ID,
		},
		{
			name:    "org1 owner can see all their controls",
			ctx:     tcOrg1.Owner.UserCtx,
			queryID: regularControl.ID,
		},
		{
			name:        "anon TC user (org1) cannot see system owned public TC control via TC query",
			ctx:         anonCtxOrg1,
			queryID:     systemControl.ID,
			expectedErr: th.NotFoundErrorMsg,
		},
	}

	for _, tc := range tcControlTestCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := suite.Client.API.GetTrustCenterControlByID(tc.ctx, tc.queryID)
			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)
				return
			}

			assert.NilError(t, err)
			assert.Equal(t, tc.queryID, resp.Control.ID)
		})
	}

	// GetControlByID: full query (loads standard, subcontrols edges) — anon TC users should get not found
	// because resolving org-member-only edges fails for anon callers
	t.Run("anon TC user (org1) cannot use full GetControlByID query", func(t *testing.T) {
		_, err := suite.Client.API.GetControlByID(anonCtxOrg1, tcControl1.ID)
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	})

	t.Run("anon TC user (org1) list controls only includes their org public TC controls", func(t *testing.T) {
		resp, err := suite.Client.API.GetTrustCenterControls(anonCtxOrg1)
		assert.NilError(t, err)

		ids := make([]string, 0, len(resp.Controls.Edges))
		for _, edge := range resp.Controls.Edges {
			ids = append(ids, edge.Node.ID)
		}

		assert.Check(t, lo.Contains(ids, tcControl1.ID), "anon TC user should see publicly visible TC control")
		assert.Check(t, !lo.Contains(ids, tcControlPrivate.ID), "anon TC user should not see private TC control")
		assert.Check(t, !lo.Contains(ids, tcControl2.ID), "anon TC user should not see org2 TC controls")
		assert.Check(t, !lo.Contains(ids, regularControl.ID), "anon TC user should not see non-TC compliance controls")
		assert.Check(t, !lo.Contains(ids, systemControl.ID), "anon TC user should not see system owned TC controls")
	})

	t.Run("anon TC user (org2) list controls only includes org2 public TC controls", func(t *testing.T) {
		resp, err := suite.Client.API.GetTrustCenterControls(anonCtxOrg2)
		assert.NilError(t, err)

		ids := make([]string, 0, len(resp.Controls.Edges))
		for _, edge := range resp.Controls.Edges {
			ids = append(ids, edge.Node.ID)
		}

		assert.Check(t, lo.Contains(ids, tcControl2.ID), "org2 anon TC user should see org2 publicly visible TC control")
		assert.Check(t, !lo.Contains(ids, tcControl1.ID), "org2 anon TC user should not see org1 TC controls")
		assert.Check(t, !lo.Contains(ids, regularControl.ID), "org2 anon TC user should not see org1 non-TC controls")
	})

	th.CleanupOrganizationDataWithContext(tcOrg1.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(tcOrg2.Owner.UserCtx, t)
}

func TestAnonymousTrustCenterDeniedWithoutScope(t *testing.T) {
	tcOrg := th.CreateFreshOrgWithTrustCenter(t)

	anonCtx := generated.NewContext(th.CreateAnonymousTrustCenterContext(tcOrg.TrustCenter.ID, tcOrg.OrganizationID), suite.Client.DB)

	testCases := []struct {
		name string
		ids  func(context.Context) ([]string, error)
	}{
		{
			name: "program",
			ids:  suite.Client.DB.Program.Query().IDs,
		},
		{
			name: "evidence",
			ids:  suite.Client.DB.Evidence.Query().IDs,
		},
		{
			name: "risk",
			ids:  suite.Client.DB.Risk.Query().IDs,
		},
		{
			name: "trust center watermark config",
			ids:  suite.Client.DB.TrustCenterWatermarkConfig.Query().IDs,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.ids(anonCtx)
			assert.ErrorContains(t, err, "anonymous trust center access not allowed")
		})
	}

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}
