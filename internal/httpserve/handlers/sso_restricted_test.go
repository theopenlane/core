package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/organizationsetting"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/usersetting"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/validator"
	"github.com/theopenlane/core/v2/internal/httpserve/serveropts"
)

// TestSwitchHandlerSSORestricted verifies an sso session cannot switch organizations
func TestSwitchHandlerSSORestricted(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "switch", suite.h.SwitchHandler)

	ctx := auth.WithInternalOperationContext(context.Background())

	owner := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	member := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})

	suite.addOrganizationMember(owner.OrganizationID, member.ID)

	memberCtx := ent.NewContext(auth.WithInternalOperationContext(auth.NewTestContextWithOrgID(member.ID, owner.OrganizationID)), suite.db)

	suite.db.UserSetting.UpdateOneID(member.UserInfo.Edges.Setting.ID).SetDefaultOrgID(member.OrganizationID).ExecX(memberCtx)

	testCases := []struct {
		name       string
		ctx        context.Context
		needsLogin bool
	}{
		{
			name:       "sso session must sign in to enter another organization",
			ctx:        auth.WithCallerSSOOrganization(member.UserCtx, member.OrganizationID),
			needsLogin: true,
		},
		{
			name: "session without an identity provider organization can switch",
			ctx:  member.UserCtx,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(models.SwitchOrganizationRequest{TargetOrganizationID: owner.OrganizationID})
			assert.NilError(t, err)

			req := httptest.NewRequest(http.MethodPost, "/switch", strings.NewReader(string(body)))
			req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

			rec := httptest.NewRecorder()
			suite.e.ServeHTTP(rec, req.WithContext(tc.ctx))

			assert.Assert(t, is.Equal(http.StatusOK, rec.Code))

			var out models.SwitchOrganizationResponse
			assert.NilError(t, json.NewDecoder(rec.Body).Decode(&out))
			assert.Check(t, is.Equal(tc.needsLogin, out.NeedsLogin))
			assert.Check(t, is.Equal(tc.needsLogin, out.AccessToken == ""))

			setting, err := suite.db.UserSetting.Query().Where(usersetting.UserID(member.ID)).WithDefaultOrg().Only(memberCtx)
			assert.NilError(t, err)
			assert.Check(t, is.Equal(member.OrganizationID, setting.Edges.DefaultOrg.ID))
		})
	}
}

// TestOrgInviteAcceptSSORestricted verifies an sso session cannot accept an invitation to another organization
func TestOrgInviteAcceptSSORestricted(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("GET", "invite", suite.h.OrganizationInviteAccept)

	ctx := auth.WithInternalOperationContext(context.Background())

	owner := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	recipient := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})

	ownerCtx := ent.NewContext(auth.WithInternalOperationContext(owner.UserCtx), suite.db)

	inv, err := suite.db.Invite.Create().SetRecipient(recipient.UserInfo.Email).Save(ownerCtx)
	assert.NilError(t, err)

	req := httptest.NewRequest(http.MethodGet, "/invite?token="+inv.Token, nil)
	rec := httptest.NewRecorder()

	suite.e.ServeHTTP(rec, req.WithContext(auth.WithCallerSSOOrganization(recipient.UserCtx, recipient.OrganizationID)))

	assert.Assert(t, is.Equal(http.StatusOK, rec.Code))

	var out models.InviteResponse
	assert.NilError(t, json.NewDecoder(rec.Body).Decode(&out))
	assert.Check(t, out.NeedsLogin)
	assert.Check(t, is.Equal("", out.AccessToken))

	joined, err := suite.db.OrgMembership.Query().
		Where(orgmembership.UserID(recipient.ID), orgmembership.OrganizationID(owner.OrganizationID)).
		Exist(ownerCtx)
	assert.NilError(t, err)
	assert.Check(t, !joined)
}

