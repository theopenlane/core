package graphapi_test

import (
	"context"
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessevent"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
)

// trustCenterManagerRole is the functional role that manages the trust center
const trustCenterManagerRole = "trust_center_manager"

// TestQueryAccessEvents covers who can read the access events of an organization
func TestQueryAccessEvents(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithAllUserTypes())
	otherOrg := th.CreateFreshOrgWithTrustCenter(t)

	internalCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)
	eventID := ulids.New().String()

	// access events are only written from the access events queue as an internal caller
	assert.NilError(t, suite.Client.DB.AccessEvent.Create().
		SetOwnerID(tcOrg.OrganizationID).
		SetTrustCenterID(tcOrg.TrustCenter.ID).
		SetEventID(eventID).
		SetAction(enums.AccessEventActionDownload).
		SetSubjectEmail(gofakeit.Email()).
		Exec(internalCtx))

	testCases := []struct {
		name          string
		ctx           context.Context
		expectedCount int
		errorMsg      string
	}{
		{name: "owner", ctx: tcOrg.Owner.UserCtx, expectedCount: 1},
		{name: "super admin", ctx: tcOrg.SuperAdmin.UserCtx, expectedCount: 1},
		{name: "member with the trust center manager role", ctx: suite.OrgMemberWithFunctionalRoles(t, *tcOrg.Owner, trustCenterManagerRole).UserCtx, expectedCount: 1},
		{name: "another organization", ctx: otherOrg.Owner.UserCtx},
		{name: "admin", ctx: tcOrg.Admin.UserCtx, errorMsg: th.NotAuthorizedErrorMsg},
		{name: "member", ctx: tcOrg.Member.UserCtx, errorMsg: th.NotAuthorizedErrorMsg},
	}

	for _, tc := range testCases {
		t.Run("Query "+tc.name, func(t *testing.T) {
			events, err := suite.Client.DB.AccessEvent.Query().
				Where(accessevent.EventID(eventID)).
				All(tc.ctx)
			if tc.errorMsg != "" {
				assert.ErrorContains(t, err, tc.errorMsg)
				assert.Check(t, is.Len(events, 0))

				return
			}

			assert.NilError(t, err)
			assert.Check(t, is.Len(events, tc.expectedCount))
		})
	}

	t.Run("an owner cannot write an access event", func(t *testing.T) {
		err := suite.Client.DB.AccessEvent.Create().
			SetOwnerID(tcOrg.OrganizationID).
			SetEventID(ulids.New().String()).
			SetAction(enums.AccessEventActionDownload).
			Exec(tcOrg.Owner.UserCtx)
		assert.Assert(t, err != nil)
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(otherOrg.Owner.UserCtx, t)
}
