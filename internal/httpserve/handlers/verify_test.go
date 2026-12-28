package handlers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/theopenlane/utils/ulids"

	"github.com/theopenlane/echox/middleware/echocontext"

	"github.com/theopenlane/core/common/enums"
	coremodels "github.com/theopenlane/core/common/models"
	models "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/emailverificationtoken"
	"github.com/theopenlane/core/v2/internal/ent/generated/invite"
	"github.com/theopenlane/core/v2/internal/ent/generated/organizationsetting"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmodule"
	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
	"github.com/theopenlane/iam/auth"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestVerifyHandler(t *testing.T) {
	suite := suite.setupTest(t)

	// add handler
	suite.registerTestHandler("GET", "verify", suite.h.VerifyEmail)

	ec := echocontext.NewTestEchoContext().Request().Context()

	expiredTTL := time.Now().AddDate(0, 0, -1).Format(time.RFC3339Nano)

	testCases := []struct {
		name            string
		userConfirmed   bool
		email           string
		ttl             string
		tokenSet        bool
		expectedMessage string
		expectedStatus  int
		expectedSubject string
	}{
		{
			name:            "happy path, unconfirmed user",
			userConfirmed:   false,
			email:           "mitb@theopenlane.io",
			tokenSet:        true,
			expectedMessage: "success",
			expectedStatus:  http.StatusOK,
			expectedSubject: "Welcome to",
		},
		{
			name:            "already confirmed user is rejected as single-use",
			userConfirmed:   true,
			email:           "sitb@theopenlane.io",
			tokenSet:        true,
			expectedMessage: "already been verified",
			expectedStatus:  http.StatusBadRequest,
		},
		{
			name:            "missing token",
			userConfirmed:   true,
			email:           "santa@theopenlane.io",
			tokenSet:        false,
			expectedMessage: "token is required",
			expectedStatus:  http.StatusBadRequest,
		},
		{
			name:            "expired token, but not already confirmed",
			userConfirmed:   false,
			email:           "elf@theopenlane.io",
			tokenSet:        true,
			ttl:             expiredTTL,
			expectedMessage: "Token expired, a new token has been issued. Please check your email and try again.",
			expectedStatus:  http.StatusCreated,
			expectedSubject: "verify your email",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			suite.ClearTestData()

			// set privacy allow in order to allow the creation of the users without
			// authentication in the tests
			ctx := auth.WithInternalOperationContext(ec)

			// create user in the database
			userSetting := suite.db.UserSetting.Create().
				SetEmailConfirmed(tc.userConfirmed).
				SaveX(ctx)

			u := suite.db.User.Create().
				SetFirstName(gofakeit.FirstName()).
				SetLastName(gofakeit.LastName()).
				SetEmail(tc.email).
				SetPassword(validPassword).
				SetSetting(userSetting).
				SetLastLoginProvider(enums.AuthProviderCredentials).
				SetLastSeen(time.Now()).
				SaveX(ctx)

			user := handlers.User{
				FirstName: u.FirstName,
				LastName:  u.LastName,
				Email:     u.Email,
				ID:        u.ID,
			}

			// create token
			if err := user.CreateVerificationToken(); err != nil {
				assert.NilError(t, err)
			}

			if tc.ttl != "" {
				user.EmailVerificationExpires.String = tc.ttl
			}

			ttl, err := time.Parse(time.RFC3339Nano, user.EmailVerificationExpires.String)
			if err != nil {
				assert.NilError(t, err)
			}

			// store token in db
			internalCtx := auth.WithInternalOperationContext(ec)
			et := suite.db.EmailVerificationToken.Create().
				SetOwner(u).
				SetToken(user.EmailVerificationToken.String).
				SetEmail(user.Email).
				SetSecret(user.EmailVerificationSecret).
				SetTTL(ttl).
				SaveX(internalCtx)

			target := "/verify"
			if tc.tokenSet {
				target = fmt.Sprintf("/verify?token=%s", et.Token)
			}

			req := httptest.NewRequest(http.MethodGet, target, nil)

			// Set writer for tests that write on the response
			recorder := httptest.NewRecorder()

			// Using the ServerHTTP on echo will trigger the router and middleware
			suite.e.ServeHTTP(recorder, req)

			res := recorder.Result()
			defer res.Body.Close()

			assert.Check(t, is.Equal(tc.expectedStatus, recorder.Code))

			var out *models.VerifyResponse

			// parse request body
			if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
				t.Error("error parsing response", err)
			}

			if tc.expectedStatus >= http.StatusOK && tc.expectedStatus <= http.StatusCreated {
				assert.Check(t, is.Contains(out.Message, tc.expectedMessage))

				suite.WaitForEvents()

				msgs := suite.mockEmailSender().Messages()
				assert.Assert(t, len(msgs) > 0)
				assert.Check(t, is.Contains(msgs[0].Subject, tc.expectedSubject))
				assert.Check(t, is.DeepEqual([]string{tc.email}, msgs[0].To))
			} else {
				assert.Check(t, is.Contains(out.Error, tc.expectedMessage))
			}
		})
	}
}

