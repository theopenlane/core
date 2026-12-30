package graphapi_test

import (
	"context"
	"testing"

	"github.com/samber/lo"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"github.com/theopenlane/entx/history"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"

	"github.com/theopenlane/core/v2/internal/ent/generated/group"
	"github.com/theopenlane/core/v2/internal/ent/generated/groupmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/program"
	"github.com/theopenlane/core/v2/internal/ent/generated/programmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/usersetting"
	"github.com/theopenlane/core/v2/internal/ent/historygenerated/orgmembershiphistory"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
)

func TestQueryOrgMembers(t *testing.T) {
	t.Parallel()

	localTestOrg := suite.SeedFreshOrgUsers(t)
	org1Member := localTestOrg.Member
	anonymousContext := th.CreateAnonymousTrustCenterContext(ulids.New().String(), localTestOrg.Owner.OrganizationID)

	pm := (&th.ProgramMemberBuilder{Client: suite.Client}).MustNew(localTestOrg.Owner.UserCtx, t)

	childOrg := (&th.OrganizationBuilder{Client: suite.Client, ParentOrgID: localTestOrg.Owner.OrganizationID}).MustNew(localTestOrg.Owner.UserCtx, t)

	childReqCtx := auth.NewTestContextWithOrgID(localTestOrg.Owner.ID, childOrg.ID)

	(&th.OrgMemberBuilder{Client: suite.Client}).MustNew(childReqCtx, t)
	(&th.OrgMemberBuilder{Client: suite.Client, UserID: org1Member.ID}).MustNew(childReqCtx, t)

	testCases := []struct {
		name                string
		queryID             string
		deleteProgramMember bool
		whereInput          *testclient.OrgMembershipWhereInput
		client              *testclient.TestClient
		ctx                 context.Context
		expectedLen         int
		expectErr           bool
	}{
		{
			name:        "happy path, get org members by org id",
			queryID:     localTestOrg.Owner.OrganizationID,
			client:      suite.Client.API,
			ctx:         localTestOrg.Owner.UserCtx,
			expectedLen: 6,
		},
		{
			name:        "happy path, get org members by org id, member",
			queryID:     localTestOrg.Owner.OrganizationID,
			client:      suite.Client.API,
			ctx:         localTestOrg.Member.UserCtx,
			expectedLen: 6,
		},
		{
			name:        "happy path, get org members by org id, auditor",
			queryID:     localTestOrg.Owner.OrganizationID,
			client:      suite.Client.API,
			ctx:         localTestOrg.Auditor.UserCtx,
			expectedLen: 6,
		},
		{
			name:        "happy path, get org with parent members based on context",
			client:      suite.Client.API,
			ctx:         childReqCtx,
			expectedLen: 7, // 2 from child org, 5 from parent org because we dedupe plus the program member
		},
		{
			name:    "where input, get members in program",
			queryID: localTestOrg.Owner.OrganizationID,
			client:  suite.Client.API,
			ctx:     localTestOrg.Owner.UserCtx,
			whereInput: &testclient.OrgMembershipWhereInput{
				HasUserWith: []*testclient.UserWhereInput{
					{
						HasProgramMembershipsWith: []*testclient.ProgramMembershipWhereInput{
							{
								ProgramID: &pm.ProgramID,
							},
						},
					},
				},
			},
			expectedLen: 2, // owner and program member
		},
		{
			name:    "where input, get members not in program",
			queryID: localTestOrg.Owner.OrganizationID,
			client:  suite.Client.API,
			ctx:     localTestOrg.Owner.UserCtx,
			whereInput: &testclient.OrgMembershipWhereInput{
				Not: &testclient.OrgMembershipWhereInput{
					HasUserWith: []*testclient.UserWhereInput{
						{
							HasProgramMembershipsWith: []*testclient.ProgramMembershipWhereInput{
								{
									ProgramID: &pm.ProgramID,
								},
							},
						},
					},
				},
			},
			expectedLen: 4,
		},
		{
			name:                "where input, get members in program, after deleting a member",
			deleteProgramMember: true,
			queryID:             localTestOrg.Owner.OrganizationID,
			client:              suite.Client.API,
			ctx:                 localTestOrg.Owner.UserCtx,
			whereInput: &testclient.OrgMembershipWhereInput{
				HasUserWith: []*testclient.UserWhereInput{
					{
						HasProgramMembershipsWith: []*testclient.ProgramMembershipWhereInput{
							{
								ProgramID: &pm.ProgramID,
							},
						},
					},
				},
			},
			expectedLen: 1, // only the owner remains
		},
		{
			name:        "happy path, get org with parent members using org ID, only direct members will be returned",
			queryID:     childOrg.ID,
			client:      suite.Client.API,
			ctx:         childReqCtx,
			expectedLen: 2, // only child org members will be returned
		},
		{
			name:        "no access",
			queryID:     localTestOrg.Owner.OrganizationID,
			client:      suite.Client.API,
			ctx:         th.SharedTestUser2.UserCtx,
			expectedLen: 0,
			expectErr:   false, // no org members returned
		},
		{
			name:      "no access, anonymous user",
			queryID:   localTestOrg.Owner.OrganizationID,
			client:    suite.Client.API,
			ctx:       anonymousContext,
			expectErr: true,
		},
		{
			name:        "invalid-id",
			queryID:     "tacos-for-dinner",
			client:      suite.Client.API,
			ctx:         localTestOrg.Owner.UserCtx,
			expectedLen: 0,
			expectErr:   false, // no org members returned
		},
	}

	for _, tc := range testCases {
		t.Run("Get "+tc.name, func(t *testing.T) {
			if tc.deleteProgramMember {
				// delete the program member to test the where input
				_, err := tc.client.DeleteProgramMembership(tc.ctx, pm.ID)
				assert.NilError(t, err)
			}

			orgID := tc.queryID

			if tc.whereInput == nil {
				tc.whereInput = &testclient.OrgMembershipWhereInput{}
			}

			if orgID != "" {
				tc.whereInput.OrganizationID = &orgID
			}

			resp, err := tc.client.GetOrgMembersByOrgID(tc.ctx, tc.whereInput)

			if tc.expectErr {
				assert.Assert(t, err != nil)
				assert.Check(t, is.Len(resp.OrgMemberships.Edges, 0))
				return
			}

			assert.NilError(t, err)

			if tc.expectedLen == 0 {
				assert.Check(t, is.Len(resp.OrgMemberships.Edges, 0))

				return
			}

			assert.Assert(t, resp != nil)
			assert.Check(t, is.Len(resp.OrgMemberships.Edges, tc.expectedLen))

			// no org role set, so should return empty array
			assert.Check(t, is.Len(resp.OrgMemberships.Edges[0].Node.AdditionalRoles, 0))
		})
	}

	ownerSeesHistory, err := suite.Client.DB.HistoryClient.OrgMembershipHistory.Query().
		Where(orgmembershiphistory.OrganizationID(localTestOrg.Owner.OrganizationID)).
		Exist(history.WithContext(localTestOrg.Owner.UserCtx))
	assert.NilError(t, err)
	assert.Check(t, ownerSeesHistory)

	otherOrgSeesHistory, err := suite.Client.DB.HistoryClient.OrgMembershipHistory.Query().
		Where(orgmembershiphistory.OrganizationID(localTestOrg.Owner.OrganizationID)).
		Exist(history.WithContext(th.SharedTestUser2.UserCtx))
	assert.NilError(t, err)
	assert.Check(t, !otherOrgSeesHistory)

	// delete created org
	th.CleanupOrganizationDataWithContext(localTestOrg.Owner.UserCtx, t)
}