// TestVirtualEmailsRejected verifies no user or invitation can carry the email of a virtual identity
func TestVirtualEmailsRejected(t *testing.T) {
	suite := suite.setupParallelTest(t)

	ctx := auth.WithInternalOperationContext(context.Background())

	testUser := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	userCtx := ent.NewContext(auth.WithInternalOperationContext(testUser.UserCtx), suite.db)

	for _, email := range []string{auth.SupportEmail, auth.IntegrationEmail} {
		t.Run(email, func(t *testing.T) {
			_, err := suite.db.User.Create().
				SetEmail(email).
				SetFirstName("Virtual").
				SetLastName("Identity").
				SetLastLoginProvider(enums.AuthProviderCredentials).
				Save(userCtx)
			assert.ErrorIs(t, err, validator.ErrEmailNotAllowed)

			err = suite.db.User.UpdateOneID(testUser.ID).SetEmail(email).Exec(userCtx)
			assert.ErrorIs(t, err, validator.ErrEmailNotAllowed)

			_, err = suite.db.Invite.Create().SetRecipient(email).Save(userCtx)
			assert.ErrorIs(t, err, validator.ErrEmailNotAllowed)
		})
	}
}

// TestBackfillJoinRequestOptIn verifies the backfill turns matching domain joins off for organizations that had them on
func TestBackfillJoinRequestOptIn(t *testing.T) {
	suite := suite.setupParallelTest(t)

	ctx := auth.WithInternalOperationContext(context.Background())

	owner := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	ownerCtx := ent.NewContext(auth.WithInternalOperationContext(owner.UserCtx), suite.db)

	updated, err := suite.db.OrganizationSetting.Update().
		Where(organizationsetting.OrganizationID(owner.OrganizationID)).
		SetAllowMatchingDomainsAutojoin(true).
		Save(ownerCtx)
	assert.NilError(t, err)
	assert.Assert(t, is.Equal(1, updated))

	backfillCtx := ent.NewContext(auth.WithCaller(context.Background(), serveropts.BackfillCaller()), suite.db)
	assert.NilError(t, serveropts.BackfillJoinRequestOptIn(backfillCtx, suite.db))

	setting, err := suite.db.OrganizationSetting.Query().
		Where(organizationsetting.OrganizationID(owner.OrganizationID)).
		Only(ownerCtx)
	assert.NilError(t, err)
	assert.Check(t, !setting.AllowMatchingDomainsAutojoin)
}