func TestVerifyHandler_EmailChange(t *testing.T) {
	suite := suite.setupTest(t)

	suite.registerTestHandler("GET", "verify", suite.h.VerifyEmail)

	ec := echocontext.NewTestEchoContext().Request().Context()
	ctx := auth.WithInternalOperationContext(ec)

	user := suite.userBuilderWithInput(ctx, &userInput{
		password:      validPassword,
		confirmedUser: true,
	})

	suite.ClearTestData()

	userCtx := auth.NewTestContextWithOrgID(user.ID, user.OrganizationID)
	userCtx = ent.NewContext(userCtx, suite.db)

	err := suite.db.User.UpdateOneID(user.ID).
		SetEmail(strings.ToUpper(user.UserInfo.Email)).
		Exec(userCtx)
	assert.NilError(t, err)

	assert.Check(t, user.UserInfo.QuerySetting().OnlyX(ctx).EmailConfirmed)
	assert.Check(t, is.Equal(0, user.UserInfo.QueryEmailVerificationTokens().CountX(ctx)))

	previous := handlers.User{Email: user.UserInfo.Email}
	assert.NilError(t, previous.CreateVerificationToken())

	ttl, err := previous.GetVerificationExpires()
	assert.NilError(t, err)

	oldToken := suite.db.EmailVerificationToken.Create().
		SetOwner(user.UserInfo).
		SetEmail(user.UserInfo.Email).
		SetToken(previous.GetVerificationToken()).
		SetSecret(previous.EmailVerificationSecret).
		SetTTL(ttl).
		SaveX(ctx)

	newEmail := strings.ToLower(ulids.New().String()) + "@theopenlane.io"

	err = suite.db.User.UpdateOneID(user.ID).
		SetEmail(strings.ToUpper(newEmail)).
		Exec(userCtx)
	assert.NilError(t, err)

	assert.Check(t, !user.UserInfo.QuerySetting().OnlyX(ctx).EmailConfirmed)
	assert.Check(t, suite.db.EmailVerificationToken.GetX(ctx, oldToken.ID).TTL.Before(time.Now()))

	token, err := user.UserInfo.QueryEmailVerificationTokens().
		Where(emailverificationtoken.Email(newEmail)).
		Only(ctx)
	assert.NilError(t, err)

	suite.WaitForEvents()

	msgs := suite.mockEmailSender().Messages()
	assert.Assert(t, is.Len(msgs, 1))
	assert.Check(t, is.Contains(msgs[0].Subject, "verify your email"))
	assert.Check(t, is.DeepEqual([]string{newEmail}, msgs[0].To))
	assert.Check(t, is.Contains(msgs[0].Text+msgs[0].HTML, token.Token))

	testCases := []struct {
		name           string
		token          string
		expectedStatus int
		confirmed      bool
	}{
		{
			name:           "previous email token is rejected",
			token:          oldToken.Token,
			expectedStatus: http.StatusBadRequest,
		},
		{
			name:           "new email token confirms the address",
			token:          token.Token,
			expectedStatus: http.StatusOK,
			confirmed:      true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			target := fmt.Sprintf("/verify?token=%s", tc.token)
			req := httptest.NewRequest(http.MethodGet, target, nil)
			recorder := httptest.NewRecorder()

			suite.e.ServeHTTP(recorder, req)

			res := recorder.Result()
			defer res.Body.Close()

			assert.Assert(t, is.Equal(tc.expectedStatus, recorder.Code))

			var out models.VerifyResponse
			assert.NilError(t, json.NewDecoder(res.Body).Decode(&out))
			assert.Check(t, is.Equal(tc.confirmed, out.Success))
			assert.Check(t, is.Equal(tc.confirmed, user.UserInfo.QuerySetting().OnlyX(ctx).EmailConfirmed))
		})
	}
}

