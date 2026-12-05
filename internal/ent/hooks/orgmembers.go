package hooks

import (
	"context"
	"fmt"
	"slices"

	"entgo.io/ent"
	"github.com/99designs/gqlgen/graphql"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/common/enums"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/group"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/identityholder"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/ent/hooks/contextx"
	"github.com/theopenlane/logx"
)

func HookOrgMembers() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.OrgMembershipFunc(func(ctx context.Context, m *generated.OrgMembershipMutation) (generated.Value, error) {
			userID, _ := m.UserID()

			orgID, exists := m.OrganizationID()
			if !exists || orgID == "" {
				// get the organization based on authorized context if its not set
				var ctxErr error
				orgID, ctxErr = auth.GetOrganizationIDFromContext(ctx)
				if ctxErr != nil {
					return nil, fmt.Errorf("failed to get organization id from context: %w", ctxErr)
				}

				// set organization id in mutation
				m.SetOrganizationID(orgID)
			}

			orgMember := OrgMember{
				UserID: userID,
				OrgID:  orgID,
			}

			// check role, if its not set the default is member
			role, _ := m.Role()
			if role == enums.RoleOwner {
				val, err := next.Mutate(ctx, m)
				if err != nil {
					return nil, err
				}

				ctxWithAuth := ctx
				if _, hasCaller := auth.CallerFromContext(ctx); !hasCaller {
					// set up authenticated user context for internal calls if not already present
					// this is needed for clis and other test contexts that may not have proper auth context
					ctxWithAuth = auth.WithCaller(ctx, &auth.Caller{
						SubjectID:       userID,
						OrganizationID:  orgID,
						OrganizationIDs: []string{orgID},
					})
				}

				return val, createUserManagedGroup(ctxWithAuth, m, orgMember)
			}

			// get the organization
			org, err := m.Client().Organization.Query().WithSetting().Where(organization.ID(orgID)).Only(ctx)
			if err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("failed to get organization")

				return nil, err
			}

			// do not allow members to be added to personal orgs
			if org.PersonalOrg {
				return nil, ErrPersonalOrgsNoMembers
			}

			retValue, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			internalCtx := auth.WithInternalOperationContext(ctx)

			if err := updateIdentityHolder(internalCtx, m.Client(), orgMember.UserID, orgMember.OrgID, true); err != nil {
				return nil, err
			}

			// update the managed group members when members are added
			// after the mutation has been executed
			if err := updateManagedGroupMembers(ctx, m); err != nil {
				return nil, err
			}

			if err := createUserManagedGroup(ctx, m, orgMember); err != nil {
				return nil, err
			}

			// check to see if the default org needs to be updated for the user
			if err := updateOrgMemberDefaultOrgOnCreate(ctx, m, orgID); err != nil {
				return nil, err
			}

			return retValue, err
		})
	}, ent.OpCreate)
}

// HookUpdateManagedGroups runs when org members are added to add the users to the system managed groups
func HookUpdateManagedGroups() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.OrgMembershipFunc(func(ctx context.Context, m *generated.OrgMembershipMutation) (generated.Value, error) {
			// update the managed group members when members are added
			// before the mutation has been executed
			if err := updateManagedGroupMembers(ctx, m); err != nil {
				return nil, err
			}

			return next.Mutate(ctx, m)
		})
	}, ent.OpUpdate|ent.OpUpdateOne)
}

// HookBlockOwnerRoleChange blocks direct owner role changes and enforces it goes through the transfer route
func HookBlockOwnerRoleChange() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.OrgMembershipFunc(func(ctx context.Context, m *generated.OrgMembershipMutation) (generated.Value, error) {
			if contextx.IsOwnershipTransfer(ctx) {
				return next.Mutate(ctx, m)
			}

			newRole, ok := m.Role()
			if !ok {
				return next.Mutate(ctx, m)
			}

			oldRoles, err := getUserMembershipRoles(ctx, m)
			if err != nil {
				return nil, err
			}

			if newRole == enums.RoleOwner {
				return nil, ErrOrgOwnerCannotBeUpdated
			}

			if slices.Contains(oldRoles, enums.RoleOwner) {
				return nil, ErrOrgOwnerCannotBeUpdated
			}

			return next.Mutate(ctx, m)
		})
	}, ent.OpUpdate|ent.OpUpdateOne)
}

