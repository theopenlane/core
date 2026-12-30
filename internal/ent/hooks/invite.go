package hooks

import (
	"context"
	"strings"
	"time"

	"entgo.io/ent"
	openfga "github.com/openfga/go-sdk"
	"github.com/samber/lo"

	emaildef "github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/utils/ulids"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/invite"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/ent/hooks/contextx"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/privacy/token"
	"github.com/theopenlane/core/v2/internal/graphapi/gqlerrors"
	"github.com/theopenlane/core/v2/pkg/ssoutils"
	"github.com/theopenlane/logx"
)

// PendingInviteStatuses are the statuses of an invitation that has not been accepted or declined
var PendingInviteStatuses = []enums.InviteStatus{enums.InvitationSent, enums.ApprovalRequired, enums.InvitationExpired}

// HookInvite runs on invite create mutations
func HookInvite() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.InviteFunc(func(ctx context.Context, m *generated.InviteMutation) (generated.Value, error) {
			// validate the invite
			if err := validateCanCreateInvite(ctx, m); err != nil {
				logx.FromContext(ctx).Info().Err(err).Msg("unable to add user to specified organization")

				return nil, err
			}

			joinRequest, _ := m.JoinRequest()
			if joinRequest {
				if err := validateJoinRequest(ctx, m); err != nil {
					logx.FromContext(ctx).Info().Err(err).Msg("request to join organization rejected")

					return nil, err
				}
			}

			emailAddress, emailOK := m.Recipient()
			// lowercase the email so we are sure it matches later, this needs to be
			// done before the token is created
			if emailOK {
				m.SetRecipient(strings.ToLower(emailAddress))
			}

			// generate token based on recipient + target org ID
			m, err := setRecipientAndToken(m)
			if err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("unable to create verification token")

				return nil, err
			}

			// attempt to do the mutation for a new user invite
			var retValue ent.Value

			// check if the invite already exists
			existingInvite, err := getInvite(ctx, m)

			switch {
			case existingInvite != nil && err == nil && joinRequest:
				return nil, ErrInviteAlreadyExists
			case existingInvite != nil && err == nil && existingInvite.JoinRequest:
				return nil, ErrJoinRequestPending
			case existingInvite != nil && err == nil:
				// if the invite exists, update the token and resend
				logx.FromContext(ctx).Info().Msg("invitation for user already exists")

				// update invite instead
				retValue, err = updateInvite(ctx, m)
				if err != nil {
					logx.FromContext(ctx).Error().Err(err).Msg("unable to update invitation")

					return retValue, err
				}
			default:
				// create new invite
				retValue, err = next.Mutate(ctx, m)
				if err != nil {
					return retValue, err
				}
			}

			if joinRequest {
				return retValue, notifyJoinRequest(ctx, m.Client(), retValue)
			}

			orgID, _ := m.OwnerID()
			reqID, _ := m.RequestorID()
			tokenValue, _ := m.Token()

			role, _ := m.Role()

			orgName, err := organizationDisplayNameByID(ctx, m.Client(), orgID)
			if err != nil {
				return retValue, err
			}

			authType := auth.GetAuthzSubjectType(ctx)

			var inviterName string

			switch authType {
			case auth.UserSubjectType:
				requestor, reqErr := m.Client().User.Query().
					Where(user.ID(reqID)).
					Select(user.FieldFirstName).
					Only(ctx)
				if reqErr != nil {
					return retValue, reqErr
				}

				inviterName = requestor.FirstName
			case auth.ServiceSubjectType:
				inviterName = orgName
			default:
				return retValue, ErrInternalServerError
			}

			// check if the recipient already has an account so the invite link can route accordingly
			// the recipient is not yet visible to the inviter, the lookup is pinned to the invite email
			recipientExists, err := m.Client().User.Query().
				Where(user.EmailEqualFold(emailAddress)).
				Exist(auth.WithInternalReadContext(ctx))
			if err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("error checking recipient account existence")

				recipientExists = true
			}

			if err := sendSystemEmail(ctx, emaildef.InviteOp.Name(), emaildef.InviteRequest{
				Email:       emailAddress,
				InviterName: inviterName,
				OrgName:     orgName,
				Role:        string(role),
				Token:       tokenValue,
				NewUser:     !recipientExists,
			}); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("error sending email to user")

				return retValue, err
			}

			return retValue, nil
		})
	}, ent.OpCreate)
}

