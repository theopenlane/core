package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/theopenlane/echox/middleware/echocontext"
	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/utils/ulids"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/organizationsetting"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestSwitchHandlerSSOEnforced(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "switch", suite.h.SwitchHandler)

	ctx := echocontext.NewTestEchoContext().Request().Context()
	ctx = auth.WithInternalOperationContext(ctx)

	// Owner user to setup SSO organization.
	owner := suite.userBuilderWithInput(ctx, &userInput{
		password:      "0p3nl@n3rocks!",
		confirmedUser: true,
	})
	ownerCtx := auth.WithInternalOperationContext(owner.UserCtx)
	ownerCtx = ent.NewContext(ownerCtx, suite.db)

	setting, err := suite.db.OrganizationSetting.Create().Save(ownerCtx)
	assert.NilError(t, err)

	org := suite.db.Organization.Create().SetInput(ent.CreateOrganizationInput{
		Name:      ulids.New().String(),
		SettingID: &setting.ID,
	}).SaveX(ownerCtx)

	suite.enforceSSOOnSetting(ownerCtx, setting.ID)

	// Test user attempting to switch.
	testUser := suite.userBuilderWithInput(ctx, &userInput{
		password:      "0p3nl@n3rocks!",
		confirmedUser: true,
	})

	ctxTargetOrg := auth.NewTestContextWithOrgID(testUser.ID, org.ID)
	ctxTargetOrg = auth.WithInternalOperationContext(ctxTargetOrg)
	testUserCtx := ent.NewContext(ctxTargetOrg, suite.db)

	suite.db.OrgMembership.Create().SetInput(ent.CreateOrgMembershipInput{
		OrganizationID: org.ID,
		UserID:         testUser.UserInfo.ID,
		Role:           &enums.RoleMember,
	}).ExecX(testUserCtx)

	suite.db.UserSetting.UpdateOneID(testUser.UserInfo.Edges.Setting.ID).SetDefaultOrgID(testUser.OrganizationID).ExecX(testUserCtx)

	body, _ := json.Marshal(models.SwitchOrganizationRequest{TargetOrganizationID: org.ID})

	req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(string(body)))
	req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

	rec := httptest.NewRecorder()
	suite.e.ServeHTTP(rec, req.WithContext(testUser.UserCtx))

	// this is expected since the sso url will be generated
	assert.Check(t, is.Equal(http.StatusBadRequest, rec.Code))
}

func TestSwitchHandlerTFAEnforced(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "switch", suite.h.SwitchHandler)

	ctx := echocontext.NewTestEchoContext().Request().Context()
	ctx = auth.WithInternalOperationContext(ctx)

	// Owner user to setup TFA organization.
	owner := suite.userBuilderWithInput(ctx, &userInput{
		password:      "0p3nl@n3rocks!",
		confirmedUser: true,
	})
	ownerCtx := auth.WithInternalOperationContext(owner.UserCtx)
	ownerCtx = ent.NewContext(ownerCtx, suite.db)

	setting := suite.db.OrganizationSetting.Create().SetInput(ent.CreateOrganizationSettingInput{
		MultifactorAuthEnforced: func(b bool) *bool { return &b }(true),
	}).SaveX(ownerCtx)

	org := suite.db.Organization.Create().SetInput(ent.CreateOrganizationInput{
		Name:      ulids.New().String(),
		SettingID: &setting.ID,
	}).SaveX(ownerCtx)

	tfaenabled := false
	// Test user attempting to switch, without TFA enabled.
	testUser := suite.userBuilderWithInput(ctx, &userInput{
		password:      "0p3nl@n3rocks!",
		confirmedUser: true,
		tfaEnabled:    tfaenabled, // User does not have TFA
	})

	ctxTargetOrg := auth.NewTestContextWithOrgID(testUser.ID, org.ID)
	ctxTargetOrg = auth.WithInternalOperationContext(ctxTargetOrg)
	testUserCtx := ent.NewContext(ctxTargetOrg, suite.db)

	suite.db.OrgMembership.Create().SetInput(ent.CreateOrgMembershipInput{
		OrganizationID: org.ID,
		UserID:         testUser.UserInfo.ID,
		Role:           &enums.RoleMember,
	}).ExecX(testUserCtx)

	suite.db.UserSetting.UpdateOneID(testUser.UserInfo.Edges.Setting.ID).SetDefaultOrgID(testUser.OrganizationID).ExecX(testUserCtx)

	body, _ := json.Marshal(models.SwitchOrganizationRequest{TargetOrganizationID: org.ID})

	req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(string(body)))
	req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

	rec := httptest.NewRecorder()
	suite.e.ServeHTTP(rec, req.WithContext(testUser.UserCtx))

	// Should return success with NeedsTFA flag
	assert.Check(t, is.Equal(http.StatusOK, rec.Code))
	var out models.SwitchOrganizationResponse
	err := json.NewDecoder(rec.Body).Decode(&out)
	assert.Check(t, err)
	assert.Check(t, out.Success)
	assert.Check(t, out.NeedsTFA) // Should indicate TFA is needed
}