func TestQueryOrgMembersWithAdditionalRoles(t *testing.T) {
	t.Parallel()

	localTestOrg := suite.SeedFreshOrgUsers(t)
	org1Member := localTestOrg.Member

	// add policy manager and trust center manager role
	suite.AddFunctionalRoleForUser(localTestOrg.Owner.UserCtx, t, org1Member.ID, localTestOrg.Owner.OrganizationID, []string{"policy_manager", "trust_center_manager"})
	testCases := []struct {
		name                  string
		whereInput            *testclient.OrgMembershipWhereInput
		client                *testclient.TestClient
		ctx                   context.Context
		expectErr             bool
		expectAdditionalRoles bool
	}{
		{
			name: "happy path, get org member with additional roles",
			whereInput: &testclient.OrgMembershipWhereInput{
				UserID: &org1Member.ID,
			},
			client:                suite.Client.API,
			ctx:                   localTestOrg.Owner.UserCtx,
			expectAdditionalRoles: true,
		},
		{
			name: "happy path, get org auditor has no additional roles",
			whereInput: &testclient.OrgMembershipWhereInput{
				UserID: &localTestOrg.Auditor.ID,
			},
			client:                suite.Client.API,
			ctx:                   localTestOrg.Owner.UserCtx,
			expectAdditionalRoles: false,
		},
	}

	for _, tc := range testCases {
		t.Run("Get "+tc.name, func(t *testing.T) {
			if tc.whereInput == nil {
				tc.whereInput = &testclient.OrgMembershipWhereInput{}
			}

			resp, err := tc.client.GetOrgMembersByOrgID(tc.ctx, tc.whereInput)

			if tc.expectErr {
				assert.Assert(t, err != nil)
				assert.Assert(t, is.Nil(resp))
				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)

			assert.Assert(t, is.Len(resp.OrgMemberships.Edges, 1))

			if tc.expectAdditionalRoles {
				assert.Check(t, is.Len(resp.OrgMemberships.Edges[0].Node.AdditionalRoles, 2))
				assert.Check(t, is.Contains(resp.OrgMemberships.Edges[0].Node.AdditionalRoles, "Policy Manager"))
				assert.Check(t, is.Contains(resp.OrgMemberships.Edges[0].Node.AdditionalRoles, "Trust Center Manager"))
			} else {
				assert.Check(t, is.Len(resp.OrgMemberships.Edges[0].Node.AdditionalRoles, 0))
			}
		})
	}

	// delete created org
	th.CleanupOrganizationDataWithContext(localTestOrg.Owner.UserCtx, t)
}

func TestMutationCreateOrgMembersDenied(t *testing.T) {
	t.Parallel()

	org := suite.SeedFreshOrgUsers(t)
	t.Cleanup(func() { th.CleanupOrganizationDataWithContext(org.Owner.UserCtx, t) })

	testCases := []struct {
		name     string
		ctx      context.Context
		role     enums.Role
		emptyOrg bool
	}{
		{
			name: "owner cannot add member",
			ctx:  org.Owner.UserCtx,
			role: enums.RoleMember,
		},
		{
			name: "owner cannot add super admin",
			ctx:  org.Owner.UserCtx,
			role: enums.RoleSuperAdmin,
		},
		{
			name: "super admin cannot add admin",
			ctx:  org.SuperAdmin.UserCtx,
			role: enums.RoleAdmin,
		},
		{
			name: "admin cannot add member",
			ctx:  org.Admin.UserCtx,
			role: enums.RoleMember,
		},
		{
			name: "member cannot add member",
			ctx:  org.Member.UserCtx,
			role: enums.RoleMember,
		},
		{
			name:     "owner cannot add member with an empty organization id",
			ctx:      org.Owner.UserCtx,
			role:     enums.RoleMember,
			emptyOrg: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			target := (&th.UserBuilder{Client: suite.Client}).MustNew(org.Owner.UserCtx, t)

			orgID := org.Owner.OrganizationID
			if tc.emptyOrg {
				orgID = ""
			}

			input := testclient.CreateOrgMembershipInput{
				OrganizationID: orgID,
				UserID:         target.ID,
				Role:           &tc.role,
			}

			_, err := suite.Client.API.AddUserToOrgWithRole(tc.ctx, input)
			assert.ErrorContains(t, err, th.NotFoundErrorMsg)

			_, err = suite.Client.API.CreateBulkOrgMembers(tc.ctx, []*testclient.CreateOrgMembershipInput{&input})
			assert.ErrorContains(t, err, th.NotFoundErrorMsg)

			exists, err := suite.Client.DB.OrgMembership.Query().
				Where(
					orgmembership.OrganizationID(org.Owner.OrganizationID),
					orgmembership.UserID(target.ID),
				).
				Exist(auth.WithInternalCrossOrgContext(context.Background()))
			assert.NilError(t, err)
			assert.Check(t, !exists)
		})
	}

	t.Run("system admin can add member", func(t *testing.T) {
		target := (&th.UserBuilder{Client: suite.Client}).MustNew(org.Owner.UserCtx, t)

		resp, err := suite.Client.API.AddUserToOrgWithRole(th.SharedSystemAdminUser.UserCtx, testclient.CreateOrgMembershipInput{
			OrganizationID: org.Owner.OrganizationID,
			UserID:         target.ID,
			Role:           &enums.RoleAdmin,
		})
		assert.NilError(t, err)
		assert.Check(t, is.Equal(target.ID, resp.CreateOrgMembership.OrgMembership.UserID))
		assert.Check(t, is.Equal(org.Owner.OrganizationID, resp.CreateOrgMembership.OrgMembership.OrganizationID))
		assert.Check(t, is.Equal(enums.RoleAdmin, resp.CreateOrgMembership.OrgMembership.Role))
	})
}