// HookInviteGroups checks the user has access to the groups specified in the invite mutation
// before allowing the mutation to proceed
// users must have edit access to the group to be able to add an invite
func HookInviteGroups() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.InviteFunc(func(ctx context.Context, m *generated.InviteMutation) (generated.Value, error) {
			// ensure user has access to any group IDs set
			groupIDs := m.GroupsIDs()
			if len(groupIDs) == 0 {
				return next.Mutate(ctx, m)
			}

			// get the user ID from the context
			userID, err := auth.GetSubjectIDFromContext(ctx)
			if err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("unable to get user ID from context")
				return nil, err
			}

			// check if the user has access to the groups
			for _, groupID := range groupIDs {
				// check if the user has access to the group
				ok, err := m.Authz.CheckGroupAccess(ctx, fgax.AccessCheck{
					SubjectID:   userID,
					SubjectType: auth.GetAuthzSubjectType(ctx),
					Relation:    fgax.CanEdit,
					ObjectID:    groupID,
				})
				if err != nil {
					logx.FromContext(ctx).Error().Err(err).Msg("unable to check group access")

					return nil, err
				} else if !ok {
					// user does not have access to the group, return an error
					logx.FromContext(ctx).Error().Msgf("user %s does not have access to group %s", userID, groupID)

					return nil, generated.ErrPermissionDenied
				}
			}

			return next.Mutate(ctx, m)
		})
	}, ent.OpCreate|ent.OpUpdate|ent.OpUpdateOne)
}

