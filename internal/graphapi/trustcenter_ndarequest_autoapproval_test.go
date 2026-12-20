//go:build test

package graphapi_test

import (
	"context"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/samber/lo"
	"gotest.tools/v3/assert"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"

	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
)

func TestNDAAutoApprovalRules(t *testing.T) {
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	freshOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())

	defer th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
	defer th.CleanupOrganizationDataWithContext(freshOrg.Owner.UserCtx, t)

	const (
		approvedDomain    = "theopenlane.io"
		blockedDomain     = "microsoft.com"
		org2ContactDomain = "github.com"
		freeDomain        = "gmail.com"
		disposableDomain  = "mailinator.com"
		allowedDomain     = "stripe.com"
		unmatchedDomain   = "gitlab.com"
		companyDomain     = "cloudflare.com"
		unknownDomain     = "atlassian.com"
	)

	approvedEmail := gofakeit.LetterN(12) + "@" + approvedDomain
	blockedEmail := gofakeit.LetterN(12) + "@" + blockedDomain
	gmailEmail := gofakeit.LetterN(12) + "@" + freeDomain
	workEmail := gofakeit.LetterN(12) + "@" + freeDomain
	inactiveContactEmail := gofakeit.LetterN(12) + "@" + approvedDomain
	disposableContactEmail := gofakeit.LetterN(12) + "@" + disposableDomain
	contactInOrg2 := gofakeit.LetterN(12) + "@" + org2ContactDomain
	matchingContactEmail := gofakeit.LetterN(12) + "@" + approvedDomain
	restrictedContactEmail := gofakeit.LetterN(12) + "@" + approvedDomain

	requests := make([]*testclient.CreateTrustCenterNDARequestInput, 0, 3)
	for _, email := range []string{
		gofakeit.LetterN(12) + "@" + approvedDomain,
		gofakeit.LetterN(12) + "@" + freeDomain,
		gofakeit.LetterN(12) + "@" + disposableDomain,
	} {
		requests = append(requests, &testclient.CreateTrustCenterNDARequestInput{
			TrustCenterID: &tcOrg.TrustCenter.ID,
			FirstName:     gofakeit.FirstName(),
			LastName:      gofakeit.LastName(),
			Email:         email,
			Status:        new(enums.TrustCenterNDARequestStatusApproved),
		})
	}

	_, err := suite.Client.API.CreateBulkTrustCenterNDARequest(tcOrg.Owner.UserCtx, requests)
	assert.NilError(t, err)

	_, err = suite.Client.API.CreateTrustCenterNDARequest(freshOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		TrustCenterID: &freshOrg.TrustCenter.ID,
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         gofakeit.LetterN(12) + "@" + org2ContactDomain,
		Status:        new(enums.TrustCenterNDARequestStatusApproved),
	})
	assert.NilError(t, err)

	// seed contacts for the first org
	contacts := make([]*testclient.CreateContactInput, 0, 5)
	for _, email := range []string{
		approvedEmail,
		blockedEmail,
		gmailEmail,
		workEmail,
		disposableContactEmail,
		matchingContactEmail,
		restrictedContactEmail,
	} {
		contacts = append(contacts, &testclient.CreateContactInput{
			Email:   new(email),
			OwnerID: &tcOrg.OrganizationID,
		})
	}
	_, err = suite.Client.API.CreateBulkContact(tcOrg.Owner.UserCtx, contacts)
	assert.NilError(t, err)

	_, err = suite.Client.API.CreateContact(tcOrg.Owner.UserCtx, testclient.CreateContactInput{
		Email:   &inactiveContactEmail,
		OwnerID: &tcOrg.OrganizationID,
		Status:  new(enums.UserStatusInactive),
	})
	assert.NilError(t, err)

	// create this in the second org, will be needed for cross org isolation tests to make sure
	// contacts do not approve across orgs
	_, err = suite.Client.API.CreateContact(freshOrg.Owner.UserCtx, testclient.CreateContactInput{
		Email:   &contactInOrg2,
		OwnerID: &freshOrg.OrganizationID,
	})
	assert.NilError(t, err)

	setting, err := tcOrg.TrustCenter.QuerySetting().Only(tcOrg.Owner.UserCtx)
	assert.NilError(t, err)

	setupListener, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, hooks.NDAAutoApprovalListeners())
	assert.NilError(t, err)

	defer setupListener.Teardown()

	// make anonCtx to verify we can still send nda requests via anon
	anonCtx := th.CreateAnonymousTrustCenterContext(tcOrg.TrustCenter.ID, tcOrg.OrganizationID)

	tests := []struct {
		ctx           context.Context
		name          string
		email         string
		options       models.TrustCenterNDARequestSetting
		initialStatus *enums.TrustCenterNDARequestStatus
		status        enums.TrustCenterNDARequestStatus
	}{
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "work email only rule block free contact domain",
			email: gofakeit.LetterN(12) + "@" + freeDomain,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly:            true,
				ApproveFromContactDomain: true,
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "work email only rule blocks free domain from existing nda request",
			email: gofakeit.LetterN(12) + "@" + freeDomain,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly:                    true,
				ApproveFromExistingRequestDomain: true,
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   anonCtx,
			name:  "domain whitelisted",
			email: gofakeit.LetterN(12) + "@" + allowedDomain,
			options: models.TrustCenterNDARequestSetting{
				UseDomainAllowlist: true,
				DomainAllowlist: []string{
					allowedDomain,
				},
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "work email rule does not bypass role restriction",
			email: "support@" + allowedDomain,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly: true,
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "role email rule alone cannot auto approve",
			email: "sales@" + allowedDomain,
			options: models.TrustCenterNDARequestSetting{
				AllowRoleAccount: true,
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "work email restriction alone cannot auto approve",
			email: gofakeit.LetterN(12) + "@" + companyDomain,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly: true,
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "auto approval does not match and fallback to needing approval",
			email: gofakeit.LetterN(12) + "@" + unmatchedDomain,
			options: models.TrustCenterNDARequestSetting{
				UseDomainAllowlist:      true,
				DomainAllowlist:         []string{},
				ManualApprovalOnFailure: true,
			},
			status: enums.TrustCenterNDARequestStatusNeedsApproval,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "existing approved domain from a previous nda request",
			email: gofakeit.LetterN(12) + "@" + approvedDomain,
			options: models.TrustCenterNDARequestSetting{
				ApproveFromExistingRequestDomain: true,
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "partial domain match is declined",
			email: gofakeit.LetterN(12) + "@openlane.io",
			options: models.TrustCenterNDARequestSetting{
				ApproveFromExistingRequestDomain: true,
				ApproveFromContactDomain:         true,
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "approved request in another organization is excluded",
			email: gofakeit.LetterN(12) + "@" + org2ContactDomain,
			options: models.TrustCenterNDARequestSetting{
				ApproveFromExistingRequestDomain: true,
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "existing approved free domain is allowed",
			email: gofakeit.LetterN(12) + "@" + freeDomain,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly:                    false,
				ApproveFromExistingRequestDomain: true,
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "contact matches so gets approved",
			email: approvedEmail,
			options: models.TrustCenterNDARequestSetting{
				ApproveIfContactExists: true,
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "contact domain matches so gets approved",
			email: gofakeit.LetterN(12) + "@" + approvedDomain,
			options: models.TrustCenterNDARequestSetting{
				ApproveFromContactDomain: true,
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "another organization contact is excluded",
			email: contactInOrg2,
			options: models.TrustCenterNDARequestSetting{
				ApproveIfContactExists:   true,
				ApproveFromContactDomain: true,
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "free contact domain match is approved",
			email: gofakeit.LetterN(12) + "@" + freeDomain,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly:            false,
				ApproveFromContactDomain: true,
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "allowlisted free domain approves before work email restriction",
			email: gofakeit.LetterN(12) + "@" + freeDomain,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly:      true,
				UseDomainAllowlist: true,
				DomainAllowlist: []string{
					freeDomain,
				},
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "work email setting rejects disposable provider",
			email: gofakeit.LetterN(12) + "@" + disposableDomain,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly: true,
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "blocklist overrides exact contact match",
			email: blockedEmail,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly:          true,
				ApproveIfContactExists: true,
				UseDomainBlocklist:     true,
				DomainBlocklist: []string{
					blockedDomain,
				},
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "existing contact match approves before work email restriction",
			email: workEmail,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly:          true,
				ApproveIfContactExists: true,
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "inactive contact does not auto approve the request",
			email: inactiveContactEmail,
			options: models.TrustCenterNDARequestSetting{
				ApproveIfContactExists: true,
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "domain blocklist overrides the allowlist",
			email: gofakeit.LetterN(12) + "@" + allowedDomain,
			options: models.TrustCenterNDARequestSetting{
				WorkEmailOnly:      true,
				UseDomainAllowlist: true,
				DomainAllowlist: []string{
					allowedDomain,
				},
				UseDomainBlocklist: true,
				DomainBlocklist: []string{
					allowedDomain,
				},
			},
			status: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "exact contact match is approved",
			email: matchingContactEmail,
			options: models.TrustCenterNDARequestSetting{
				ApproveIfContactExists: true,
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "existing approved domain allowed",
			email: gofakeit.LetterN(12) + "@" + approvedDomain,
			options: models.TrustCenterNDARequestSetting{
				ApproveFromExistingRequestDomain: true,
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "exact contact match approves before email restrictions are evaluated",
			email: restrictedContactEmail,
			options: models.TrustCenterNDARequestSetting{
				AllowDisposableEmail:    true,
				AllowRoleAccount:        true,
				WorkEmailOnly:           true,
				ApproveIfContactExists:  true,
				ManualApprovalOnFailure: true,
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "contact domain match approves",
			email: gofakeit.LetterN(12) + "@" + approvedDomain,
			options: models.TrustCenterNDARequestSetting{
				ApproveFromContactDomain: true,
				ManualApprovalOnFailure:  true,
			},
			status: enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:     tcOrg.Owner.UserCtx,
			name:    "role account declined without a matching rule",
			email:   "support@" + unmatchedDomain,
			options: models.TrustCenterNDARequestSetting{},
			status:  enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "created with requested status should be approved",
			email: gofakeit.LetterN(12) + "@" + allowedDomain,
			options: models.TrustCenterNDARequestSetting{
				UseDomainAllowlist: true,
				DomainAllowlist:    []string{allowedDomain},
			},
			initialStatus: new(enums.TrustCenterNDARequestStatusRequested),
			status:        enums.TrustCenterNDARequestStatusApproved,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "created with declined status should stay declined",
			email: gofakeit.LetterN(12) + "@" + allowedDomain,
			options: models.TrustCenterNDARequestSetting{
				UseDomainAllowlist: true,
				DomainAllowlist:    []string{allowedDomain},
			},
			initialStatus: new(enums.TrustCenterNDARequestStatusDeclined),
			status:        enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			ctx:   tcOrg.Owner.UserCtx,
			name:  "created with signed status should stay signed",
			email: gofakeit.LetterN(12) + "@" + allowedDomain,
			options: models.TrustCenterNDARequestSetting{
				UseDomainBlocklist: true,
				DomainBlocklist:    []string{allowedDomain},
			},
			initialStatus: new(enums.TrustCenterNDARequestStatusSigned),
			status:        enums.TrustCenterNDARequestStatusSigned,
		},
	}

	for _, tt := range tests {

		t.Run(tt.name, func(t *testing.T) {

			// update each test run with our new config
			_, err := suite.Client.API.UpdateTrustCenterSetting(tcOrg.Owner.UserCtx, setting.ID, testclient.UpdateTrustCenterSettingInput{
				NdaApprovalRequired: new(true),
				EnableAutoApproval:  new(true),
				AutoApprovalRules:   &tt.options,
			}, nil, nil, nil, nil, nil, nil)
			assert.NilError(t, err)

			input := testclient.CreateTrustCenterNDARequestInput{
				TrustCenterID: &tcOrg.TrustCenter.ID,
				FirstName:     gofakeit.FirstName(),
				LastName:      gofakeit.LastName(),
				Email:         tt.email,
				Status:        tt.initialStatus,
			}

			resp, err := suite.Client.API.CreateTrustCenterNDARequest(tt.ctx, input)
			assert.NilError(t, err)

			req := resp.CreateTrustCenterNDARequest.TrustCenterNDARequest

			initialStatus := enums.TrustCenterNDARequestStatusRequested
			if tt.initialStatus != nil {
				initialStatus = lo.FromPtr(tt.initialStatus)
			}

			assert.Equal(t, *req.Status, initialStatus)
			assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))

			// approval is decided when the requester opens the link sent to their address
			if initialStatus == enums.TrustCenterNDARequestStatusRequested {
				th.ConfirmAccessRequest(tcOrg.Owner.UserCtx, t, tcOrg.TrustCenter.ID, tcOrg.TrustCenter.OwnerID, tt.email)
				assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))
			}

			// an anonymous create does not return the request id
			result, err := suite.Client.API.GetTrustCenterNDARequestByID(tcOrg.Owner.UserCtx, th.NDARequestID(tcOrg.Owner.UserCtx, t, tcOrg.TrustCenter.ID, tt.email))
			assert.NilError(t, err)

			assert.Equal(t, *result.TrustCenterNDARequest.Status, tt.status)
			assert.Assert(t, result.TrustCenterNDARequest.AutoApproved != nil)
		})
	}
}

func TestNDAAutoApproval_Update(t *testing.T) {
	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())
	defer th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)

	listener, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, hooks.NDAAutoApprovalListeners())
	assert.NilError(t, err)

	defer listener.Teardown()

	// create a contact and set up a simple approval rule against matching contacts
	contact := (&th.ContactBuilder{Client: suite.Client}).MustNew(tcOrg.Owner.UserCtx, t)

	_, err = suite.Client.API.UpdateTrustCenterSetting(tcOrg.Owner.UserCtx, tcOrg.TrustCenter.Edges.Setting.ID, testclient.UpdateTrustCenterSettingInput{
		NdaApprovalRequired: new(true),
		EnableAutoApproval:  new(true),
		AutoApprovalRules: &models.TrustCenterNDARequestSetting{
			ApproveIfContactExists:  true,
			ManualApprovalOnFailure: true,
		},
	}, nil, nil, nil, nil, nil, nil)
	assert.NilError(t, err)

	autoApprovedRequest, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		TrustCenterID: &tcOrg.TrustCenter.ID,
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         contact.Email,
	})
	assert.NilError(t, err)
	assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))

	th.ConfirmAccessRequest(tcOrg.Owner.UserCtx, t, tcOrg.TrustCenter.ID, tcOrg.TrustCenter.OwnerID, contact.Email)
	assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))

	request, err := suite.Client.API.GetTrustCenterNDARequestByID(tcOrg.Owner.UserCtx, autoApprovedRequest.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID)
	assert.NilError(t, err)
	assert.Equal(t, *request.TrustCenterNDARequest.Status, enums.TrustCenterNDARequestStatusApproved)

	// make a new email address that should fail surely because it does not exists as a contact
	email := gofakeit.LetterN(12) + "@theopenlane.io"
	unmatched, err := suite.Client.API.CreateTrustCenterNDARequest(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterNDARequestInput{
		TrustCenterID: &tcOrg.TrustCenter.ID,
		FirstName:     gofakeit.FirstName(),
		LastName:      gofakeit.LastName(),
		Email:         email,
	})
	assert.NilError(t, err)
	assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))

	th.ConfirmAccessRequest(tcOrg.Owner.UserCtx, t, tcOrg.TrustCenter.ID, tcOrg.TrustCenter.OwnerID, email)
	assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))

	requestID := unmatched.CreateTrustCenterNDARequest.TrustCenterNDARequest.ID

	unmatchedRequest, err := suite.Client.API.GetTrustCenterNDARequestByID(tcOrg.Owner.UserCtx, requestID)
	assert.NilError(t, err)
	assert.Equal(t, *unmatchedRequest.TrustCenterNDARequest.Status, enums.TrustCenterNDARequestStatusNeedsApproval)
	assert.Assert(t, unmatchedRequest.TrustCenterNDARequest.AutoApproved != nil)
	assert.Assert(t, !*unmatchedRequest.TrustCenterNDARequest.AutoApproved)

	// now add the email again so we can update the nda request
	(&th.ContactBuilder{Client: suite.Client, Email: email}).MustNew(tcOrg.Owner.UserCtx, t)

	_, err = suite.Client.API.UpdateTrustCenterNDARequest(tcOrg.Owner.UserCtx, requestID, testclient.UpdateTrustCenterNDARequestInput{
		Status: new(enums.TrustCenterNDARequestStatusRequested),
	})
	assert.NilError(t, err)
	assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))

	th.ConfirmAccessRequest(tcOrg.Owner.UserCtx, t, tcOrg.TrustCenter.ID, tcOrg.TrustCenter.OwnerID, email)
	assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))

	result, err := suite.Client.API.GetTrustCenterNDARequestByID(tcOrg.Owner.UserCtx, requestID)
	assert.NilError(t, err)
	assert.Equal(t, *result.TrustCenterNDARequest.Status, enums.TrustCenterNDARequestStatusApproved)
	assert.Assert(t, result.TrustCenterNDARequest.AutoApproved != nil)
	assert.Assert(t, *result.TrustCenterNDARequest.AutoApproved)
}
