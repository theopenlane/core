package graphapi_test

import (
	"context"
	"testing"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/iam/fgax"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
)

func TestMutationCreateBulkProgramMembership(t *testing.T) {
	program := (&th.ProgramBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	t.Cleanup(func() {
		(&th.Cleanup[*generated.ProgramDeleteOne]{Client: suite.Client.DB.Program, ID: program.ID}).MustDelete(th.SharedTestUser1.UserCtx, t)
	})

	orgMember1 := (&th.OrgMemberBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)
	orgMember2 := (&th.OrgMemberBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	resp, err := suite.Client.API.CreateBulkProgramMembership(th.SharedTestUser1.UserCtx, []*testclient.CreateProgramMembershipInput{
		{ProgramID: program.ID, UserID: orgMember1.UserID},
		{ProgramID: program.ID, UserID: orgMember2.UserID},
	})
	assert.NilError(t, err)
	assert.Assert(t, resp != nil)
	assert.Check(t, is.Len(resp.CreateBulkProgramMembership.ProgramMemberships, 2))

	assertObjectAccess(t, orgMember1.UserID, fgax.MemberRelation, generated.TypeProgram, []string{program.ID})
	assertObjectAccess(t, orgMember2.UserID, fgax.MemberRelation, generated.TypeProgram, []string{program.ID})
}

func TestMutationCreateProgramMembers(t *testing.T) {
	program := (&th.ProgramBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	orgMember1 := (&th.OrgMemberBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)
	orgMember2 := (&th.OrgMemberBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)
	orgMember3 := (&th.OrgMemberBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	testCases := []struct {
		name      string
		programID string
		userID    string
		role      enums.Role
		client    *testclient.TestClient
		ctx       context.Context
		errMsg    string
	}{
		{
			name:      "happy path, add admin",
			programID: program.ID,
			userID:    orgMember1.UserID,
			role:      enums.RoleAdmin,
			client:    suite.Client.API,
			ctx:       th.SharedTestUser1.UserCtx,
		},
		{
			name:      "happy path, add member using personal access token",
			programID: program.ID,
			userID:    orgMember3.UserID,
			role:      enums.RoleMember,
			client:    suite.Client.APIWithPAT,
			ctx:       context.Background(),
		},
		{
			name:      "cannot add self to program",
			programID: program.ID,
			userID:    th.SharedAdminUser.UserInfo.ID,
			role:      enums.RoleAdmin,
			client:    suite.Client.API,
			ctx:       th.SharedAdminUser.UserCtx,
			errMsg:    th.NotAuthorizedErrorMsg,
		},
		{
			name:      "add member, no access",
			programID: program.ID,
			userID:    orgMember2.UserID,
			role:      enums.RoleMember,
			client:    suite.Client.API,
			ctx:       th.SharedViewOnlyUser.UserCtx,
			errMsg:    th.NotAuthorizedErrorMsg,
		},
		{
			name:      "owner relation not valid for programs",
			programID: program.ID,
			userID:    orgMember2.UserID,
			role:      enums.RoleOwner,
			client:    suite.Client.API,
			ctx:       th.SharedTestUser1.UserCtx,
			errMsg:    "OWNER is not a valid ProgramMembershipRole",
		},
		{
			name:      "duplicate user, different role",
			programID: program.ID,
			userID:    orgMember1.UserID,
			role:      enums.RoleMember,
			client:    suite.Client.API,
			ctx:       th.SharedTestUser1.UserCtx,
			errMsg:    "already exists",
		},
		{
			name:      "invalid user",
			programID: program.ID,
			userID:    "not-a-valid-user-id",
			role:      enums.RoleMember,
			client:    suite.Client.API,
			ctx:       th.SharedTestUser1.UserCtx,
			errMsg:    th.NotAuthorizedErrorMsg,
		},
		{
			name:      "invalid program",
			programID: "not-a-valid-program-id",
			userID:    orgMember1.UserID,
			role:      enums.RoleMember,
			client:    suite.Client.API,
			ctx:       th.SharedTestUser1.UserCtx,
			errMsg:    th.NotAuthorizedErrorMsg,
		},
		{
			name:      "invalid role",
			programID: program.ID,
			userID:    orgMember1.UserID,
			role:      enums.RoleInvalid,
			client:    suite.Client.API,
			ctx:       th.SharedTestUser1.UserCtx,
			errMsg:    "not a valid ProgramMembershipRole",
		},
	}

	for _, tc := range testCases {
		t.Run("Create "+tc.name, func(t *testing.T) {
			role := tc.role
			input := testclient.CreateProgramMembershipInput{
				ProgramID: tc.programID,
				UserID:    tc.userID,
				Role:      &role,
			}

			resp, err := tc.client.AddUserToProgramWithRole(tc.ctx, input)

			if tc.errMsg != "" {
				assert.ErrorContains(t, err, tc.errMsg)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			assert.Check(t, is.Equal(tc.userID, resp.CreateProgramMembership.ProgramMembership.UserID))
			assert.Check(t, is.Equal(tc.programID, resp.CreateProgramMembership.ProgramMembership.ProgramID))
			assert.Check(t, is.Equal(tc.role, resp.CreateProgramMembership.ProgramMembership.Role))
		})
	}

	// cleanup program
	(&th.Cleanup[*generated.ProgramDeleteOne]{Client: suite.Client.DB.Program, ID: program.ID}).MustDelete(th.SharedTestUser1.UserCtx, t)
	// cleanup org members
	(&th.Cleanup[*generated.OrgMembershipDeleteOne]{Client: suite.Client.DB.OrgMembership, IDs: []string{orgMember1.ID, orgMember2.ID, orgMember3.ID}}).MustDelete(th.SharedTestUser1.UserCtx, t)
}

func TestMutationUpdateProgramMembers(t *testing.T) {
	pm := (&th.ProgramMemberBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	// get all program members so we know the id of the test user program member
	programMembers, err := suite.Client.API.GetProgramMembersByProgramID(th.SharedTestUser1.UserCtx, &testclient.ProgramMembershipWhereInput{
		ProgramID: &pm.ProgramID,
	})
	assert.NilError(t, err)

	sharedTestUser1ProgramMember := ""
	for _, pm := range programMembers.ProgramMemberships.Edges {
		if pm.Node.UserID == th.SharedTestUser1.UserInfo.ID {
			sharedTestUser1ProgramMember = pm.Node.ID
			break
		}
	}

	// add an admin user to the program as member
	(&th.ProgramMemberBuilder{Client: suite.Client, UserID: th.SharedAdminUser.ID, ProgramID: pm.ProgramID, Role: enums.RoleMember.String()}).MustNew(th.SharedTestUser1.UserCtx, t)

	testCases := []struct {
		name            string
		programMemberID string
		role            enums.Role
		client          *testclient.TestClient
		ctx             context.Context
		errMsg          string
	}{
		{
			name:            "happy path, update to admin from member",
			programMemberID: pm.ID,
			role:            enums.RoleAdmin,
			client:          suite.Client.API,
			ctx:             th.SharedTestUser1.UserCtx,
		},
		{
			name:            "update self from admin to member allowed because user is org owner",
			programMemberID: sharedTestUser1ProgramMember,
			role:            enums.RoleMember,
			client:          suite.Client.API,
			ctx:             th.SharedTestUser1.UserCtx,
		},
		{
			name:            "update self from member to admin of self not allowed",
			programMemberID: sharedTestUser1ProgramMember,
			role:            enums.RoleAdmin,
			client:          suite.Client.API,
			ctx:             th.SharedAdminUser.UserCtx,
			errMsg:          th.NotAuthorizedErrorMsg,
		},
		{
			name:            "happy path, update to admin from member using personal access token",
			programMemberID: pm.ID,
			role:            enums.RoleAdmin,
			client:          suite.Client.APIWithPAT,
			ctx:             context.Background(),
		},
		{
			name:            "invalid role",
			programMemberID: pm.ID,
			role:            enums.RoleInvalid,
			client:          suite.Client.API,
			ctx:             th.SharedTestUser1.UserCtx,
			errMsg:          "not a valid ProgramMembershipRole",
		},
		{
			name:            "no access",
			programMemberID: pm.ID,
			role:            enums.RoleMember,
			client:          suite.Client.API,
			ctx:             th.SharedViewOnlyUser.UserCtx,
			errMsg:          th.NotFoundErrorMsg,
		},
	}

	for _, tc := range testCases {
		t.Run("Update "+tc.name, func(t *testing.T) {
			role := tc.role
			input := testclient.UpdateProgramMembershipInput{
				Role: &role,
			}

			resp, err := tc.client.UpdateUserRoleInProgram(tc.ctx, tc.programMemberID, input)
			if tc.errMsg != "" {
				assert.ErrorContains(t, err, tc.errMsg)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			assert.Check(t, is.Equal(tc.role, resp.UpdateProgramMembership.ProgramMembership.Role))
		})
	}

	// cleanup program
	(&th.Cleanup[*generated.ProgramDeleteOne]{Client: suite.Client.DB.Program, ID: pm.ProgramID}).MustDelete(th.SharedTestUser1.UserCtx, t)
	// cleanup org members
	(&th.Cleanup[*generated.OrgMembershipDeleteOne]{Client: suite.Client.DB.OrgMembership, IDs: []string{pm.Edges.OrgMembership.ID}}).MustDelete(th.SharedTestUser1.UserCtx, t)
}

func TestQueryProgramMemberships(t *testing.T) {
	program := (&th.ProgramBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	t.Cleanup(func() {
		(&th.Cleanup[*generated.ProgramDeleteOne]{Client: suite.Client.DB.Program, ID: program.ID}).MustDelete(th.SharedTestUser1.UserCtx, t)
	})

	testCases := []struct {
		name          string
		ctx           context.Context
		expectedCount int
	}{
		{
			name:          "org owner sees memberships in their organization",
			ctx:           th.SharedTestUser1.UserCtx,
			expectedCount: 1,
		},
		{
			name:          "owner of another organization sees no memberships",
			ctx:           th.SharedTestUser2.UserCtx,
			expectedCount: 0,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := suite.Client.API.GetProgramMemberships(tc.ctx, &testclient.ProgramMembershipWhereInput{
				ProgramID: &program.ID,
			})
			assert.NilError(t, err)
			assert.Check(t, is.Len(resp.ProgramMemberships.Edges, tc.expectedCount))
		})
	}
}

func TestMutationRemove_ProgramMember(t *testing.T) {
	t.Parallel()

	orgUser := suite.SeedFreshMinimalOrgUsers(t, false)
	program := (&th.ProgramBuilder{Client: suite.Client}).MustNew(orgUser.Owner.UserCtx, t)
	var memberID string

	t.Run("add a new member", func(t *testing.T) {
		role := enums.RoleMember
		resp, err := suite.Client.API.AddUserToProgramWithRole(orgUser.Owner.UserCtx, testclient.CreateProgramMembershipInput{
			UserID:    orgUser.Member.ID,
			ProgramID: program.ID,
			Role:      &role,
		})
		assert.NilError(t, err)
		memberID = resp.CreateProgramMembership.ProgramMembership.ID

		members, err := suite.Client.API.GetProgramMembersByProgramID(orgUser.Owner.UserCtx, &testclient.ProgramMembershipWhereInput{
			ProgramID: &program.ID,
		})
		assert.NilError(t, err)

		assert.Assert(t, is.Len(members.ProgramMemberships.Edges, 2))

		respProgram, err := suite.Client.API.GetProgramByID(orgUser.Member.UserCtx, program.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(respProgram.Program.ID, program.ID))
	})

	t.Run("remove member", func(t *testing.T) {
		_, err := suite.Client.API.DeleteProgramMembership(orgUser.Owner.UserCtx, memberID)
		assert.NilError(t, err)

		_, err = suite.Client.API.GetProgramByID(orgUser.Member.UserCtx, program.ID)
		assert.Assert(t, err != nil)
	})

	th.CleanupOrganizationDataWithContext(orgUser.Owner.UserCtx, t)
}