// HookInviteAccepted adds the user to the organization when the status is accepted
// and any groups specified in the invite
func HookInviteAccepted() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.InviteFunc(func(ctx context.Context, m *generated.InviteMutation) (generated.Value, error) {
			status, ok := m.Status()
			if ok && status == enums.InvitationDeclined {
				if err := requirePendingInvite(ctx, m); err != nil {
					return nil, err
				}
			}

			if !ok || status != enums.InvitationAccepted {
				// nothing to do here
				return next.Mutate(ctx, m)
			}

			ownerID, ownerOK := m.OwnerID()
			role, roleOK := m.Role()
			recipient, recipientOK := m.Recipient()
			ownershipTransfer, ownershipTransferOK := m.OwnershipTransfer()
			ssoExempt, ssoExemptOK := m.SSOExempt()
			groupIDs := m.GroupsIDs()

			// if we are missing any, get them from the db
			// this should happen on an update mutation
			id, _ := m.ID()
			if !ownerOK || !roleOK || !recipientOK || !ownershipTransferOK || !ssoExemptOK {
				// bypass interceptors that filters results
				invite, err := m.Client().Invite.Query().Where(invite.ID(id)).Only(ctx)
				if err != nil {
					logx.FromContext(ctx).Error().Err(err).Msg("unable to get existing invite")

					return nil, err
				}

				ownerID = invite.OwnerID
				role = invite.Role
				recipient = invite.Recipient
				ownershipTransfer = invite.OwnershipTransfer
				ssoExempt = invite.SSOExempt
			}

			// add the org to the authenticated context for querying
			ctx, err := auth.AddOrganizationIDToContext(ctx, ownerID)
			if err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("unable to add organization ID to context")
				return nil, err
			}

			// bypass interceptors that filters results
			internalCtx := auth.WithInternalOperationContext(ctx)

			inviteResp, err := m.Client().Invite.Query().WithGroups().Where(invite.ID(id)).Only(internalCtx)
			if err != nil {
				return nil, err
			}

			if !lo.Contains(PendingInviteStatuses, inviteResp.Status) {
				return nil, ErrInviteNotPending
			}

			// get the group IDs from the invite edges
			groups := inviteResp.Edges.Groups
			for _, group := range groups {
				groupIDs = append(groupIDs, group.ID)
			}

			// user must be authenticated to accept an invite, get their id from the context
			userID, err := auth.GetSubjectIDFromContext(ctx)
			if err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("unable to get user to add to organization")

				return nil, err
			}

			exemptionGrantedBy := inviteResp.RequestorID

			if inviteResp.JoinRequest {
				approverID := userID

				userID, err = joinRequestMember(ctx, m, inviteResp, approverID)
				if err != nil {
					logx.FromContext(ctx).Info().Err(err).Msg("request to join organization could not be approved")

					return nil, err
				}

				exemptionGrantedBy = approverID
				role = enums.RoleMember
				ssoExempt = false
				ownershipTransfer = false

				m.SetRole(role)
				m.SetSSOExempt(ssoExempt)
				m.SetOwnershipTransfer(ownershipTransfer)

				m.SetApprovedBy(approverID)
				m.SetApprovedAt(models.DateTime(time.Now()))
			}

			input := generated.CreateOrgMembershipInput{
				UserID:         userID,
				OrganizationID: ownerID,
				Role:           &role,
			}

			memberCreate := m.Client().OrgMembership.Create().SetInput(input)

			// grant the SSO exemption requested by the invitation, attributing it to the inviter
			// rather than the accepting user
			if ssoExempt || ownershipTransfer {
				reason := "granted via invitation"

				if ownershipTransfer {
					reason = "organization owner"
				}

				memberCreate.SetSSOExempt(true).
					SetSSOExemptReason(reason).
					SetSSOExemptGrantedBy(exemptionGrantedBy).
					SetSSOExemptGrantedAt(models.DateTime(time.Now()))
			}

			// add user to the inviting org, allow the context to bypass privacy checks
			if err := memberCreate.Exec(internalCtx); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("unable to add user to organization")

				return nil, err
			}

			// if this is an ownership transfer, set the current owner to super admin
			if ownershipTransfer {
				// find the current owner(s) of the organization
				currentOwners, err := m.Client().OrgMembership.Query().
					Where(
						orgmembership.OrganizationID(ownerID),
						orgmembership.RoleEQ(enums.RoleOwner),
						orgmembership.UserIDNEQ(userID), // exclude the new owner who was just added
					).
					All(internalCtx)
				if err != nil {
					logx.FromContext(ctx).Error().Err(err).Msg("unable to query current organization owners")
					return nil, err
				}

				for _, currentOwner := range currentOwners {
					updateOldOwner := m.Client().OrgMembership.UpdateOneID(currentOwner.ID).
						SetRole(enums.RoleSuperAdmin)

					// Unless explicitly set on the invite, mark the old owner as not sso exempt
					if !ssoExempt {
						updateOldOwner.SetSSOExempt(false).
							ClearSSOExemptReason()
					}

					// the ownership transfer marker lets the owner demotion past the hook that blocks direct owner changes
					if err := updateOldOwner.Exec(contextx.WithOwnershipTransfer(internalCtx)); err != nil {
						logx.FromContext(ctx).Error().Err(err).Str("user_id", currentOwner.UserID).Msg("unable to set current owner to super admin")
						return nil, err
					}
				}

				logx.FromContext(ctx).Info().Str("organization_id", ownerID).Str("new_owner_id", userID).Int("updated_owners", len(currentOwners)).Msg("organization ownership transfer completed")
			}

			// add the user to the group as member if any were specified
			builders := make([]*generated.GroupMembershipCreate, len(groupIDs))
			for i, groupID := range groupIDs {
				builders[i] = m.Client().GroupMembership.Create().SetUserID(userID).SetGroupID(groupID)
			}

			// add user to the group, allow the context to bypass privacy checks
			if err := m.Client().GroupMembership.CreateBulk(builders...).Exec(internalCtx); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("unable to add user to group")

				return nil, err
			}

			// finish the mutation
			retValue, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			// fetch org details to pass the name in the email
			org, err := m.Client().Organization.Query().Clone().Where(organization.ID(ownerID)).Only(ctx)
			if err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("unable to get organization")

				return retValue, err
			}

			if err := sendSystemEmail(ctx, emaildef.InviteJoinedOp.Name(), emaildef.InviteJoinedRequest{
				Email:   recipient,
				OrgName: org.DisplayName,
				OrgID:   ownerID,
			}); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("error sending email to user")

				return retValue, err
			}

			return retValue, err
		})
	}, ent.OpCreate|ent.OpUpdate|ent.OpUpdateOne)
}

// requirePendingInvite rejects declining an invitation that was already accepted or declined
func requirePendingInvite(ctx context.Context, m *generated.InviteMutation) error {
	id, _ := m.ID()

	pending, err := m.Client().Invite.Query().
		Where(invite.ID(id), invite.StatusIn(PendingInviteStatuses...)).
		Exist(ctx)
	if err != nil {
		return err
	}

	if !pending {
		return ErrInviteNotPending
	}

	return nil
}

