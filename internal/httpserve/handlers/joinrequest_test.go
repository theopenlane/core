package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/invite"
	"github.com/theopenlane/core/v2/internal/ent/generated/notification"
	"github.com/theopenlane/core/v2/internal/ent/generated/organizationsetting"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
)

// TestJoinRequest verifies a request to join is only recorded for an opted in organization and never adds the user without approval
func TestJoinRequest(t *testing.T) {
	suite := suite.setupParallelTest(t)

	suite.registerTestHandler("POST", "join-requests", suite.h.JoinRequestHandler)
	suite.registerTestHandler("GET", "join-requests/organizations", suite.h.JoinableOrganizationsHandler)
	suite.registerTestHandler("GET", "invite", suite.h.OrganizationInviteAccept)

	ctx := auth.WithInternalOperationContext(context.Background())

	domain := strings.ToLower(ulids.New().String()) + ".com"
	address := func() string {
		return strings.ToLower(ulids.New().String()) + "@" + domain
	}

	owner := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	requester := suite.userBuilderWithInput(ctx, &userInput{email: address(), confirmedUser: true})
	outsider := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	restricted := suite.userBuilderWithInput(ctx, &userInput{email: address(), confirmedUser: true})

	ownerCtx := ent.NewContext(auth.WithInternalOperationContext(owner.UserCtx), suite.db)

	member := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})
	admin := suite.userBuilderWithInput(ctx, &userInput{confirmedUser: true})

	suite.addOrganizationMember(owner.OrganizationID, member.ID)

	suite.db.OrgMembership.Create().SetInput(ent.CreateOrgMembershipInput{
		OrganizationID: owner.OrganizationID,
		UserID:         admin.ID,
		Role:           &enums.RoleAdmin,
	}).ExecX(ent.NewContext(auth.WithInternalOperationContext(auth.NewTestContextWithOrgID(admin.ID, owner.OrganizationID)), suite.db))

	notifiedOf := func(t *testing.T, userID string) bool {
		t.Helper()

		userCtx := ent.NewContext(auth.WithInternalOperationContext(auth.NewTestContextWithOrgID(userID, owner.OrganizationID)), suite.db)

		notified, err := suite.db.Notification.Query().
			Where(notification.UserID(userID), notification.OwnerID(owner.OrganizationID), notification.ObjectType("invite.join_request")).
			Exist(userCtx)
		assert.NilError(t, err)

		return notified
	}

	setOptIn := func(t *testing.T, enabled bool) {
		t.Helper()

		err := suite.db.OrganizationSetting.Update().
			Where(organizationsetting.OrganizationID(owner.OrganizationID)).
			SetAllowedEmailDomains([]string{domain}).
			SetAllowMatchingDomainsAutojoin(enabled).
			Exec(ownerCtx)
		assert.NilError(t, err)
	}

	request := func(t *testing.T, userCtx context.Context) *httptest.ResponseRecorder {
		t.Helper()

		body, err := json.Marshal(models.JoinRequest{OrganizationID: owner.OrganizationID})
		assert.NilError(t, err)

		req := httptest.NewRequest(http.MethodPost, "/join-requests", strings.NewReader(string(body)))
		req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

		rec := httptest.NewRecorder()
		suite.e.ServeHTTP(rec, req.WithContext(userCtx))

		return rec
	}

	joinable := func(t *testing.T, userCtx context.Context) models.JoinableOrganizationsResponse {
		t.Helper()

		rec := httptest.NewRecorder()
		suite.e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/join-requests/organizations", nil).WithContext(userCtx))
		assert.Assert(t, is.Equal(http.StatusOK, rec.Code))

		var out models.JoinableOrganizationsResponse
		assert.NilError(t, json.NewDecoder(rec.Body).Decode(&out))

		return out
	}

	pending := func(t *testing.T, email string) []*ent.Invite {
		t.Helper()

		invites, err := suite.db.Invite.Query().
			Where(invite.RecipientEqualFold(email), invite.OwnerID(owner.OrganizationID), invite.StatusIn(hooks.PendingInviteStatuses...)).
			All(ownerCtx)
		assert.NilError(t, err)

		return invites
	}

	isMember := func(t *testing.T, userID string) bool {
		t.Helper()

		member, err := suite.db.OrgMembership.Query().
			Where(orgmembership.UserID(userID), orgmembership.OrganizationID(owner.OrganizationID)).
			Exist(ownerCtx)
		assert.NilError(t, err)

		return member
	}

	t.Run("organization that has not opted in is not listed and rejects the request", func(t *testing.T) {
		setOptIn(t, false)

		assert.Check(t, is.Len(joinable(t, requester.UserCtx).Organizations, 0))

		rec := request(t, requester.UserCtx)
		assert.Check(t, is.Equal(http.StatusBadRequest, rec.Code))
		assert.Check(t, is.Len(pending(t, requester.UserInfo.Email), 0))
	})

	setOptIn(t, true)

	t.Run("user on another domain is not listed and is rejected", func(t *testing.T) {
		assert.Check(t, is.Len(joinable(t, outsider.UserCtx).Organizations, 0))

		rec := request(t, outsider.UserCtx)
		assert.Check(t, is.Equal(http.StatusBadRequest, rec.Code))
		assert.Check(t, is.Len(pending(t, outsider.UserInfo.Email), 0))
	})

	t.Run("user who has not confirmed their email is not listed and is rejected", func(t *testing.T) {
		unconfirmed := suite.userBuilderWithInput(ctx, &userInput{email: address()})

		assert.Check(t, is.Len(joinable(t, unconfirmed.UserCtx).Organizations, 0))

		rec := request(t, unconfirmed.UserCtx)
		assert.Check(t, is.Equal(http.StatusBadRequest, rec.Code))
		assert.Check(t, is.Len(pending(t, unconfirmed.UserInfo.Email), 0))
	})

	t.Run("request cannot be created for another user's email", func(t *testing.T) {
		outsiderCtx := ent.NewContext(auth.WithInternalOperationContext(auth.NewTestContextWithOrgID(outsider.ID, owner.OrganizationID)), suite.db)

		_, err := suite.db.Invite.Create().
			SetOwnerID(owner.OrganizationID).
			SetRecipient(requester.UserInfo.Email).
			SetJoinRequest(true).
			Save(outsiderCtx)
		assert.ErrorIs(t, err, hooks.ErrJoinRequestNotAllowed)
		assert.Check(t, is.Len(pending(t, requester.UserInfo.Email), 0))
	})

	t.Run("member cannot file a request on behalf of another user", func(t *testing.T) {
		_, err := suite.db.Invite.Create().
			SetRecipient(requester.UserInfo.Email).
			SetJoinRequest(true).
			Save(ownerCtx)
		assert.ErrorIs(t, err, hooks.ErrJoinRequestNotAllowed)
		assert.Check(t, is.Len(pending(t, requester.UserInfo.Email), 0))
	})

	t.Run("session issued by an identity provider must confirm first", func(t *testing.T) {
		restrictedCtx := auth.WithCallerSSOOrganization(restricted.UserCtx, restricted.OrganizationID)

		listed := joinable(t, restrictedCtx)
		assert.Check(t, listed.NeedsLogin)
		assert.Check(t, is.Len(listed.Organizations, 0))

		rec := request(t, restrictedCtx)
		assert.Assert(t, is.Equal(http.StatusOK, rec.Code))

		var out models.JoinRequestResponse
		assert.NilError(t, json.NewDecoder(rec.Body).Decode(&out))
		assert.Check(t, out.NeedsLogin)
		assert.Check(t, is.Len(pending(t, restricted.UserInfo.Email), 0))
	})

	t.Run("matching user is listed and the request waits for approval", func(t *testing.T) {
		listed := joinable(t, requester.UserCtx)
		assert.Assert(t, is.Len(listed.Organizations, 1))
		assert.Check(t, is.Equal(owner.OrganizationID, listed.Organizations[0].ID))
		assert.Check(t, !listed.Organizations[0].Requested)

		rec := request(t, requester.UserCtx)
		assert.Assert(t, is.Equal(http.StatusCreated, rec.Code), rec.Body.String())

		invites := pending(t, requester.UserInfo.Email)
		assert.Assert(t, is.Len(invites, 1))
		assert.Check(t, invites[0].JoinRequest)
		assert.Check(t, is.Equal(enums.ApprovalRequired, invites[0].Status))
		assert.Check(t, is.Equal(enums.RoleMember, invites[0].Role))
		assert.Check(t, is.Equal(requester.ID, invites[0].RequestorID))
		assert.Check(t, !isMember(t, requester.ID))

		assert.Check(t, notifiedOf(t, owner.ID))
		assert.Check(t, notifiedOf(t, admin.ID))
		assert.Check(t, !notifiedOf(t, member.ID))

		orgWide, err := suite.db.Notification.Query().
			Where(notification.UserIDIsNil(), notification.OwnerID(owner.OrganizationID), notification.ObjectType("invite.join_request")).
			Exist(ownerCtx)
		assert.NilError(t, err)
		assert.Check(t, !orgWide)

		assert.Check(t, joinable(t, requester.UserCtx).Organizations[0].Requested)
	})

	t.Run("second request is rejected", func(t *testing.T) {
		rec := request(t, requester.UserCtx)
		assert.Check(t, is.Equal(http.StatusBadRequest, rec.Code))
		assert.Check(t, is.Len(pending(t, requester.UserInfo.Email), 1))
	})

	t.Run("inviting a user with a pending request is rejected", func(t *testing.T) {
		_, err := suite.db.Invite.Create().SetRecipient(requester.UserInfo.Email).Save(ownerCtx)
		assert.ErrorIs(t, err, hooks.ErrJoinRequestPending)
	})

	t.Run("request cannot be accepted with its token", func(t *testing.T) {
		invites := pending(t, requester.UserInfo.Email)
		assert.Assert(t, is.Len(invites, 1))

		rec := httptest.NewRecorder()
		suite.e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/invite?token="+invites[0].Token, nil).WithContext(requester.UserCtx))

		assert.Check(t, is.Equal(http.StatusBadRequest, rec.Code))
		assert.Check(t, !isMember(t, requester.ID))
	})

	t.Run("requester cannot approve their own request", func(t *testing.T) {
		invites := pending(t, requester.UserInfo.Email)
		assert.Assert(t, is.Len(invites, 1))

		requesterCtx := ent.NewContext(requester.UserCtx, suite.db)

		err := suite.db.Invite.UpdateOneID(invites[0].ID).SetStatus(enums.InvitationAccepted).Exec(requesterCtx)
		assert.Check(t, err != nil)
		assert.Check(t, !isMember(t, requester.ID))

		internalRequesterCtx := auth.WithInternalOperationContext(requesterCtx)

		err = suite.db.Invite.UpdateOneID(invites[0].ID).SetStatus(enums.InvitationAccepted).Exec(internalRequesterCtx)
		assert.Check(t, err != nil)
		assert.Check(t, !isMember(t, requester.ID))

		// even with the organization in context and privacy bypassed, the requester is refused as their own approver
		selfApproveCtx := ent.NewContext(auth.WithInternalOperationContext(auth.NewTestContextWithOrgID(requester.ID, owner.OrganizationID)), suite.db)

		err = suite.db.Invite.UpdateOneID(invites[0].ID).SetStatus(enums.InvitationAccepted).Exec(selfApproveCtx)
		assert.ErrorIs(t, err, ent.ErrPermissionDenied)
		assert.Check(t, !isMember(t, requester.ID))
	})

	t.Run("member who is not an admin cannot approve or decline the request", func(t *testing.T) {
		invites := pending(t, requester.UserInfo.Email)
		assert.Assert(t, is.Len(invites, 1))

		memberCtx := ent.NewContext(auth.NewTestContextWithOrgID(member.ID, owner.OrganizationID), suite.db)

		err := suite.db.Invite.UpdateOneID(invites[0].ID).SetStatus(enums.InvitationAccepted).Exec(memberCtx)
		assert.Check(t, err != nil)

		err = suite.db.Invite.UpdateOneID(invites[0].ID).SetRole(enums.RoleMember).SetStatus(enums.InvitationAccepted).Exec(memberCtx)
		assert.Check(t, err != nil)

		err = suite.db.Invite.DeleteOneID(invites[0].ID).Exec(memberCtx)
		assert.Check(t, err != nil)

		assert.Check(t, !isMember(t, requester.ID))
		assert.Check(t, is.Len(pending(t, requester.UserInfo.Email), 1))
	})

	t.Run("declining keeps the request as declined and lets the user ask again", func(t *testing.T) {
		rec := request(t, restricted.UserCtx)
		assert.Assert(t, is.Equal(http.StatusCreated, rec.Code), rec.Body.String())

		invites := pending(t, restricted.UserInfo.Email)
		assert.Assert(t, is.Len(invites, 1))

		memberCtx := ent.NewContext(auth.NewTestContextWithOrgID(member.ID, owner.OrganizationID), suite.db)
		approverCtx := ent.NewContext(owner.UserCtx, suite.db)

		err := suite.db.Invite.UpdateOneID(invites[0].ID).SetStatus(enums.InvitationDeclined).Exec(memberCtx)
		assert.Check(t, err != nil)
		assert.Check(t, is.Len(pending(t, restricted.UserInfo.Email), 1))

		err = suite.db.Invite.UpdateOneID(invites[0].ID).SetStatus(enums.InvitationDeclined).Exec(approverCtx)
		assert.NilError(t, err)

		declined, err := suite.db.Invite.Query().Where(invite.ID(invites[0].ID)).Only(ownerCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.InvitationDeclined, declined.Status))
		assert.Check(t, is.Len(pending(t, restricted.UserInfo.Email), 0))
		assert.Check(t, !isMember(t, restricted.ID))

		err = suite.db.Invite.UpdateOneID(invites[0].ID).SetStatus(enums.InvitationDeclined).Exec(approverCtx)
		assert.ErrorIs(t, err, hooks.ErrInviteNotPending)

		err = suite.db.Invite.UpdateOneID(invites[0].ID).SetStatus(enums.InvitationAccepted).Exec(approverCtx)
		assert.ErrorIs(t, err, hooks.ErrInviteNotPending)
		assert.Check(t, !isMember(t, restricted.ID))

		listed := joinable(t, restricted.UserCtx)
		assert.Assert(t, is.Len(listed.Organizations, 1))
		assert.Check(t, !listed.Organizations[0].Requested)

		rec = request(t, restricted.UserCtx)
		assert.Check(t, is.Equal(http.StatusCreated, rec.Code), rec.Body.String())
		assert.Check(t, is.Len(pending(t, restricted.UserInfo.Email), 1))
	})

	t.Run("approval adds the requester and records who approved", func(t *testing.T) {
		invites := pending(t, requester.UserInfo.Email)
		assert.Assert(t, is.Len(invites, 1))

		approverCtx := ent.NewContext(owner.UserCtx, suite.db)

		err := suite.db.Invite.UpdateOneID(invites[0].ID).SetRole(enums.RoleSuperAdmin).SetSSOExempt(true).Exec(approverCtx)
		assert.NilError(t, err)

		err = suite.db.Invite.UpdateOneID(invites[0].ID).SetStatus(enums.InvitationAccepted).Exec(approverCtx)
		assert.NilError(t, err)

		membership, err := suite.db.OrgMembership.Query().
			Where(orgmembership.UserID(requester.ID), orgmembership.OrganizationID(owner.OrganizationID)).
			Only(ownerCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.RoleMember, membership.Role))
		assert.Check(t, !membership.SSOExempt)

		assert.Check(t, isMember(t, requester.ID))
		assert.Check(t, is.Len(pending(t, requester.UserInfo.Email), 0))

		approved, err := suite.db.Invite.Query().
			Where(invite.ID(invites[0].ID)).
			Only(ownerCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.InvitationAccepted, approved.Status))
		assert.Assert(t, approved.ApprovedBy != nil)
		assert.Check(t, is.Equal(owner.ID, *approved.ApprovedBy))
		assert.Check(t, approved.ApprovedAt != nil)

		assert.Check(t, is.Len(joinable(t, requester.UserCtx).Organizations, 0))

		err = suite.db.Invite.UpdateOneID(invites[0].ID).SetStatus(enums.InvitationAccepted).Exec(approverCtx)
		assert.ErrorIs(t, err, hooks.ErrInviteNotPending)
	})
}