func TestVerifyHandler_AutoJoinMarksPendingInvitesAsAccepted(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("GET", "verify", suite.h.VerifyEmail)

	ec := echocontext.NewTestEchoContext().Request().Context()
	ctx := auth.WithInternalOperationContext(ec)

	orgOwner := suite.userBuilderWithInput(ctx, &userInput{
		password:      validPassword,
		confirmedUser: true,
	})
	ownerCtx := auth.WithInternalOperationContext(orgOwner.UserCtx)
	ownerCtx = ent.NewContext(ownerCtx, suite.db)

	allowedDomain := "autojoin-in-test.com"
	userEmail := fmt.Sprintf("%s@%s", ulids.New().String(), allowedDomain)

	org, err := suite.db.Organization.Get(ownerCtx, orgOwner.OrganizationID)
	assert.NilError(t, err)

	orgSetting, err := org.Setting(ownerCtx)
	assert.NilError(t, err)

	suite.db.OrganizationSetting.UpdateOneID(orgSetting.ID).
		SetAllowedEmailDomains([]string{allowedDomain}).
		SetAllowMatchingDomainsAutojoin(true).
		SetMultifactorAuthEnforced(true).
		ExecX(ownerCtx)

	userSetting := suite.db.UserSetting.Create().
		SetEmailConfirmed(false).
		SaveX(ownerCtx)

	u := suite.db.User.Create().
		SetFirstName(gofakeit.FirstName()).
		SetLastName(gofakeit.LastName()).
		SetEmail(userEmail).
		SetPassword(validPassword).
		SetSetting(userSetting).
		SetLastLoginProvider(enums.AuthProviderCredentials).
		SetLastSeen(time.Now()).
		SaveX(ownerCtx)

	invitation := suite.db.Invite.Create().
		SetRecipient(userEmail).
		SetOwnerID(orgOwner.OrganizationID).
		SetStatus(enums.InvitationSent).
		SaveX(ownerCtx)

	assert.Check(t, is.DeepEqual(enums.InvitationSent, invitation.Status))

	user := handlers.User{
		FirstName: u.FirstName,
		LastName:  u.LastName,
		Email:     u.Email,
		ID:        u.ID,
	}

	assert.NilError(t, user.CreateVerificationToken())

	ttl, err := time.Parse(time.RFC3339Nano, user.EmailVerificationExpires.String)
	assert.NilError(t, err)

	et := suite.db.EmailVerificationToken.Create().
		SetOwner(u).
		SetToken(user.EmailVerificationToken.String).
		SetEmail(user.Email).
		SetSecret(user.EmailVerificationSecret).
		SetTTL(ttl).
		SaveX(ownerCtx)

	target := fmt.Sprintf("/verify?token=%s", et.Token)
	req := httptest.NewRequest(http.MethodGet, target, nil)
	recorder := httptest.NewRecorder()

	suite.e.ServeHTTP(recorder, req)

	res := recorder.Result()
	defer res.Body.Close()

	assert.Assert(t, is.Equal(http.StatusOK, recorder.Code))

	var out models.VerifyResponse
	assert.NilError(t, json.NewDecoder(res.Body).Decode(&out))
	assert.Check(t, out.TFASetupRequired)
	claims := accessTokenClaims(t, out.AccessToken)
	assert.Check(t, is.Equal(org.ID, claims["org"]))
	assert.Check(t, is.Equal(true, claims["tfa_enrollment_required"]))

	// the invite should be deleted after acceptance
	_, err = suite.db.Invite.Query().
		Where(
			invite.ID(invitation.ID),
		).
		Only(ownerCtx)
	assert.Assert(t, err != nil)
	assert.Check(t, ent.IsNotFound(err))

	// check if user is a member of the organization
	exists, err := suite.db.OrgMembership.Query().
		Where(
			orgmembership.UserID(u.ID),
			orgmembership.OrganizationID(orgOwner.OrganizationID),
		).
		Exist(ownerCtx)
	assert.NilError(t, err)
	assert.Check(t, exists)
}