// validateCanCreateInvite checks if the mutation is for a personal org and denies if true or
// if the user does not have access to that organization
func validateCanCreateInvite(ctx context.Context, m *generated.InviteMutation) error {
	orgID, ok := m.OwnerID()
	if !ok {
		return nil
	}

	org, err := m.Client().Organization.Query().
		WithSetting().
		Where(organization.ID(orgID)).
		Only(ctx)
	if err != nil {
		return err
	}

	if org.PersonalOrg {
		return ErrPersonalOrgsNoChildren
	}

	// check if the the email can be invited to the organization
	email, _ := m.Recipient()

	// make sure the user is not already a member of the org
	return checkUserAlreadyMember(ctx, m, email, orgID)
}

// validateJoinRequest checks the caller may ask to join the organization and pins the request to a pending member role
func validateJoinRequest(ctx context.Context, m *generated.InviteMutation) error {
	caller, ok := auth.CallerFromContext(ctx)
	if !ok || caller.SSOOrganizationID != "" {
		return ErrJoinRequestNotAllowed
	}

	orgID, _ := m.OwnerID()
	recipient, _ := m.Recipient()

	requester, err := m.Client().User.Query().
		WithSetting().
		Where(user.ID(caller.SubjectID)).
		Only(auth.WithInternalReadContext(ctx))
	if err != nil {
		return err
	}

	org, err := m.Client().Organization.Query().
		WithSetting().
		Where(organization.ID(orgID)).
		Only(ctx)
	if err != nil {
		return err
	}

	domainAllowed := ssoutils.DomainMatches(ssoutils.EmailDomain(requester.Email), org.Edges.Setting.AllowedEmailDomains)

	switch {
	case !requester.Edges.Setting.EmailConfirmed:
		return ErrJoinRequestNotAllowed
	case !strings.EqualFold(requester.Email, recipient):
		return ErrJoinRequestNotAllowed
	case !org.Edges.Setting.AllowMatchingDomainsAutojoin:
		return ErrJoinRequestNotAllowed
	case !domainAllowed:
		return ErrJoinRequestNotAllowed
	}

	m.SetStatus(enums.ApprovalRequired)
	m.SetRole(enums.RoleMember)
	m.SetOwnershipTransfer(false)
	m.SetSSOExempt(false)

	return nil
}

// joinRequestMember returns the user a request to join adds, once the approver is confirmed to be someone else
func joinRequestMember(ctx context.Context, m *generated.InviteMutation, request *generated.Invite, approverID string) (string, error) {
	if token.OrgInviteTokenFromContext(ctx) != nil || request.RequestorID == "" || request.RequestorID == approverID {
		return "", generated.ErrPermissionDenied
	}

	requester, err := m.Client().User.Query().
		Where(user.ID(request.RequestorID)).
		Select(user.FieldEmail).
		Only(auth.WithInternalReadContext(ctx))
	if err != nil {
		return "", err
	}

	if !strings.EqualFold(requester.Email, request.Recipient) {
		return "", ErrJoinRequestNotAllowed
	}

	return requester.ID, nil
}

// joinRequestObjectType is the notification object type for a request to join an organization
const joinRequestObjectType = "invite.join_request"

// notifyJoinRequest tells each user who can approve the request, in app and by email, that a user asked to join
func notifyJoinRequest(ctx context.Context, client *generated.Client, created ent.Value) error {
	request, ok := created.(*generated.Invite)
	if !ok {
		return ErrInternalServerError
	}

	approvers, err := client.Authz.ListUserRequest(ctx, fgax.ListRequest{
		ObjectID:   request.OwnerID,
		ObjectType: generated.TypeOrganization,
		Relation:   rule.JoinRequestApprovalRelation,
	})
	if err != nil {
		return err
	}

	approverIDs := lo.Map(approvers.GetUsers(), func(approver openfga.User, _ int) string {
		return approver.Object.Id
	})

	if len(approverIDs) == 0 {
		return nil
	}

	internalCtx := auth.WithInternalOperationContext(ctx)

	for _, approverID := range approverIDs {
		err := client.Notification.Create().
			SetNotificationType(enums.NotificationTypeUser).
			SetObjectType(joinRequestObjectType).
			SetTitle("New request to join").
			SetBody(request.Recipient + " has asked to join your organization.").
			SetTopic(enums.NotificationTopicApproval).
			SetData(map[string]any{
				"invite_id": request.ID,
				"email":     request.Recipient,
				"url":       emaildef.JoinRequestPath,
			}).
			SetUserID(approverID).
			SetOwnerID(request.OwnerID).
			Exec(internalCtx)
		if err != nil {
			return err
		}
	}

	var emails []string

	err = client.User.Query().
		Where(user.IDIn(approverIDs...)).
		Select(user.FieldEmail).
		Scan(auth.WithInternalReadContext(ctx), &emails)
	if err != nil {
		return err
	}

	emails = lo.Uniq(lo.Filter(emails, func(email string, _ int) bool {
		return email != ""
	}))

	if len(emails) == 0 {
		return nil
	}

	orgName, err := organizationDisplayNameByID(internalCtx, client, request.OwnerID)
	if err != nil {
		return err
	}

	return sendSystemEmail(ctx, emaildef.JoinRequestOp.Name(), emaildef.JoinRequestEmail{
		Email: emails[0], Recipients: emails,
		OrgName:        orgName,
		OrgID:          request.OwnerID,
		RequesterEmail: request.Recipient,
	})
}

