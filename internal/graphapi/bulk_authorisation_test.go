package graphapi_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/samber/lo"
	"github.com/theopenlane/core/common/enums"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
)

func createCSVUpload(filename, content string) graphql.Upload {
	return graphql.Upload{
		File:        bytes.NewReader([]byte(content)),
		Filename:    filename,
		Size:        int64(len(content)),
		ContentType: "text/csv",
	}
}

func TestBulkAuthz_OrgMembership(t *testing.T) {
	t.Parallel()

	org := suite.SeedFreshOrgUsers(t)
	t.Cleanup(func() {
		th.CleanupOrganizationDataWithContext(org.Owner.UserCtx, t)
	})

	user := (&th.UserBuilder{Client: suite.Client}).MustNew(org.Owner.UserCtx, t)
	otherUser := (&th.UserBuilder{Client: suite.Client}).MustNew(org.Owner.UserCtx, t)

	implicitOrg := &testclient.CreateOrgMembershipInput{
		UserID: user.ID,
		Role:   lo.ToPtr(enums.RoleMember),
	}
	explicitOrg := &testclient.CreateOrgMembershipInput{
		OrganizationID: org.Owner.OrganizationID,
		UserID:         otherUser.ID,
		Role:           lo.ToPtr(enums.RoleMember),
	}

	testCases := []struct {
		name  string
		input *testclient.CreateOrgMembershipInput
		csv   string
	}{
		{
			name:  "member cannot add users without an organization ID",
			input: implicitOrg,
			csv:   fmt.Sprintf("UserID,Role\n%s,MEMBER\n", user.ID),
		},
		{
			name:  "member cannot add users with an explicit organization ID",
			input: explicitOrg,
			csv:   fmt.Sprintf("OrganizationID,UserID,Role\n%s,%s,MEMBER\n", org.Owner.OrganizationID, otherUser.ID),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := suite.Client.API.CreateBulkOrgMembers(org.Member.UserCtx, []*testclient.CreateOrgMembershipInput{tc.input})
			assert.ErrorContains(t, err, th.NotAuthorizedErrorMsg)

			_, err = suite.Client.API.CreateBulkCSVOrgMembers(org.Member.UserCtx, createCSVUpload("org_members.csv", tc.csv))
			assert.ErrorContains(t, err, th.NotAuthorizedErrorMsg)
		})
	}

	t.Run("owner can add users with and without an organization ID", func(t *testing.T) {
		resp, err := suite.Client.API.CreateBulkOrgMembers(org.Owner.UserCtx, []*testclient.CreateOrgMembershipInput{
			implicitOrg,
			explicitOrg,
		})
		assert.NilError(t, err)
		assert.Check(t, is.Len(resp.CreateBulkOrgMembership.OrgMemberships, 2))
	})

	membershipID := func(t *testing.T, userID string) string {
		t.Helper()

		resp, err := suite.Client.API.GetOrgMembersByOrgID(org.Owner.UserCtx, &testclient.OrgMembershipWhereInput{
			OrganizationID: &org.Owner.OrganizationID,
			UserID:         &userID,
		})
		assert.NilError(t, err)
		assert.Assert(t, is.Len(resp.OrgMemberships.Edges, 1))

		return resp.OrgMemberships.Edges[0].Node.ID
	}

	adminID := membershipID(t, org.Admin.ID)
	ownerID := membershipID(t, org.Owner.ID)

	t.Run("member cannot exempt the admin or owner from SSO", func(t *testing.T) {
		resp, err := suite.Client.API.UpdateBulkOrgMemberRoles(org.Member.UserCtx, []string{adminID, ownerID}, testclient.UpdateOrgMembershipInput{
			SsoExempt: lo.ToPtr(true),
		})
		assert.NilError(t, err)
		assert.Check(t, is.Len(resp.UpdateBulkOrgMembership.UpdatedIDs, 0))
		assert.Check(t, is.Contains(resp.UpdateBulkOrgMembership.NotUpdatedIDs, adminID))
		assert.Check(t, is.Contains(resp.UpdateBulkOrgMembership.NotUpdatedIDs, ownerID))
		assert.Check(t, resp.UpdateBulkOrgMembership.Error != nil)
	})

	t.Run("member cannot remove the admin", func(t *testing.T) {
		resp, err := suite.Client.API.RemoveBulkUsersFromOrg(org.Member.UserCtx, []string{adminID})
		assert.NilError(t, err)
		assert.Check(t, is.Len(resp.DeleteBulkOrgMembership.DeletedIDs, 0))
		assert.Check(t, is.Contains(resp.DeleteBulkOrgMembership.NotDeletedIDs, adminID))
		assert.Check(t, resp.DeleteBulkOrgMembership.Error != nil)
		assert.Check(t, is.Equal(membershipID(t, org.Admin.ID), adminID))
	})
}

func TestBulkAuthz_SelfAccessUpdateBulkCSV(t *testing.T) {
	t.Parallel()

	org := suite.SeedFreshOrgUsers(t)
	t.Cleanup(func() {
		th.CleanupOrganizationDataWithContext(org.Owner.UserCtx, t)
	})

	asset := (&th.AssetBuilder{
		Client: suite.Client,
		Name:   "Original Asset",
	}).MustNew(org.Owner.UserCtx, t)

	_, err := suite.Client.API.GetAssetByID(org.Member.UserCtx, asset.ID)
	assert.NilError(t, err)

	testCases := []struct {
		name         string
		ctx          context.Context
		expectedName string
		errMsg       string
	}{
		{
			name:         "view-only member cannot update the asset",
			ctx:          org.Member.UserCtx,
			expectedName: asset.Name,
			errMsg:       th.NotAuthorizedErrorMsg,
		},
		{
			name:         "owner can update the asset",
			ctx:          org.Owner.UserCtx,
			expectedName: "Updated Asset",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			csv := fmt.Sprintf("ID,Name\n%s,Updated Asset\n", asset.ID)
			resp, err := suite.Client.API.UpdateBulkCSVAsset(tc.ctx, createCSVUpload("asset_update.csv", csv))
			if tc.errMsg != "" {
				assert.ErrorContains(t, err, tc.errMsg)
			} else {
				assert.NilError(t, err)
				assert.Check(t, is.Len(resp.UpdateBulkCSVAsset.UpdatedIDs, 1))
				assert.Check(t, is.Contains(resp.UpdateBulkCSVAsset.UpdatedIDs, asset.ID))
			}

			refreshed, err := suite.Client.API.GetAssetByID(org.Owner.UserCtx, asset.ID)
			assert.NilError(t, err)
			assert.Check(t, is.Equal(refreshed.Asset.Name, tc.expectedName))
		})
	}
}