func TestSwitchHandlerTFAEnforcedUserHasTFA(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "switch", suite.h.SwitchHandler)

	ctx := echocontext.NewTestEchoContext().Request().Context()
	ctx = auth.WithInternalOperationContext(ctx)

	// Owner user to setup TFA organization.
	owner := suite.userBuilderWithInput(ctx, &userInput{
		password:      "0p3nl@n3rocks!",
		confirmedUser: true,
	})
	ownerCtx := auth.WithInternalOperationContext(owner.UserCtx)
	ownerCtx = ent.NewContext(ownerCtx, suite.db)

	setting := suite.db.OrganizationSetting.Create().SetInput(ent.CreateOrganizationSettingInput{
		MultifactorAuthEnforced: func(b bool) *bool { return &b }(true),
	}).SaveX(ownerCtx)

	org := suite.db.Organization.Create().SetInput(ent.CreateOrganizationInput{
		Name:      ulids.New().String(),
		SettingID: &setting.ID,
	}).SaveX(ownerCtx)

	tfaenabled := true
	// Test user attempting to switch, with TFA enabled.
	testUser := suite.userBuilderWithInput(ctx, &userInput{
		password:      "0p3nl@n3rocks!",
		confirmedUser: true,
		tfaEnabled:    tfaenabled, // User has TFA
	})

	ctxTargetOrg := auth.NewTestContextWithOrgID(testUser.ID, org.ID)
	ctxTargetOrg = auth.WithInternalOperationContext(ctxTargetOrg)
	testUserCtx := ent.NewContext(ctxTargetOrg, suite.db)

	suite.db.OrgMembership.Create().SetInput(ent.CreateOrgMembershipInput{
		OrganizationID: org.ID,
		UserID:         testUser.UserInfo.ID,
		Role:           &enums.RoleMember,
	}).ExecX(testUserCtx)

	suite.db.UserSetting.UpdateOneID(testUser.UserInfo.Edges.Setting.ID).SetDefaultOrgID(testUser.OrganizationID).ExecX(testUserCtx)

	body, _ := json.Marshal(models.SwitchOrganizationRequest{TargetOrganizationID: org.ID})

	req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(string(body)))
	req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

	rec := httptest.NewRecorder()
	suite.e.ServeHTTP(rec, req.WithContext(testUser.UserCtx))

	// Should succeed normally since user has TFA
	assert.Check(t, is.Equal(http.StatusOK, rec.Code))
	var out models.SwitchOrganizationResponse
	err := json.NewDecoder(rec.Body).Decode(&out)
	assert.Check(t, err)
	assert.Check(t, out.Success)
	assert.Check(t, !out.NeedsTFA)            // Should not require TFA setup
	assert.Check(t, len(out.AccessToken) > 0) // Should have new auth data
}

func TestSwitchHandlerRequiresInteractiveUser(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "switch", suite.h.SwitchHandler)

	user := suite.userBuilderWithInput(context.Background(), &userInput{confirmedUser: true})

	testCases := []struct {
		name   string
		caller *auth.Caller
	}{
		{
			name: "api token cannot switch",
			caller: &auth.Caller{
				SubjectID:          ulids.New().String(),
				OrganizationID:     user.OrganizationID,
				AuthenticationType: auth.APITokenAuthentication,
			},
		},
		{
			name: "personal access token cannot switch",
			caller: &auth.Caller{
				SubjectID:          user.ID,
				OrganizationIDs:    []string{user.OrganizationID},
				AuthenticationType: auth.PATAuthentication,
			},
		},
		{
			name: "impersonation session cannot switch",
			caller: &auth.Caller{
				SubjectID:          user.ID,
				OrganizationID:     user.OrganizationID,
				AuthenticationType: auth.JWTAuthentication,
				Impersonation:      &auth.ImpersonationContext{ImpersonatorID: ulids.New().String(), TargetUserID: user.ID},
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(models.SwitchOrganizationRequest{TargetOrganizationID: user.PersonalOrgID})
			assert.NilError(t, err)

			req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(string(body)))
			req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

			rec := httptest.NewRecorder()
			suite.e.ServeHTTP(rec, req.WithContext(auth.WithCaller(context.Background(), tc.caller)))

			assert.Check(t, is.Equal(http.StatusUnauthorized, rec.Code))
		})
	}
}