func checkUserAlreadyMember(ctx context.Context, m *generated.InviteMutation, email, orgID string) error {
	if email == "" {
		return nil
	}

	internalCtx := auth.WithInternalReadContext(ctx)

	user, err := m.Client().User.Query().
		Where(user.EmailEqualFold(email)).
		Only(internalCtx)
	if generated.IsNotFound(err) {
		return nil
	}

	if err != nil {
		return err
	}

	_, err = m.Client().OrgMembership.Query().
		Where(orgmembership.UserID(user.ID)).
		Where(orgmembership.OrganizationID(orgID)).
		Only(internalCtx)
	if generated.IsNotFound(err) {
		return nil
	}

	if err != nil {
		return err
	}

	return ErrUserAlreadyOrgMember
}

// setRecipientAndToken function is responsible for generating a invite token based on the
// recipient's email and the target organization ID
func setRecipientAndToken(m *generated.InviteMutation) (*generated.InviteMutation, error) {
	email, ok := m.Recipient()
	if !ok || email == "" {
		return nil, ErrMissingRecipientEmail
	}

	owner, _ := m.OwnerID()

	oid, err := ulids.Parse(owner)
	if err != nil {
		return nil, err
	}

	verify, err := tokens.NewOrgInvitationToken(email, oid)
	if err != nil {
		return nil, err
	}

	token, secret, err := verify.Sign()
	if err != nil {
		return nil, err
	}

	// set values on mutation
	m.SetToken(token)
	m.SetExpires(verify.ExpiresAt)
	m.SetSecret(secret)

	return m, nil
}

var maxAttempts = 5

// updateInvite if the invite already exists, set a new token, secret, expiration, and increment the attempts
// error at max attempts to resend
func updateInvite(ctx context.Context, m *generated.InviteMutation) (*generated.Invite, error) {
	// get the existing invite by recipient and owner
	rec, _ := m.Recipient()
	ownerID, _ := m.OwnerID()

	invite, err := m.Client().Invite.Query().Where(invite.Recipient(rec)).Where(invite.OwnerID(ownerID)).Where(invite.StatusIn(PendingInviteStatuses...)).Only(ctx)
	if err != nil {
		return nil, err
	}

	// create update mutation
	if invite.SendAttempts >= maxAttempts {
		return nil, gqlerrors.NewCustomError(
			gqlerrors.MaxAttemptsErrorCode,
			"max attempts reached for this email, please delete the invite and try again",
			ErrMaxAttempts)
	}

	// increment attempts
	invite.SendAttempts++

	m.SetSendAttempts(invite.SendAttempts)

	// these were already set when the invite was attempted to be added
	// we do not need to create these again
	secret, _ := m.Secret()
	token, _ := m.Token()
	expiresAt, _ := m.Expires()

	// update the invite
	return m.Client().Invite.
		UpdateOneID(invite.ID).
		SetSendAttempts(invite.SendAttempts).
		SetToken(token).
		SetExpires(expiresAt).
		SetSecret(secret).
		Save(ctx)
}

func getInvite(ctx context.Context, m *generated.InviteMutation) (*generated.Invite, error) {
	rec, _ := m.Recipient()
	ownerID, _ := m.OwnerID()

	return m.Client().Invite.Query().Where(invite.Recipient(rec)).Where(invite.OwnerID(ownerID)).Where(invite.StatusIn(PendingInviteStatuses...)).Only(ctx)
}