func TestMutationUpdateOrgMembers(t *testing.T) {
	// create another user for this test
	// so it doesn't interfere with the other tests
	t.Parallel()

	localTestOrg := suite.SeedOrgOwner(t)

	om := (&th.OrgMemberBuilder{Client: suite.Client}).MustNew(localTestOrg.Owner.UserCtx, t)
	orgMembers, err := suite.Client.API.GetOrgMembersByOrgID(localTestOrg.Owner.UserCtx, &testclient.OrgMembershipWhereInput{
		OrganizationID: &localTestOrg.Owner.OrganizationID,
	})
	assert.NilError(t, err)

	testUserOrgMember := ""

	for _, edge := range orgMembers.OrgMemberships.Edges {
		if edge.Node.UserID == localTestOrg.Owner.ID {
			testUserOrgMember = edge.Node.ID
			break
		}
	}

	testCases := []struct {
		name        string
		orgMemberID string
		role        enums.Role
		errMsg      string
	}{
		{
			name:        "happy path, update to admin from member",
			orgMemberID: om.ID,
			role:        enums.RoleAdmin,
		},
		{
			name:        "happy path, update to member from admin",
			orgMemberID: om.ID,
			role:        enums.RoleMember,
		},
		{
			name:        "update to same role",
			orgMemberID: om.ID,
			role:        enums.RoleMember,
		},
		{
			name:        "update self from admin to member, not allowed",
			orgMemberID: testUserOrgMember,
			role:        enums.RoleMember,
			errMsg:      hooks.ErrOrgOwnerCannotBeUpdated.Error(),
		},
		{
			name:        "invalid role",
			orgMemberID: testUserOrgMember,
			role:        enums.RoleInvalid,
			errMsg:      "not a valid OrgMembershipRole",
		},
	}

	for _, tc := range testCases {
		t.Run("Get "+tc.name, func(t *testing.T) {
			input := testclient.UpdateOrgMembershipInput{
				Role: &tc.role,
			}

			resp, err := suite.Client.API.UpdateUserRoleInOrg(localTestOrg.Owner.UserCtx, tc.orgMemberID, input)

			if tc.errMsg != "" {
				assert.ErrorContains(t, err, tc.errMsg)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			assert.Check(t, is.Equal(tc.role, resp.UpdateOrgMembership.OrgMembership.Role))
		})
	}

	// delete created org members
	th.CleanupOrganizationDataWithContext(localTestOrg.Owner.UserCtx, t)
}

func TestMutationUpdateOrgMemberRole(t *testing.T) {
	t.Parallel()

	org := suite.SeedFreshOrgUsers(t)

	user := suite.UserBuilder(context.Background(), t)
	suite.AddUserToOrganization(org.Owner.UserCtx, t, &user, enums.RoleMember, org.Owner.OrganizationID)

	roleUpdateMember, err := suite.Client.DB.OrgMembership.Query().
		Where(
			orgmembership.OrganizationID(org.Owner.OrganizationID),
			orgmembership.UserID(user.ID),
		).
		Only(auth.WithInternalCrossOrgContext(context.Background()))
	assert.NilError(t, err)

	ownerMember, err := suite.Client.DB.OrgMembership.Query().
		Where(
			orgmembership.OrganizationID(org.Owner.OrganizationID),
			orgmembership.UserID(org.Owner.ID),
		).
		Only(auth.WithInternalCrossOrgContext(context.Background()))
	assert.NilError(t, err)

	cases := []struct {
		name        string
		ctx         context.Context
		orgMemberID string
		role        enums.Role
		errMsg      string
	}{
		{
			name:        "admin can update member to admin",
			ctx:         org.Admin.UserCtx,
			orgMemberID: roleUpdateMember.ID,
			role:        enums.RoleAdmin,
		},
		{
			name:        "admin cannot update member to super admin",
			ctx:         org.Admin.UserCtx,
			orgMemberID: roleUpdateMember.ID,
			role:        enums.RoleSuperAdmin,
			errMsg:      th.NotAuthorizedErrorMsg,
		},
		{
			name:        "member cannot update admin to member",
			ctx:         org.Member.UserCtx,
			orgMemberID: roleUpdateMember.ID,
			role:        enums.RoleMember,
			errMsg:      th.NotAuthorizedErrorMsg,
		},
		{
			name:        "owner role cannot be changed directly",
			ctx:         org.Admin.UserCtx,
			orgMemberID: ownerMember.ID,
			role:        enums.RoleAdmin,
			errMsg:      hooks.ErrOrgOwnerCannotBeUpdated.Error(),
		},
		{
			name:        "owner role cannot be assigned directly",
			ctx:         org.Owner.UserCtx,
			orgMemberID: roleUpdateMember.ID,
			role:        enums.RoleOwner,
			errMsg:      hooks.ErrOrgOwnerCannotBeUpdated.Error(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := testclient.UpdateOrgMembershipInput{
				Role: &tc.role,
			}

			resp, err := suite.Client.API.UpdateUserRoleInOrg(tc.ctx, tc.orgMemberID, input)

			if tc.errMsg != "" {
				assert.ErrorContains(t, err, tc.errMsg)
				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			assert.Check(t, is.Equal(tc.role, resp.UpdateOrgMembership.OrgMembership.Role))
		})
	}

	th.CleanupOrganizationDataWithContext(org.Owner.UserCtx, t)
}

func TestMutationBulkUpdateOrgMemberRole(t *testing.T) {
	t.Parallel()

	org := suite.SeedFreshOrgUsers(t)

	user1 := suite.UserBuilder(context.Background(), t)
	user2 := suite.UserBuilder(context.Background(), t)

	suite.AddUserToOrganization(org.Owner.UserCtx, t, &user1, enums.RoleMember, org.Owner.OrganizationID)
	suite.AddUserToOrganization(org.Owner.UserCtx, t, &user2, enums.RoleMember, org.Owner.OrganizationID)

	currentMembers, err := suite.Client.DB.OrgMembership.Query().
		Where(
			orgmembership.OrganizationID(org.Owner.OrganizationID),
			orgmembership.UserIDIn(user1.ID, user2.ID),
		).
		All(auth.WithInternalCrossOrgContext(context.Background()))
	assert.NilError(t, err)
	assert.Check(t, is.Len(currentMembers, 2))

	ids := make([]string, len(currentMembers))
	for i, member := range currentMembers {
		ids[i] = member.ID
	}

	adminRole := enums.RoleAdmin

	input := testclient.UpdateOrgMembershipInput{
		Role: &adminRole,
	}

	resp, err := suite.Client.API.UpdateBulkOrgMemberRoles(org.Admin.UserCtx, ids, input)
	assert.NilError(t, err)
	assert.Assert(t, resp != nil)
	assert.Check(t, is.Len(resp.UpdateBulkOrgMembership.UpdatedIDs, len(ids)))
	assert.Check(t, is.Len(resp.UpdateBulkOrgMembership.OrgMemberships, len(ids)))

	updatedMembers, err := suite.Client.DB.OrgMembership.Query().
		Where(orgmembership.IDIn(ids...)).
		All(auth.WithInternalCrossOrgContext(context.Background()))
	assert.NilError(t, err)

	for _, member := range updatedMembers {
		assert.Check(t, is.Equal(enums.RoleAdmin, member.Role))
	}

	ownerMember, err := suite.Client.DB.OrgMembership.Query().
		Where(
			orgmembership.OrganizationID(org.Owner.OrganizationID),
			orgmembership.UserID(org.Owner.ID),
		).
		Only(auth.WithInternalCrossOrgContext(context.Background()))
	assert.NilError(t, err)

	memberRole := enums.RoleMember
	input.Role = &memberRole

	ownerResp, err := suite.Client.API.UpdateBulkOrgMemberRoles(org.Admin.UserCtx, []string{ownerMember.ID}, input)
	assert.NilError(t, err)
	assert.Assert(t, ownerResp != nil)
	assert.Check(t, is.Len(ownerResp.UpdateBulkOrgMembership.UpdatedIDs, 0))
	assert.Check(t, is.Len(ownerResp.UpdateBulkOrgMembership.OrgMemberships, 0))

	ownerMember, err = suite.Client.DB.OrgMembership.Query().
		Where(orgmembership.ID(ownerMember.ID)).
		Only(auth.WithInternalCrossOrgContext(context.Background()))
	assert.NilError(t, err)
	assert.Check(t, is.Equal(enums.RoleOwner, ownerMember.Role))

	th.CleanupOrganizationDataWithContext(org.Owner.UserCtx, t)
}

func TestMutationDeleteOrgMembers(t *testing.T) {
	t.Parallel()

	localTestOrg := suite.SeedOrgOwner(t)

	om := (&th.OrgMemberBuilder{Client: suite.Client}).MustNew(localTestOrg.Owner.UserCtx, t)
	adminOrgMember := (&th.OrgMemberBuilder{Client: suite.Client, Role: string(enums.RoleAdmin)}).MustNew(localTestOrg.Owner.UserCtx, t)

	// create admin user context
	adminUserCtx := auth.NewTestContextWithOrgID(adminOrgMember.UserID, localTestOrg.Owner.OrganizationID)

	resp, err := suite.Client.API.RemoveUserFromOrg(localTestOrg.Owner.UserCtx, om.ID)

	assert.NilError(t, err)
	assert.Assert(t, resp != nil)
	assert.Check(t, is.Equal(om.ID, resp.DeleteOrgMembership.DeletedID))

	// make sure the user default org is not set to the deleted org
	suite.assertDefaultOrgUpdate(localTestOrg.Owner.UserCtx, t, om.UserID, om.OrganizationID, false)

	// re-adding the user to the org should succeed since the org membership
	// is deleted and the managed group is properly cleaned up
	reAdded := (&th.OrgMemberBuilder{Client: suite.Client, UserID: om.UserID, Role: enums.RoleAdmin.String()}).MustNew(localTestOrg.Owner.UserCtx, t)
	assert.Assert(t, reAdded != nil)

	// cant remove self from org and owners cannot be removed
	orgMembers, err := suite.Client.API.GetOrgMembersByOrgID(localTestOrg.Owner.UserCtx, &testclient.OrgMembershipWhereInput{
		OrganizationID: &localTestOrg.Owner.OrganizationID,
	})
	assert.NilError(t, err)

	for _, edge := range orgMembers.OrgMemberships.Edges {
		// cannot delete self
		if edge.Node.UserID == th.SharedAdminUser.ID {
			_, err := suite.Client.API.RemoveUserFromOrg(adminUserCtx, edge.Node.ID)
			assert.ErrorContains(t, err, th.NotAuthorizedErrorMsg)
		}

		// organization owner cannot be deleted
		if edge.Node.UserID == localTestOrg.Owner.ID {
			_, err = suite.Client.API.RemoveUserFromOrg(adminUserCtx, edge.Node.ID)
			assert.ErrorContains(t, err, "organization owner cannot be deleted")
			break
		}
	}

	th.CleanupOrganizationDataWithContext(localTestOrg.Owner.UserCtx, t)
}

func TestMutationLeaveOrganization(t *testing.T) {
	t.Parallel()

	currentOrg := suite.SeedOrgOwner(t)
	orgToLeave := suite.SeedOrgOwner(t)

	member := (&th.OrgMemberBuilder{Client: suite.Client, UserID: currentOrg.Owner.ID}).MustNew(orgToLeave.Owner.UserCtx, t)

	resp, err := suite.Client.API.LeaveOrganization(currentOrg.Owner.UserCtx, orgToLeave.Owner.OrganizationID)

	assert.NilError(t, err)
	assert.Assert(t, resp != nil)
	assert.Check(t, is.Equal(member.ID, resp.LeaveOrganization.DeletedID))

	members, err := suite.Client.API.GetOrgMembersByOrgID(orgToLeave.Owner.UserCtx, &testclient.OrgMembershipWhereInput{
		OrganizationID: &orgToLeave.Owner.OrganizationID,
		UserID:         &currentOrg.Owner.ID,
	})
	assert.NilError(t, err)
	assert.Assert(t, members != nil)
	assert.Check(t, is.Len(members.OrgMemberships.Edges, 0))

	suite.assertDefaultOrgUpdate(currentOrg.Owner.UserCtx, t, currentOrg.Owner.ID, orgToLeave.Owner.OrganizationID, false)

	th.CleanupOrganizationDataWithContext(currentOrg.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(orgToLeave.Owner.UserCtx, t)
}

func TestMutationLeaveOrganizationPreservesOtherOrgMemberships(t *testing.T) {
	t.Parallel()

	currentOrg := suite.SeedOrgOwner(t)
	orgToLeave := suite.SeedOrgOwner(t)

	userID := currentOrg.Owner.ID

	(&th.OrgMemberBuilder{Client: suite.Client, UserID: userID}).MustNew(orgToLeave.Owner.UserCtx, t)

	// creating a program adds the creator as a program admin, giving the user a
	// program membership in the org they are staying in
	(&th.ProgramBuilder{Client: suite.Client}).MustNew(currentOrg.Owner.UserCtx, t)

	// the user should be a member of the managed groups in both orgs
	groupsBefore := suite.countOrgScopedGroupMemberships(t, userID, currentOrg.Owner.OrganizationID)
	assert.Check(t, groupsBefore > 0)

	programsBefore := suite.countOrgScopedProgramMemberships(t, userID, currentOrg.Owner.OrganizationID)
	assert.Check(t, programsBefore > 0)

	assert.Check(t, suite.countOrgScopedGroupMemberships(t, userID, orgToLeave.Owner.OrganizationID) > 0)

	resp, err := suite.Client.API.LeaveOrganization(currentOrg.Owner.UserCtx, orgToLeave.Owner.OrganizationID)
	assert.NilError(t, err)
	assert.Assert(t, resp != nil)

	// memberships in the org the user left should be removed
	assert.Check(t, is.Equal(0, suite.countOrgScopedGroupMemberships(t, userID, orgToLeave.Owner.OrganizationID)))
	assert.Check(t, is.Equal(0, suite.countOrgScopedProgramMemberships(t, userID, orgToLeave.Owner.OrganizationID)))

	// memberships in every other org must be left intact
	assert.Check(t, is.Equal(groupsBefore, suite.countOrgScopedGroupMemberships(t, userID, currentOrg.Owner.OrganizationID)))
	assert.Check(t, is.Equal(programsBefore, suite.countOrgScopedProgramMemberships(t, userID, currentOrg.Owner.OrganizationID)))

	// the user must specifically still be in the system managed groups of the org they stayed in
	suite.assertManagedGroupMembership(t, userID, currentOrg.Owner.OrganizationID, hooks.AdminsGroup)
	suite.assertManagedGroupMembership(t, userID, currentOrg.Owner.OrganizationID, hooks.AllMembersGroup)

	th.CleanupOrganizationDataWithContext(currentOrg.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(orgToLeave.Owner.UserCtx, t)
}

func TestMutationDeleteOrgMembersPreservesOtherOrgMemberships(t *testing.T) {
	t.Parallel()

	homeOrg := suite.SeedOrgOwner(t)
	otherOrg := suite.SeedOrgOwner(t)

	userID := homeOrg.Owner.ID

	member := (&th.OrgMemberBuilder{Client: suite.Client, UserID: userID}).MustNew(otherOrg.Owner.UserCtx, t)

	groupsBefore := suite.countOrgScopedGroupMemberships(t, userID, homeOrg.Owner.OrganizationID)
	assert.Assert(t, groupsBefore > 0)

	// the other org's owner removes the user from their org
	resp, err := suite.Client.API.RemoveUserFromOrg(otherOrg.Owner.UserCtx, member.ID)
	assert.NilError(t, err)
	assert.Assert(t, resp != nil)

	// memberships in the org the user was removed from should be gone
	assert.Check(t, is.Equal(0, suite.countOrgScopedGroupMemberships(t, userID, otherOrg.Owner.OrganizationID)))

	// memberships in the user's other org must be left intact
	assert.Check(t, is.Equal(groupsBefore, suite.countOrgScopedGroupMemberships(t, userID, homeOrg.Owner.OrganizationID)))
	suite.assertManagedGroupMembership(t, userID, homeOrg.Owner.OrganizationID, hooks.AdminsGroup)
	suite.assertManagedGroupMembership(t, userID, homeOrg.Owner.OrganizationID, hooks.AllMembersGroup)

	th.CleanupOrganizationDataWithContext(homeOrg.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(otherOrg.Owner.UserCtx, t)
}

func TestMutationDeleteOrganizationPreservesOtherOrgMemberships(t *testing.T) {
	t.Parallel()

	homeOrg := suite.SeedOrgOwner(t)
	orgToDelete := suite.SeedOrgOwner(t)

	userID := homeOrg.Owner.ID

	(&th.OrgMemberBuilder{Client: suite.Client, UserID: userID}).MustNew(orgToDelete.Owner.UserCtx, t)

	groupsBefore := suite.countOrgScopedGroupMemberships(t, userID, homeOrg.Owner.OrganizationID)
	assert.Assert(t, groupsBefore > 0)
	assert.Check(t, suite.countOrgScopedGroupMemberships(t, userID, orgToDelete.Owner.OrganizationID) > 0)

	// delete the entire organization the user is a member of
	resp, err := suite.Client.API.DeleteOrganization(orgToDelete.Owner.UserCtx, orgToDelete.Owner.OrganizationID)
	assert.NilError(t, err)
	assert.Assert(t, resp != nil)

	// the deleted org's own groups and memberships are removed asynchronously by the
	// organization cascade delete listener, so only the cross-org invariant is asserted here:
	// memberships in the user's other org must be left intact
	assert.Check(t, is.Equal(groupsBefore, suite.countOrgScopedGroupMemberships(t, userID, homeOrg.Owner.OrganizationID)))
	suite.assertManagedGroupMembership(t, userID, homeOrg.Owner.OrganizationID, hooks.AdminsGroup)
	suite.assertManagedGroupMembership(t, userID, homeOrg.Owner.OrganizationID, hooks.AllMembersGroup)

	th.CleanupOrganizationDataWithContext(homeOrg.Owner.UserCtx, t)
}

func TestMutationDeleteBulkOrgMembers(t *testing.T) {
	t.Parallel()

	homeOrg := suite.SeedOrgOwner(t)
	bulkOrg := suite.SeedOrgOwner(t)

	crossOrgUserID := homeOrg.Owner.ID

	// user with a membership in another org, to verify bulk removal stays org-scoped
	crossOrgMember := (&th.OrgMemberBuilder{Client: suite.Client, UserID: crossOrgUserID}).MustNew(bulkOrg.Owner.UserCtx, t)

	otherMember := (&th.OrgMemberBuilder{Client: suite.Client}).MustNew(bulkOrg.Owner.UserCtx, t)

	ownerMembershipID, err := suite.Client.DB.OrgMembership.Query().
		Where(
			orgmembership.OrganizationID(bulkOrg.Owner.OrganizationID),
			orgmembership.UserID(bulkOrg.Owner.ID),
		).
		OnlyID(auth.WithInternalCrossOrgContext(context.Background()))
	assert.NilError(t, err)

	homeGroupsBefore := suite.countOrgScopedGroupMemberships(t, crossOrgUserID, homeOrg.Owner.OrganizationID)
	assert.Assert(t, homeGroupsBefore > 0)
	assert.Check(t, suite.countOrgScopedGroupMemberships(t, crossOrgUserID, bulkOrg.Owner.OrganizationID) > 0)
	assert.Check(t, suite.countOrgScopedGroupMemberships(t, otherMember.UserID, bulkOrg.Owner.OrganizationID) > 0)

	resp, err := suite.Client.API.RemoveBulkUsersFromOrg(bulkOrg.Owner.UserCtx, []string{
		crossOrgMember.ID,
		otherMember.ID,
		ownerMembershipID,
	})
	assert.NilError(t, err)
	assert.Assert(t, resp != nil)

	// the two regular members are removed, the owner is protected
	assert.Check(t, is.Contains(resp.DeleteBulkOrgMembership.DeletedIDs, crossOrgMember.ID))
	assert.Check(t, is.Contains(resp.DeleteBulkOrgMembership.DeletedIDs, otherMember.ID))
	assert.Check(t, is.Contains(resp.DeleteBulkOrgMembership.NotDeletedIDs, ownerMembershipID))
	assert.Check(t, resp.DeleteBulkOrgMembership.Error != nil)

	// group memberships in the bulk org are cleaned up for the removed members
	assert.Check(t, is.Equal(0, suite.countOrgScopedGroupMemberships(t, crossOrgUserID, bulkOrg.Owner.OrganizationID)))
	assert.Check(t, is.Equal(0, suite.countOrgScopedGroupMemberships(t, otherMember.UserID, bulkOrg.Owner.OrganizationID)))

	// the owner keeps their memberships in the bulk org
	assert.Check(t, suite.countOrgScopedGroupMemberships(t, bulkOrg.Owner.ID, bulkOrg.Owner.OrganizationID) > 0)

	// memberships in the removed user's other org must be left intact
	assert.Check(t, is.Equal(homeGroupsBefore, suite.countOrgScopedGroupMemberships(t, crossOrgUserID, homeOrg.Owner.OrganizationID)))
	suite.assertManagedGroupMembership(t, crossOrgUserID, homeOrg.Owner.OrganizationID, hooks.AdminsGroup)
	suite.assertManagedGroupMembership(t, crossOrgUserID, homeOrg.Owner.OrganizationID, hooks.AllMembersGroup)

	th.CleanupOrganizationDataWithContext(homeOrg.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(bulkOrg.Owner.UserCtx, t)
}

func TestMutationLeaveOrganizationReassignsDefaultOrgToMemberOrg(t *testing.T) {
	t.Parallel()

	user := suite.SeedOrgOwner(t)
	orgToLeave := suite.SeedOrgOwner(t)

	userID := user.Owner.ID

	(&th.OrgMemberBuilder{Client: suite.Client, UserID: userID}).MustNew(orgToLeave.Owner.UserCtx, t)

	// make the org they are about to leave their default org
	internalCtx := auth.WithInternalCrossOrgContext(context.Background())
	_, err := suite.Client.DB.UserSetting.Update().
		Where(usersetting.UserID(userID)).
		SetDefaultOrgID(orgToLeave.Owner.OrganizationID).
		Save(internalCtx)
	assert.NilError(t, err)

	resp, err := suite.Client.API.LeaveOrganization(user.Owner.UserCtx, orgToLeave.Owner.OrganizationID)
	assert.NilError(t, err)
	assert.Assert(t, resp != nil)

	// the reassigned default org must be an org the user is actually a member of,
	// not an arbitrary org picked from the unscoped privacy-allowed query
	setting, err := suite.Client.DB.UserSetting.Query().
		Where(usersetting.UserID(userID)).
		WithDefaultOrg().
		Only(internalCtx)
	assert.NilError(t, err)
	assert.Assert(t, setting.Edges.DefaultOrg != nil)

	newDefaultOrgID := setting.Edges.DefaultOrg.ID
	assert.Check(t, newDefaultOrgID != orgToLeave.Owner.OrganizationID)

	isMember, err := suite.Client.DB.OrgMembership.Query().
		Where(
			orgmembership.UserID(userID),
			orgmembership.OrganizationID(newDefaultOrgID),
		).
		Exist(auth.WithInternalCrossOrgContext(context.Background()))
	assert.NilError(t, err)
	assert.Check(t, isMember, "default org %s was reassigned to an org the user is not a member of", newDefaultOrgID)

	th.CleanupOrganizationDataWithContext(user.Owner.UserCtx, t)
	th.CleanupOrganizationDataWithContext(orgToLeave.Owner.UserCtx, t)
}

func (suite *graphTestSuite) countOrgScopedGroupMemberships(t *testing.T, userID, orgID string) int {
	t.Helper()

	internalCtx := auth.WithInternalOperationContext(context.Background())

	count, err := suite.Client.DB.GroupMembership.Query().
		Where(
			groupmembership.UserID(userID),
			groupmembership.HasGroupWith(
				group.OwnerID(orgID),
				group.DeletedAtIsNil(),
			),
		).
		Count(internalCtx)
	assert.NilError(t, err)

	return count
}

func (suite *graphTestSuite) countOrgScopedProgramMemberships(t *testing.T, userID, orgID string) int {
	t.Helper()

	internalCtx := auth.WithInternalOperationContext(context.Background())

	count, err := suite.Client.DB.ProgramMembership.Query().
		Where(
			programmembership.UserID(userID),
			programmembership.HasProgramWith(program.OwnerID(orgID)),
		).
		Count(internalCtx)
	assert.NilError(t, err)

	return count
}

func (suite *graphTestSuite) assertManagedGroupMembership(t *testing.T, userID, orgID, groupName string) {
	t.Helper()

	internalCtx := auth.WithInternalOperationContext(context.Background())

	exists, err := suite.Client.DB.GroupMembership.Query().
		Where(
			groupmembership.UserID(userID),
			groupmembership.HasGroupWith(
				group.OwnerID(orgID),
				group.IsManaged(true),
				group.Name(groupName),
			),
		).
		Exist(internalCtx)
	assert.NilError(t, err)
	assert.Check(t, exists, "expected user %s to be in managed group %q of org %s", userID, groupName, orgID)
}

func (suite *graphTestSuite) assertDefaultOrgUpdate(ctx context.Context, t *testing.T, userID, orgID string, isEqual bool) {
	// when an org membership is deleted, the user default org should be updated
	// this runs as an internal operation because this is not for the user making the request
	internalCtx := auth.WithInternalOperationContext(ctx)

	where := testclient.UserSettingWhereInput{
		UserID: &userID,
	}

	userSettingResp, err := suite.Client.API.GetUserSettings(internalCtx, where)
	assert.NilError(t, err)
	assert.Assert(t, userSettingResp != nil)
	assert.Check(t, is.Len(userSettingResp.UserSettings.Edges, 1))

	if isEqual {
		assert.Check(t, is.Equal(orgID, userSettingResp.UserSettings.Edges[0].Node.DefaultOrg.ID))
	} else {
		assert.Check(t, orgID != userSettingResp.UserSettings.Edges[0].Node.DefaultOrg.ID)
	}
}

func TestQueryOrgMembers_IncludesHistory(t *testing.T) {
	t.Parallel()

	localTestOrg := suite.SeedFreshMinimalOrgUsers(t, false)
	otherOrg := suite.SeedOrgOwner(t)

	t.Cleanup(func() {
		th.CleanupOrganizationDataWithContext(localTestOrg.Owner.UserCtx, t)
		th.CleanupOrganizationDataWithContext(otherOrg.Owner.UserCtx, t)
	})

	internalCtx := auth.WithInternalOperationContext(localTestOrg.Owner.UserCtx)

	memberUser := (&th.UserBuilder{Client: suite.Client}).MustNew(internalCtx, t)
	memberUserCtx := auth.NewTestContextWithOrgID(memberUser.ID, memberUser.Edges.Setting.Edges.DefaultOrg.ID)

	// add user to org
	added := (&th.OrgMemberBuilder{Client: suite.Client, UserID: memberUser.ID}).MustNew(localTestOrg.Owner.UserCtx, t)

	// then remove the user again
	_, err := suite.Client.API.RemoveUserFromOrg(localTestOrg.Owner.UserCtx, added.ID)
	assert.NilError(t, err)

	t.Run("removed user excluded without includeDeleted", func(t *testing.T) {
		members, err := suite.Client.API.GetOrgMembersByOrgID(localTestOrg.Member.UserCtx, &testclient.OrgMembershipWhereInput{})
		assert.NilError(t, err)
		assert.Check(t, !lo.ContainsBy(members.OrgMemberships.Edges, func(edge *testclient.GetOrgMembersByOrgID_OrgMemberships_Edges) bool {
			return edge.Node.UserID == memberUser.ID
		}))
	})

	t.Run("removed user can still be retrieved", func(t *testing.T) {
		resp, err := suite.Client.API.GetOrgMembersByOrgID(localTestOrg.Member.UserCtx, &testclient.OrgMembershipWhereInput{
			Or: []*testclient.OrgMembershipWhereInput{
				{
					UserID: &localTestOrg.Owner.ID,
				},
				{
					UserID: &memberUser.ID,
				},
			},
			IncludeDeleted: new(true),
		})
		assert.NilError(t, err)
		assert.Check(t, is.Len(resp.OrgMemberships.Edges, 2))

		member, ok := lo.Find(resp.OrgMemberships.Edges, func(edge *testclient.GetOrgMembersByOrgID_OrgMemberships_Edges) bool {
			return edge.Node.UserID == memberUser.ID
		})

		assert.Assert(t, ok)
		assert.Check(t, is.Equal(memberUser.ID, member.Node.User.ID))
		assert.Check(t, is.Equal(memberUser.DisplayName, member.Node.User.DisplayName))
		assert.Check(t, lo.FromPtr(member.Node.IsDeleted))

		owner, ok := lo.Find(resp.OrgMemberships.Edges, func(edge *testclient.GetOrgMembersByOrgID_OrgMemberships_Edges) bool {
			return edge.Node.UserID == localTestOrg.Owner.ID
		})
		assert.Assert(t, ok)
		assert.Check(t, !lo.FromPtr(owner.Node.IsDeleted))
	})

	// make sure clients can't request for more than what they can see
	t.Run("restrict edges for deleted/removed users", func(t *testing.T) {
		caller := localTestOrg.Member

		client, _ := suite.Client.API.TestGraphClient.(*testclient.Client)

		graphClient := *client.Client
		graphClient.ParseDataWhenErrors = true

		const query = `
			query MemberHistory($where: OrgMembershipWhereInput) {
				orgMemberships(first: 2, where: $where) {
					totalCount
					edges {
						node {
							userID
							user {
								setting {
			            id
			          }
							}
						}
					}
				}
			}
		`

		var result struct {
			OrgMemberships testclient.OrgMembershipConnection `json:"orgMemberships"`
		}

		err := graphClient.Post(caller.UserCtx, "MemberHistory", query, &result, map[string]any{
			"where": testclient.OrgMembershipWhereInput{
				Or: []*testclient.OrgMembershipWhereInput{
					{
						UserID: &caller.ID,
					},
					{
						UserID: &memberUser.ID,
					},
				},
				IncludeDeleted: new(true),
			},
		})

		assert.ErrorContains(t, err, "user_setting not found")

		assert.Check(t, is.Equal(result.OrgMemberships.TotalCount, int64(2)))

		assert.Assert(t, is.Len(result.OrgMemberships.Edges, 2))

		edges, ok := lo.Find(result.OrgMemberships.Edges, func(edge *testclient.OrgMembershipEdge) bool {
			return edge.Node != nil && edge.Node.UserID == caller.ID
		})

		assert.Assert(t, ok)
		assert.Assert(t, edges.Node.User != nil)
		assert.Check(t, edges.Node.User.Setting != nil)
		assert.Check(t, is.Equal(lo.CountBy(result.OrgMemberships.Edges, func(edge *testclient.OrgMembershipEdge) bool {
			return edge.Node == nil
		}), 1))
	})

	t.Run("another org cannot view removed member", func(t *testing.T) {
		otherResp, err := suite.Client.API.GetOrgMembersByOrgID(otherOrg.Owner.UserCtx, &testclient.OrgMembershipWhereInput{
			UserID:         &memberUser.ID,
			IncludeDeleted: new(true),
		})
		assert.NilError(t, err)
		assert.Check(t, is.Len(otherResp.OrgMemberships.Edges, 0))
	})

	t.Run("multiple removals and invite acceptions keep only one user", func(t *testing.T) {
		rejoiningMember := (&th.OrgMemberBuilder{Client: suite.Client, UserID: memberUser.ID}).MustNew(localTestOrg.Owner.UserCtx, t)

		whereFilter := &testclient.OrgMembershipWhereInput{
			UserID:         &memberUser.ID,
			IncludeDeleted: new(true),
		}

		members, err := suite.Client.API.GetOrgMembersByOrgID(localTestOrg.Member.UserCtx, whereFilter)
		assert.NilError(t, err)
		assert.Assert(t, is.Len(members.OrgMemberships.Edges, 1))

		member := members.OrgMemberships.Edges[0].Node
		assert.Check(t, is.Equal(member.ID, rejoiningMember.ID))
		assert.Check(t, !lo.FromPtr(member.IsDeleted))

		_, err = suite.Client.API.RemoveUserFromOrg(localTestOrg.Owner.UserCtx, rejoiningMember.ID)
		assert.NilError(t, err)

		members, err = suite.Client.API.GetOrgMembersByOrgID(localTestOrg.Member.UserCtx, whereFilter)
		assert.NilError(t, err)
		assert.Assert(t, is.Len(members.OrgMemberships.Edges, 1))

		member = members.OrgMemberships.Edges[0].Node
		assert.Check(t, is.Equal(member.ID, rejoiningMember.ID))
		assert.Check(t, lo.FromPtr(member.IsDeleted))
	})

	t.Run("soft-deleted user are included still", func(t *testing.T) {
		_, err := suite.Client.API.DeleteUser(memberUserCtx, memberUser.ID)
		assert.NilError(t, err)

		resp, err := suite.Client.API.GetOrgMembersByOrgID(localTestOrg.Member.UserCtx, &testclient.OrgMembershipWhereInput{
			UserID:         &memberUser.ID,
			IncludeDeleted: new(true),
		})
		assert.NilError(t, err)
		assert.Check(t, is.Len(resp.OrgMemberships.Edges, 1))

		member, ok := lo.Find(resp.OrgMemberships.Edges, func(edge *testclient.GetOrgMembersByOrgID_OrgMemberships_Edges) bool {
			return edge.Node.UserID == memberUser.ID
		})
		assert.Assert(t, ok)
		assert.Check(t, is.Equal(memberUser.ID, member.Node.User.ID))
		assert.Check(t, is.Equal(memberUser.DisplayName, member.Node.User.DisplayName))
		assert.Check(t, lo.FromPtr(member.Node.IsDeleted))
	})
}