func TestVerifyHandler_AutoJoinSkipsInactiveOrgs(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("GET", "verify", suite.h.VerifyEmail)

	ec := echocontext.NewTestEchoContext().Request().Context()
	ctx := auth.WithInternalOperationContext(ec)

	const allowedDomain = "expired-autojoin.com"

	inactiveOwner := suite.userBuilder(ctx)
	baseOnlyOwner := suite.userBuilder(ctx)
	activeOwner := suite.userBuilder(ctx)

	testCases := []struct {
		name               string
		owner              testUserDetails
		expectedMembership bool
	}{
		{
			name:               "active non-base module",
			owner:              activeOwner,
			expectedMembership: true,
		},
		{
			name:               "all modules inactive",
			owner:              inactiveOwner,
			expectedMembership: false,
		},
		{
			name:               "only base module remains",
			owner:              baseOnlyOwner,
			expectedMembership: false,
		},
	}

	for _, tc := range testCases {
		updated, err := suite.db.OrganizationSetting.Update().
			Where(organizationsetting.OrganizationID(tc.owner.OrganizationID)).
			SetAllowedEmailDomains([]string{allowedDomain}).
			SetAllowMatchingDomainsAutojoin(true).
			Save(tc.owner.UserCtx)
		assert.NilError(t, err)
		assert.Equal(t, updated, 1)
	}

	updated, err := suite.db.OrgModule.Update().
		Where(orgmodule.OwnerID(inactiveOwner.OrganizationID)).
		SetActive(false).
		Save(inactiveOwner.UserCtx)
	assert.NilError(t, err)
	assert.Assert(t, updated > 0)

	removed, err := suite.db.OrgModule.Delete().
		Where(
			orgmodule.OwnerID(baseOnlyOwner.OrganizationID),
			orgmodule.ModuleNEQ(coremodels.CatalogBaseModule),
		).
		Exec(baseOnlyOwner.UserCtx)
	assert.NilError(t, err)
	assert.Assert(t, removed > 0)

	member := suite.userBuilderWithInput(ctx, &userInput{
		email:    ulids.New().String() + "@" + allowedDomain,
		password: validPassword,
	})

	user := handlers.User{
		FirstName: member.UserInfo.FirstName,
		LastName:  member.UserInfo.LastName,
		Email:     member.UserInfo.Email,
		ID:        member.ID,
	}
	assert.NilError(t, user.CreateVerificationToken())

	ttl, err := time.Parse(time.RFC3339Nano, user.EmailVerificationExpires.String)
	assert.NilError(t, err)

	et := suite.db.EmailVerificationToken.Create().
		SetOwner(member.UserInfo).
		SetToken(user.EmailVerificationToken.String).
		SetEmail(user.Email).
		SetSecret(user.EmailVerificationSecret).
		SetTTL(ttl).
		SaveX(member.UserCtx)

	target := fmt.Sprintf("/verify?token=%s", et.Token)
	req := httptest.NewRequest(http.MethodGet, target, nil)
	recorder := httptest.NewRecorder()

	suite.e.ServeHTTP(recorder, req)

	assert.Assert(t, is.Equal(http.StatusOK, recorder.Code))

	var out models.VerifyResponse
	assert.NilError(t, json.NewDecoder(recorder.Body).Decode(&out))
	claims := accessTokenClaims(t, out.AccessToken)
	assert.Check(t, is.Equal(activeOwner.OrganizationID, claims["org"]))

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			exists, err := suite.db.OrgMembership.Query().
				Where(
					orgmembership.UserID(user.ID),
					orgmembership.OrganizationID(tc.owner.OrganizationID),
				).
				Exist(tc.owner.UserCtx)
			assert.NilError(t, err)
			assert.Check(t, is.Equal(tc.expectedMembership, exists))
		})
	}
}