// TestSwitchHandlerSSOSessionTFAEnforced verifies an sso session is asked to sign in before the target organization's second factor is considered
func TestSwitchHandlerSSOSessionTFAEnforced(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "switch", suite.h.SwitchHandler)

	ctx := auth.WithInternalOperationContext(context.Background())

	owner := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	ownerCtx := ent.NewContext(auth.WithInternalOperationContext(owner.UserCtx), suite.db)

	setting := suite.db.OrganizationSetting.Create().SetInput(ent.CreateOrganizationSettingInput{
		MultifactorAuthEnforced: new(true),
	}).SaveX(ownerCtx)

	org := suite.db.Organization.Create().SetInput(ent.CreateOrganizationInput{
		Name:      ulids.New().String(),
		SettingID: &setting.ID,
	}).SaveX(ownerCtx)

	member := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	suite.addOrganizationMember(org.ID, member.ID)

	testCases := []struct {
		name       string
		ctx        context.Context
		needsLogin bool
	}{
		{
			name:       "sso session must sign in first",
			ctx:        auth.WithCallerSSOOrganization(member.UserCtx, member.OrganizationID),
			needsLogin: true,
		},
		{
			name: "session without an identity provider organization is asked for the second factor",
			ctx:  member.UserCtx,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(models.SwitchOrganizationRequest{TargetOrganizationID: org.ID})
			assert.NilError(t, err)

			req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(string(body)))
			req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

			rec := httptest.NewRecorder()
			suite.e.ServeHTTP(rec, req.WithContext(tc.ctx))

			assert.Assert(t, is.Equal(http.StatusOK, rec.Code))

			var out models.SwitchOrganizationResponse
			assert.NilError(t, json.NewDecoder(rec.Body).Decode(&out))
			assert.Check(t, is.Equal(tc.needsLogin, out.NeedsLogin))
			assert.Check(t, is.Equal(!tc.needsLogin, out.NeedsTFA))
			assert.Check(t, is.Equal("", out.AccessToken))
		})
	}
}

func TestDeleteOrganizationSessionEnforcement(t *testing.T) {
	suite := suite.setupParallelTest(t)

	tests := []struct {
		name            string
		tfaRequired     bool
		tfaEnabled      bool
		ssoExempt       bool
		noMembership    bool
		expectedDefault bool
	}{
		{name: "sso required"},
		{name: "sso required, exempt member", ssoExempt: true, expectedDefault: true},
		{name: "tfa required, not set up", tfaRequired: true},
		{name: "tfa required, set up", tfaRequired: true, tfaEnabled: true, expectedDefault: true},
		{name: "not a direct member", noMembership: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			suite := suite.setupParallelTest(t)

			var defaultOrgID string
			if tc.tfaRequired {
				owner := suite.userBuilderWithInput(context.Background(), &userInput{confirmedUser: true})
				defaultOrgID = owner.OrganizationID

				assert.NilError(t, suite.db.OrganizationSetting.Update().
					Where(organizationsetting.OrganizationID(defaultOrgID)).
					SetMultifactorAuthEnforced(true).
					Exec(owner.UserCtx))
			} else {
				defaultOrgID = suite.ssoEnforcedOrg().ID
			}

			member := suite.userBuilderWithInput(context.Background(), &userInput{confirmedUser: true, tfaEnabled: tc.tfaEnabled})

			setupCtx := auth.WithInternalOperationContext(auth.NewTestContextWithOrgID(member.ID, defaultOrgID))
			setupCtx = ent.NewContext(setupCtx, suite.db)

			if !tc.noMembership {
				assert.NilError(t, suite.db.OrgMembership.Create().SetInput(ent.CreateOrgMembershipInput{
					OrganizationID: defaultOrgID,
					UserID:         member.ID,
					Role:           &enums.RoleMember,
					SSOExempt:      &tc.ssoExempt,
				}).Exec(setupCtx))
			}

			assert.NilError(t, suite.db.UserSetting.UpdateOneID(member.UserInfo.Edges.Setting.ID).
				SetDefaultOrgID(defaultOrgID).
				Exec(setupCtx))

			deleteCtx := ent.NewContext(auth.NewTestContextWithOrgID(member.ID, member.OrganizationID), suite.db)
			assert.NilError(t, suite.db.Organization.DeleteOneID(member.OrganizationID).Exec(deleteCtx))

			ec, err := echocontext.EchoContextFromContext(deleteCtx)
			assert.NilError(t, err)

			response := http.Response{Header: ec.Response().Header()}
			accessCookie, ok := cookieMap(response.Cookies())[auth.AccessTokenCookie]
			assert.Assert(t, ok)

			expectedOrgID := member.PersonalOrgID
			if tc.expectedDefault {
				expectedOrgID = defaultOrgID
			}

			assert.Check(t, is.Equal(expectedOrgID, accessTokenClaims(t, accessCookie.Value)["org"]))
		})
	}
}