// TestSSORestrictedAccountMutations verifies an sso session cannot change account credentials, delete the account, or mint tokens for other organizations
func TestSSORestrictedAccountMutations(t *testing.T) {
	suite := suite.setupParallelTest(t)

	ctx := auth.WithInternalOperationContext(context.Background())

	testUser := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})

	userCtx := ent.NewContext(testUser.UserCtx, suite.db)
	ssoCtx := ent.NewContext(auth.WithCallerSSOOrganization(testUser.UserCtx, testUser.OrganizationID), suite.db)
	otherOrgSSOCtx := ent.NewContext(auth.WithCallerSSOOrganization(testUser.UserCtx, ulids.New().String()), suite.db)

	t.Run("password change", func(t *testing.T) {
		err := suite.db.User.UpdateOneID(testUser.ID).SetPassword("0p3nl@n3rocks!-sso").Exec(ssoCtx)
		assert.ErrorIs(t, err, auth.ErrSSOSessionRestricted)

		err = suite.db.User.UpdateOneID(testUser.ID).ClearPassword().Exec(ssoCtx)
		assert.ErrorIs(t, err, auth.ErrSSOSessionRestricted)

		err = suite.db.User.UpdateOneID(testUser.ID).SetPassword("0p3nl@n3rocks!-user").Exec(userCtx)
		assert.NilError(t, err)
	})

	t.Run("personal access token cannot change credentials", func(t *testing.T) {
		tokenCtx := ent.NewContext(auth.WithCaller(context.Background(), &auth.Caller{
			SubjectID:          testUser.ID,
			OrganizationID:     testUser.OrganizationID,
			OrganizationIDs:    []string{testUser.OrganizationID},
			AuthenticationType: auth.PATAuthentication,
		}), suite.db)

		err := suite.db.User.UpdateOneID(testUser.ID).SetPassword("0p3nl@n3rocks!-token").Exec(tokenCtx)
		assert.ErrorIs(t, err, hooks.ErrCredentialChangeRequiresSession)

		err = suite.db.User.UpdateOneID(testUser.ID).SetEmail(strings.ToLower(ulids.New().String()) + "@theopenlane.io").Exec(tokenCtx)
		assert.ErrorIs(t, err, hooks.ErrCredentialChangeRequiresSession)

		err = suite.db.User.UpdateOneID(testUser.ID).SetLastName("Renamed").Exec(tokenCtx)
		assert.NilError(t, err)
	})

	t.Run("email change", func(t *testing.T) {
		err := suite.db.User.UpdateOneID(testUser.ID).SetEmail(strings.ToLower(ulids.New().String()) + "@theopenlane.io").Exec(ssoCtx)
		assert.ErrorIs(t, err, auth.ErrSSOSessionRestricted)
	})

	t.Run("profile change is allowed", func(t *testing.T) {
		err := suite.db.User.UpdateOneID(testUser.ID).SetFirstName("Renamed").Exec(ssoCtx)
		assert.NilError(t, err)
	})

	t.Run("personal access token", func(t *testing.T) {
		_, err := suite.db.PersonalAccessToken.Create().
			SetName(ulids.New().String()).
			AddOrganizationIDs(testUser.OrganizationID).
			Save(otherOrgSSOCtx)
		assert.ErrorIs(t, err, auth.ErrSSOSessionRestricted)

		_, err = suite.db.PersonalAccessToken.Create().
			SetName(ulids.New().String()).
			AddOrganizationIDs(testUser.OrganizationID).
			Save(ssoCtx)
		assert.NilError(t, err)
	})

	t.Run("account delete", func(t *testing.T) {
		err := suite.db.User.DeleteOneID(testUser.ID).Exec(ssoCtx)
		assert.ErrorIs(t, err, auth.ErrSSOSessionRestricted)
	})
}

// TestAuthMiddlewareSSORestriction verifies the auth middleware carries the identity provider organization of the access token onto the caller
func TestAuthMiddlewareSSORestriction(t *testing.T) {
	suite := suite.setupParallelTest(t)

	const callerPath = "/sso-restriction"

	suite.registerAuthenticatedTestHandler(http.MethodGet, callerPath, func(c echo.Context) error {
		ssoOrgID, _ := auth.SSOOrganizationIDFromContext(c.Request().Context())

		return c.String(http.StatusOK, ssoOrgID)
	})

	ctx := auth.WithInternalOperationContext(context.Background())

	testUser := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})

	testCases := []struct {
		name     string
		ssoOrgID string
	}{
		{
			name:     "access token issued by an identity provider restricts the caller",
			ssoOrgID: testUser.OrganizationID,
		},
		{
			name: "access token without an identity provider organization leaves the caller unrestricted",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			access, _, err := suite.h.TokenManager.CreateTokenPair(&tokens.Claims{
				Subject:  testUser.ID,
				UserID:   testUser.ID,
				OrgID:    testUser.OrganizationID,
				SSOOrgID: tc.ssoOrgID,
			})
			assert.NilError(t, err)

			req := httptest.NewRequest(http.MethodGet, callerPath, nil)
			req.Header.Set(echo.HeaderAuthorization, "Bearer "+access)

			rec := httptest.NewRecorder()
			suite.e.ServeHTTP(rec, req)

			assert.Assert(t, is.Equal(http.StatusOK, rec.Code), rec.Body.String())
			assert.Check(t, is.Equal(tc.ssoOrgID, rec.Body.String()))
		})
	}
}