func TestVerifyHandler_AutoJoinWithModulesDisabled(t *testing.T) {
	suite := suite.setupTest(t)

	originalModules := suite.db.EntConfig.Modules

	t.Cleanup(func() {
		suite.db.EntConfig.Modules = originalModules
	})

	suite.registerTestHandler("GET", "verify", suite.h.VerifyEmail)

	ec := echocontext.NewTestEchoContext().Request().Context()
	ctx := auth.WithInternalOperationContext(ec)

	const allowedDomain = "modules-disabled-autojoin.com"

	owner := suite.userBuilder(ctx)

	_, err := suite.db.OrgModule.Delete().
		Where(orgmodule.OwnerID(owner.OrganizationID)).
		Exec(owner.UserCtx)
	assert.NilError(t, err)

	suite.db.EntConfig.Modules.Enabled = false

	updated, err := suite.db.OrganizationSetting.Update().
		Where(organizationsetting.OrganizationID(owner.OrganizationID)).
		SetAllowedEmailDomains([]string{allowedDomain}).
		SetAllowMatchingDomainsAutojoin(true).
		Save(owner.UserCtx)
	assert.NilError(t, err)
	assert.Equal(t, updated, 1)

	member := suite.userBuilderWithInput(ctx, &userInput{
		email:    ulids.New().String() + "@" + allowedDomain,
		password: validPassword,
	})

	user := handlers.User{
		FirstName: member.UserInfo.FirstName,
		LastName:  member.UserInfo.LastName,
		Email:     member.UserInfo.Email,
		ID:        member.ID,
	}
	assert.NilError(t, user.CreateVerificationToken())

	ttl, err := time.Parse(time.RFC3339Nano, user.EmailVerificationExpires.String)
	assert.NilError(t, err)

	et := suite.db.EmailVerificationToken.Create().
		SetOwner(member.UserInfo).
		SetToken(user.EmailVerificationToken.String).
		SetEmail(user.Email).
		SetSecret(user.EmailVerificationSecret).
		SetTTL(ttl).
		SaveX(member.UserCtx)

	target := fmt.Sprintf("/verify?token=%s", et.Token)
	req := httptest.NewRequest(http.MethodGet, target, nil)
	recorder := httptest.NewRecorder()

	suite.e.ServeHTTP(recorder, req)

	assert.Assert(t, is.Equal(http.StatusOK, recorder.Code))

	var out models.VerifyResponse
	assert.NilError(t, json.NewDecoder(recorder.Body).Decode(&out))
	claims := accessTokenClaims(t, out.AccessToken)
	assert.Check(t, is.Equal(owner.OrganizationID, claims["org"]))

	exists, err := suite.db.OrgMembership.Query().
		Where(
			orgmembership.UserID(user.ID),
			orgmembership.OrganizationID(owner.OrganizationID),
		).
		Exist(owner.UserCtx)
	assert.NilError(t, err)
	assert.Check(t, exists)
}