func getUserMembershipRoles(ctx context.Context, m *generated.OrgMembershipMutation) ([]enums.Role, error) {
	var ids []string
	var err error

	switch {
	case m.Op().Is(ent.OpUpdateOne):
		if id, exists := m.ID(); exists {
			ids = []string{id}
		}

	case m.Op().Is(ent.OpUpdate):
		ids, err = m.IDs(ctx)
		if err != nil {
			return nil, err
		}
	}

	if len(ids) == 0 {
		ids, err = m.IDs(ctx)
	}
	if err != nil {
		return nil, err
	}

	members, err := m.Client().OrgMembership.Query().
		Where(orgmembership.IDIn(ids...)).
		Select(orgmembership.FieldRole).
		All(ctx)
	if err != nil {
		return nil, err
	}

	roles := make([]enums.Role, len(members))
	for i, member := range members {
		roles[i] = member.Role
	}

	return roles, nil
}

// directOrgMembershipDeleteFields are the graphql root fields that remove individual members
// from an organization; these need the full delete handling (owner protection, default org
// reassignment, and org-scoped group, program, and tuple cleanup). Organization deletion is
// intentionally absent because the organization cascade delete removes everything the org owns
var directOrgMembershipDeleteFields = map[string]bool{
	"deleteOrgMembership":     true,
	"deleteBulkOrgMembership": true,
	"leaveOrganization":       true,
}

// isDirectOrgMembershipDelete reports whether the mutation removes an individual member, updateOrganization
// removes members one at a time through removeOrgMembers and is only treated as a member delete for those deletes
func isDirectOrgMembershipDelete(field string, op ent.Op) bool {
	if field == "updateOrganization" {
		return op.Is(ent.OpDeleteOne)
	}

	return directOrgMembershipDeleteFields[field]
}

// HookOrgMembersDelete is a hook that runs during the delete operation of an org membership
func HookOrgMembersDelete() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.OrgMembershipFunc(func(ctx context.Context, m *generated.OrgMembershipMutation) (generated.Value, error) {
			// we only want to do this on direct org membership delete operations
			// deleteOrganization will be handled by the organization hook
			rootFieldCtx := graphql.GetRootFieldContext(ctx)
			if rootFieldCtx == nil || !isDirectOrgMembershipDelete(rootFieldCtx.Object, m.Op()) {
				logx.FromContext(ctx).Debug().Msg("skipping org membership delete hook")

				return next.Mutate(ctx, m)
			}

			// get the existing org membership
			id, ok := m.ID()
			if !ok {
				return nil, fmt.Errorf("%w: %s", ErrInvalidInput, "id is required")
			}

			// get the org membership
			orgMembership, err := m.Client().OrgMembership.Get(ctx, id)
			if err != nil {
				return nil, err
			}

			if orgMembership.Role == enums.RoleOwner {
				return nil, ErrOrgOwnerCannotBeDeleted
			}

			// execute the delete operation
			retValue, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			internalCtx := auth.WithInternalOperationContext(ctx)

			if err := updateIdentityHolder(internalCtx, m.Client(), orgMembership.UserID, orgMembership.OrganizationID, false); err != nil {
				return nil, err
			}

			// cleanup runs as an internal operation so rows the deleting caller cannot see are still removed
			if _, err = checkAndUpdateDefaultOrg(internalCtx, orgMembership.UserID, orgMembership.OrganizationID, m.Client()); err != nil {
				return nil, err
			}

			if err := deleteSystemManagedUserGroup(internalCtx, m, orgMembership.UserID, orgMembership.OrganizationID); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("error deleting user's system managed group from organization")
				return nil, err
			}

			if err := removeUserOrgScopedMemberships(internalCtx, m, orgMembership.UserID, orgMembership.OrganizationID); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("error removing user's group and program memberships from organization")
				return nil, err
			}

			if m.Op().Is(ent.OpDelete | ent.OpDeleteOne) {
				req := fgax.TupleRequest{
					SubjectID:   orgMembership.UserID,
					SubjectType: generated.TypeUser,
					ObjectID:    orgMembership.OrganizationID,
					ObjectType:  generated.TypeOrganization,
					Relation:    orgMembership.Role.String(),
				}

				tuple := fgax.GetTupleKey(req)

				if _, err := m.Client().Authz.WriteTupleKeys(ctx, nil, []fgax.TupleKey{tuple}); err != nil {
					logx.FromContext(ctx).Error().Err(err).Interface("delete_tuple", tuple).Msg("failed to delete relationship tuple")
					return nil, ErrInternalServerError
				}
			}

			return retValue, err
		})
	}, ent.OpDeleteOne|ent.OpDelete|ent.OpUpdate|ent.OpUpdateOne) // handle soft deletes as well as hard deletes
}

