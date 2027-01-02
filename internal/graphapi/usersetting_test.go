package graphapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"github.com/golang-jwt/jwt/v5"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/historygenerated/usersettinghistory"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	"github.com/theopenlane/entx/history"
	"github.com/theopenlane/iam/auth"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestQueryUserSetting(t *testing.T) {
	// setup user context
	reqCtx := th.SharedTestUser1.UserCtx

	user2 := (&th.UserBuilder{Client: suite.Client}).MustNew(reqCtx, t)
	user2Setting, err := user2.Setting(reqCtx)
	assert.NilError(t, err)

	// setup valid user context
	user1SettingResp, err := suite.Client.API.GetUserSettings(reqCtx, testclient.UserSettingWhereInput{})
	assert.NilError(t, err)
	assert.Check(t, is.Len(user1SettingResp.UserSettings.Edges, 1))

	user1Setting := user1SettingResp.UserSettings.Edges[0].Node

	testCases := []struct {
		name     string
		queryID  string
		client   *testclient.TestClient
		ctx      context.Context
		expected *testclient.GetUserSettings_UserSettings_Edges_Node
		errorMsg string
	}{
		{
			name:     "happy path user",
			queryID:  user1Setting.ID,
			client:   suite.Client.API,
			ctx:      reqCtx,
			expected: user1Setting,
		},
		{
			name:     "happy path user, using personal access token",
			queryID:  user1Setting.ID,
			client:   suite.Client.APIWithPAT,
			ctx:      context.Background(),
			expected: user1Setting,
		},
		{
			name:     "valid user, but not auth",
			queryID:  user2Setting.ID,
			client:   suite.Client.API,
			ctx:      reqCtx,
			errorMsg: th.NotFoundErrorMsg,
		},
		{
			name:     "invalid-id",
			queryID:  "tacos-for-dinner",
			client:   suite.Client.API,
			ctx:      reqCtx,
			errorMsg: th.NotFoundErrorMsg,
		},
	}

	for _, tc := range testCases {
		t.Run("Get "+tc.name, func(t *testing.T) {
			resp, err := tc.client.GetUserSettingByID(tc.ctx, tc.queryID)

			if tc.errorMsg != "" {

				assert.ErrorContains(t, err, tc.errorMsg)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			assert.Equal(t, tc.expected.Status, resp.UserSetting.Status)
		})
	}

	ownerSeesHistory, err := suite.Client.DB.HistoryClient.UserSettingHistory.Query().
		Where(usersettinghistory.Ref(user1Setting.ID)).
		Exist(history.WithContext(reqCtx))
	assert.NilError(t, err)
	assert.Check(t, ownerSeesHistory)

	otherUserSeesHistory, err := suite.Client.DB.HistoryClient.UserSettingHistory.Query().
		Where(usersettinghistory.Ref(user1Setting.ID)).
		Exist(history.WithContext(th.SharedTestUser2.UserCtx))
	assert.NilError(t, err)
	assert.Check(t, !otherUserSeesHistory)

	(&th.Cleanup[*generated.UserDeleteOne]{Client: suite.Client.DB.User, ID: user2.ID}).MustDelete(reqCtx, t)
}

func TestQueryUserSettings(t *testing.T) {
	// setup user context
	reqCtx := th.SharedTestUser1.UserCtx

	user1 := (&th.UserBuilder{Client: suite.Client}).MustNew(reqCtx, t)
	user1Setting, err := user1.Setting(reqCtx)
	assert.NilError(t, err)

	// create another user to make sure we don't get their settings back
	_ = (&th.UserBuilder{Client: suite.Client}).MustNew(reqCtx, t)

	t.Run("Get User Settings", func(t *testing.T) {
		resp, err := suite.Client.API.GetAllUserSettings(reqCtx)

		assert.NilError(t, err)
		assert.Assert(t, resp != nil)
		assert.Assert(t, resp.UserSettings.Edges != nil)

		// make sure only the current user settings are returned
		assert.Check(t, is.Equal(len(resp.UserSettings.Edges), 1))

		// setup valid user context
		reqCtx := auth.NewTestContextWithValidUser(user1.ID)

		resp, err = suite.Client.API.GetAllUserSettings(reqCtx)

		assert.NilError(t, err)
		assert.Assert(t, resp != nil)
		assert.Assert(t, resp.UserSettings.Edges != nil)
		assert.Equal(t, user1Setting.ID, resp.UserSettings.Edges[0].Node.ID)
	})
}

func TestMutationUpdateUserSetting(t *testing.T) {
	systemAdmin := suite.SystemAdminBuilder(context.Background(), t)
	owner := suite.UserBuilder(context.Background(), t)
	viewOnly := suite.UserBuilder(context.Background(), t)
	suite.AddUserToOrganization(owner.UserCtx, t, &viewOnly, enums.RoleMember, owner.OrganizationID)

	patClient := suite.SetupPatClient(owner, t)

	org := (&th.OrganizationBuilder{Client: suite.Client}).MustNew(owner.UserCtx, t)
	// create membership for viewOnly in the new org (not owner's org, where viewOnly is already a member)
	orgCtx := auth.NewTestContextWithOrgID(owner.ID, org.ID, auth.WithOrganizationRole(auth.OwnerRole))
	om := (&th.OrgMemberBuilder{Client: suite.Client, UserID: viewOnly.ID}).MustNew(orgCtx, t)

	otherUser := suite.UserBuilder(context.Background(), t)
	org2 := (&th.OrganizationBuilder{Client: suite.Client}).MustNew(otherUser.UserCtx, t)

	testCases := []struct {
		name          string
		userSettingID string
		updateInput   testclient.UpdateUserSettingInput
		client        *testclient.TestClient
		ctx           context.Context
		expectedRes   testclient.UpdateUserSetting_UpdateUserSetting_UserSetting
		errorMsg      string
	}{
		{
			name:          "cannot confirm email via api",
			userSettingID: owner.UserInfo.Edges.Setting.ID,
			updateInput: testclient.UpdateUserSettingInput{
				EmailConfirmed: new(true),
			},
			client:   suite.Client.API,
			ctx:      owner.UserCtx,
			errorMsg: "attempted to set read only field",
		},
		{
			name:          "system admin cannot confirm another user's email via api",
			userSettingID: owner.UserInfo.Edges.Setting.ID,
			updateInput: testclient.UpdateUserSettingInput{
				EmailConfirmed: new(true),
			},
			client:   suite.Client.API,
			ctx:      systemAdmin.UserCtx,
			errorMsg: "usersetting not found",
		},
		{
			name:          "system admin can confirm their own email via api",
			userSettingID: systemAdmin.UserInfo.Edges.Setting.ID,
			updateInput: testclient.UpdateUserSettingInput{
				EmailConfirmed: new(true),
			},
			client: suite.Client.API,
			ctx:    systemAdmin.UserCtx,
			expectedRes: testclient.UpdateUserSetting_UpdateUserSetting_UserSetting{
				Status: enums.UserStatusActive,
				Tags:   []string{},
			},
		},
		{
			name:          "update default org and tags",
			userSettingID: owner.UserInfo.Edges.Setting.ID,
			updateInput: testclient.UpdateUserSettingInput{
				DefaultOrgID: &org.ID,
				Tags:         []string{"mitb", "funk"},
			},
			client: suite.Client.API,
			ctx:    owner.UserCtx,
			expectedRes: testclient.UpdateUserSetting_UpdateUserSetting_UserSetting{
				Status: enums.UserStatusActive,
				Tags:   []string{"mitb", "funk"},
				DefaultOrg: &testclient.UpdateUserSetting_UpdateUserSetting_UserSetting_DefaultOrg{
					ID: org.ID,
				},
			},
		},
		{
			name:          "update default org and tags for view only user",
			userSettingID: viewOnly.UserInfo.Edges.Setting.ID,
			updateInput: testclient.UpdateUserSettingInput{
				DefaultOrgID: &om.OrganizationID,
				Tags:         []string{"mitb", "funk"},
			},
			client: suite.Client.API,
			ctx:    viewOnly.UserCtx,
			expectedRes: testclient.UpdateUserSetting_UpdateUserSetting_UserSetting{
				Status: enums.UserStatusActive,
				Tags:   []string{"mitb", "funk"},
				DefaultOrg: &testclient.UpdateUserSetting_UpdateUserSetting_UserSetting_DefaultOrg{
					ID: om.OrganizationID,
				},
			},
		},
		{
			name:          "update default org to org without access",
			userSettingID: owner.UserInfo.Edges.Setting.ID,
			updateInput: testclient.UpdateUserSettingInput{
				DefaultOrgID: &org2.ID,
			},
			client:   suite.Client.API,
			ctx:      owner.UserCtx,
			errorMsg: "Organization with the specified ID was not found",
		},
		{
			name:          "update status to invalid",
			userSettingID: owner.UserInfo.Edges.Setting.ID,
			updateInput: testclient.UpdateUserSettingInput{
				Status: &enums.UserStatusInvalid,
			},
			client:   suite.Client.API,
			ctx:      owner.UserCtx,
			errorMsg: "INVALID is not a valid UserSettingUserStatus",
		},
		{
			name:          "update status to suspended using personal access token",
			userSettingID: owner.UserInfo.Edges.Setting.ID,
			updateInput: testclient.UpdateUserSettingInput{
				Status: &enums.UserStatusSuspended,
			},
			client: patClient,
			ctx:    context.Background(),
			expectedRes: testclient.UpdateUserSetting_UpdateUserSetting_UserSetting{
				Status: enums.UserStatusSuspended,
				Tags:   []string{"mitb", "funk"},
			},
		},
	}

	for _, tc := range testCases {
		t.Run("Update "+tc.name, func(t *testing.T) {
			// update user
			resp, err := tc.client.UpdateUserSetting(tc.ctx, tc.userSettingID, tc.updateInput)

			if tc.errorMsg != "" {
				assert.ErrorContains(t, err, tc.errorMsg)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)

			// Make sure provided values match
			assert.Check(t, is.Equal(tc.expectedRes.Status, resp.UpdateUserSetting.UserSetting.Status))
			assert.DeepEqual(t, tc.expectedRes.Tags, resp.UpdateUserSetting.UserSetting.Tags)

			assert.Check(t, is.Equal(lo.FromPtr(tc.updateInput.EmailConfirmed), resp.UpdateUserSetting.UserSetting.EmailConfirmed))

			if tc.updateInput.DefaultOrgID != nil {
				assert.Check(t, is.Equal(tc.expectedRes.DefaultOrg.ID, resp.UpdateUserSetting.UserSetting.DefaultOrg.ID))
			}
		})
	}

	// cleanup created organizations
	(&th.Cleanup[*generated.OrganizationDeleteOne]{Client: suite.Client.DB.Organization, ID: org.ID}).MustDelete(owner.UserCtx, t)
	(&th.Cleanup[*generated.OrganizationDeleteOne]{Client: suite.Client.DB.Organization, ID: org2.ID}).MustDelete(otherUser.UserCtx, t)
}

// TestSystemAdminSuspendUser follows the suspend-user cli flow: a system admin suspends another user by
// their setting id through the api, and the user's issued tokens and stored sessions stop working
func TestSystemAdminSuspendUser(t *testing.T) {
	ctx := context.Background()

	systemAdmin := suite.SystemAdminBuilder(ctx, t)
	target := suite.UserBuilder(ctx, t)
	otherUser := suite.UserBuilder(ctx, t)

	tm := suite.Client.DB.TokenManager
	sc := suite.Client.DB.SessionConfig

	// iat has second precision, so the token is backdated instead of waiting out the cutoff second
	claims := &tokens.Claims{Subject: target.ID, UserID: target.ID}

	token, err := tm.CreateAccessToken(claims)
	assert.NilError(t, err)

	claims.IssuedAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))

	access, err := tm.Sign(token)
	assert.NilError(t, err)

	_, err = tm.Verify(access)
	assert.NilError(t, err)

	rec := httptest.NewRecorder()

	_, err = sc.CreateAndStoreSession(ctx, rec, target.ID)
	assert.NilError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}

	session, err := sc.SessionManager.Get(req, sc.CookieConfig.Name)
	assert.NilError(t, err)

	sessionID := sc.SessionManager.GetSessionIDFromCookie(session)

	exists, err := sc.RedisStore.Exists(ctx, sessionID)
	assert.NilError(t, err)
	assert.Assert(t, is.Equal(int64(1), exists))

	settingID := target.UserInfo.Edges.Setting.ID

	t.Run("system admin listing settings without an id only gets their own", func(t *testing.T) {
		resp, err := suite.Client.API.GetAllUserSettings(systemAdmin.UserCtx)
		assert.NilError(t, err)
		assert.Assert(t, is.Len(resp.UserSettings.Edges, 1))
		assert.Check(t, is.Equal(systemAdmin.UserInfo.Edges.Setting.ID, resp.UserSettings.Edges[0].Node.ID))

		filtered, err := suite.Client.API.GetUserSettings(systemAdmin.UserCtx, testclient.UserSettingWhereInput{
			HasUserWith: []*testclient.UserWhereInput{{ID: &target.ID}},
		})
		assert.NilError(t, err)
		assert.Check(t, is.Len(filtered.UserSettings.Edges, 0))
	})

	suspend := testclient.UpdateUserSettingInput{
		Status:      &enums.UserStatusSuspended,
		SuspendedAt: new(time.Now()),
	}

	t.Run("another user cannot suspend the user", func(t *testing.T) {
		_, err := suite.Client.API.UpdateUserSetting(otherUser.UserCtx, settingID, suspend)
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	})

	t.Run("system admin cannot change other fields", func(t *testing.T) {
		_, err := suite.Client.API.UpdateUserSetting(systemAdmin.UserCtx, settingID, testclient.UpdateUserSettingInput{
			Tags: []string{"nope"},
		})
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	})

	t.Run("access is untouched before the suspension", func(t *testing.T) {
		assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))

		_, err := tm.Verify(access)
		assert.Check(t, err)

		exists, err := sc.RedisStore.Exists(ctx, sessionID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(int64(1), exists))
	})

	t.Run("system admin suspends the user and access is revoked", func(t *testing.T) {
		resp, err := suite.Client.API.UpdateUserSetting(systemAdmin.UserCtx, settingID, suspend)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.UserStatusSuspended, resp.UpdateUserSetting.UserSetting.Status))

		assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))

		_, err = tm.Verify(access)
		assert.Check(t, is.ErrorIs(err, tokens.ErrTokenInvalid))

		exists, err := sc.RedisStore.Exists(ctx, sessionID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(int64(0), exists))
	})

	t.Run("system admin reactivates the user", func(t *testing.T) {
		resp, err := suite.Client.API.UpdateUserSetting(systemAdmin.UserCtx, settingID, testclient.UpdateUserSettingInput{
			Status:           &enums.UserStatusActive,
			ClearSuspendedAt: new(true),
		})
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.UserStatusActive, resp.UpdateUserSetting.UserSetting.Status))

		assert.NilError(t, suite.GalaRuntime.WaitIdle(t.Context()))

		// the revocation cutoff sits one second past the suspension, so a token is only issued after it has passed
		time.Sleep(2 * time.Second) //nolint:mnd

		newAccess, _, err := tm.CreateTokenPair(&tokens.Claims{Subject: target.ID, UserID: target.ID})
		assert.NilError(t, err)

		_, err = tm.Verify(newAccess)
		assert.Check(t, err)
	})
}