// updateIdentityHolder checks if the org member being removed also exists on the identity holder.
// If they do, unset is_openlane_user
func updateIdentityHolder(ctx context.Context, client *generated.Client, userID, orgID string, expectedOpenlaneUserValue bool) error {
	orgUser, err := client.User.Query().
		Where(user.IDEQ(userID)).
		Select(user.FieldEmail).
		Only(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("org_membership_id", userID).
			Msg("could not find user from org membership")
		return err
	}

	err = client.IdentityHolder.Update().
		Where(
			identityholder.OwnerID(orgID),
			identityholder.EmailEqualFold(orgUser.Email),
		).
		SetIsOpenlaneUser(expectedOpenlaneUserValue).
		Exec(ctx)

	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("org_membership_id", userID).
			Msg("could not find identity holder from org membership")
		return err
	}

	return nil
}

// updateOrgMemberDefaultOrgOnCreate updates the user's default org if the user has no default org or
// the default org is their personal org
func updateOrgMemberDefaultOrgOnCreate(ctx context.Context, m *generated.OrgMembershipMutation, orgID string) error {
	// get the user id from the mutation, this is a required field
	userID, ok := m.UserID()
	if !ok {
		// this should never happen because the mutation should have already failed
		return fmt.Errorf("%w: %s", ErrInvalidInput, "user id is required")
	}

	// allow the request, which is for a user other than the authenticated user
	// to update the default org
	internalCtx := auth.WithInternalOperationContext(ctx)

	return updateDefaultOrgIfPersonal(internalCtx, userID, orgID, m.Client())
}

func deleteSystemManagedUserGroup(ctx context.Context,
	m *generated.OrgMembershipMutation, userID, orgID string) error {
	user, err := m.Client().User.Get(ctx, userID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("error getting user for managed group deletion")
		return err
	}

	_, err = m.Client().Group.Delete().
		Where(
			group.IsManaged(true),
			group.OwnerID(orgID),
			group.Name(getUserGroupName(user.DisplayName, user.ID)),
		).Exec(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("error deleting user's system managed group")
		return err
	}

	return nil
}

func getUserGroupName(displayName, id string) string {
	return fmt.Sprintf("%s - %s", displayName, id)
}

// createUserManagedGroup creates a personal managed group for the user accepting the invite
// this mirrors the behavior in organization creation where users get their own managed group
func createUserManagedGroup(ctx context.Context, m *generated.OrgMembershipMutation, member OrgMember) error {
	// the new member has no edit access on the group yet, and managed groups only accept members with the bypass
	managedCtx := auth.WithCallerCapabilities(ctx, auth.CapInternalOperation|auth.CapBypassManagedGroup)

	dbUser, err := m.Client().User.Get(managedCtx, member.UserID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("error fetching user from the database")
		return err
	}

	org, err := m.Client().Organization.Get(managedCtx, member.OrgID)
	if err != nil {
		return err
	}

	if org.PersonalOrg {
		return nil
	}

	tags := []string{"managed"}

	desc := fmt.Sprintf("Group for %s", dbUser.DisplayName)

	groupInput := generated.CreateGroupInput{
		Name:        getUserGroupName(dbUser.DisplayName, dbUser.ID),
		DisplayName: &dbUser.DisplayName,
		Description: &desc,
		Tags:        tags,
	}

	groupCreate := m.Client().Group.Create().
		SetInput(groupInput).
		SetIsManaged(true).
		SetOwnerID(member.OrgID)

	if dbUser.AvatarRemoteURL != nil && *dbUser.AvatarRemoteURL != "" {
		groupCreate.SetGravatarLogoURL(*dbUser.AvatarRemoteURL)
	}

	if dbUser.AvatarLocalFileID != nil && *dbUser.AvatarLocalFileID != "" {
		groupCreate.SetAvatarLocalFileID(*dbUser.AvatarLocalFileID)
	}

	group, err := groupCreate.Save(managedCtx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("error creating user managed group")
		return err
	}

	input := generated.CreateGroupMembershipInput{
		Role:    &enums.RoleMember,
		UserID:  member.UserID,
		GroupID: group.ID,
	}

	if err := m.Client().GroupMembership.Create().SetInput(input).Exec(managedCtx); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("error adding user to their managed group")
		return err
	}

	return nil
}
