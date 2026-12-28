package hooks

import (
	"context"
	"strings"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"

	"github.com/theopenlane/iam/fgax"

	emaildef "github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	slackdef "github.com/theopenlane/core/v2/internal/integrations/definitions/slack"
	"github.com/theopenlane/utils/rout"

	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/invite"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/organizationsetting"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmodule"
	"github.com/theopenlane/core/v2/internal/ent/generated/predicate"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/ent/generated/usersetting"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/privacy/token"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/logx"
)

// HookUserSetting runs on user settings mutations and validates input on update
func HookUserSetting() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.UserSettingFunc(func(ctx context.Context, m *generated.UserSettingMutation) (generated.Value, error) {
			org, ok := m.DefaultOrgID()
			if ok && !allowDefaultOrgUpdate(ctx, m, org) {
				return nil, rout.InvalidField(rout.ErrOrganizationNotFound)
			}

			return next.Mutate(ctx, m)
		})
	}, ent.OpUpdate|ent.OpUpdateOne)
}

// allowDefaultOrgUpdate checks if the user has access to the organization being updated as their default org
func allowDefaultOrgUpdate(ctx context.Context, m *generated.UserSettingMutation, orgID string) bool {
	// allow if explicitly allowed or if it's an internal request
	if auth.IsInternalRequest(ctx) {
		return true
	}

	// allow for org invite tokens
	if rule.ContextHasPrivacyTokenOfType[*token.OrgInviteToken](ctx) {
		return true
	}

	// ensure user has access to the organization
	// the ID is always set on update
	userSettingID, _ := m.ID()

	owner, err := m.Client().
		User.
		Query().
		Where(
			user.HasSettingWith(usersetting.ID(userSettingID)),
		).
		Only(ctx)
	if err != nil {
		return false
	}

	req := fgax.AccessCheck{
		SubjectID:   owner.ID,
		SubjectType: auth.UserSubjectType,
		ObjectID:    orgID,
		Relation:    fgax.CanViewOrg,
	}

	allow, err := m.Authz.CheckOrgAccess(ctx, req)
	if err != nil {
		return false
	}

	return allow
}

// HookUserSettingEmailConfirmation runs on user settings mutations and handles auto-join when email is confirmed
// and sends welcome email after verification
func HookUserSettingEmailConfirmation() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.UserSettingFunc(func(ctx context.Context, m *generated.UserSettingMutation) (generated.Value, error) {
			// check if EmailConfirmed is being set to true
			emailConfirmed, ok := m.EmailConfirmed()
			if !ok || !emailConfirmed {
				// not setting email confirmed to true, continue with normal flow
				return next.Mutate(ctx, m)
			}

			oldEmailConfirmed, _ := m.OldEmailConfirmed(ctx)
			if oldEmailConfirmed {
				// email was already confirmed, continue with normal flow
				return next.Mutate(ctx, m)
			}

			// execute the mutation first, so the user setting is updated
			v, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			// get the user associated with this user setting
			userSettingID, _ := m.ID()
			internalCtx := auth.WithInternalOperationContext(ctx)

			// the confirming user may have no caller yet, the lookup is pinned to the setting being updated
			user, err := m.Client().User.Query().
				Where(user.HasSettingWith(usersetting.ID(userSettingID))).
				Only(auth.WithInternalReadContext(ctx))
			if err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("unable to get user for auto-join")

				return nil, err
			}

			// perform auto-join logic
			if err := autoJoinOrganizationsForUser(internalCtx, m.Client(), user); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("auto-join failed")

				return nil, err
			}

			// send a welcome email to the user
			if err := sendSystemEmail(ctx, emaildef.WelcomeOp.Name(), emaildef.WelcomeRequest{
				Email:     user.Email,
				FirstName: user.FirstName,
				LastName:  user.LastName,
				UserID:    user.ID,
			}); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("could not send welcome email")

				return nil, err
			}

			if err := sendSystemSlack(ctx, slackdef.NewUserOp.Name(), slackdef.NewUserMessage{
				Email: user.Email,
			}); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("unable to send new user slack notification")
			}

			return v, nil
		})
	}, ent.OpUpdate|ent.OpUpdateOne)
}

// autoJoinOrganizationsForUser automatically adds a user to organizations with matching email domains
func autoJoinOrganizationsForUser(ctx context.Context, dbClient *generated.Client, user *generated.User) error {
	userDomain := strings.Split(user.Email, "@")[1]

	// find all organizations with allow_matching_domains_autojoin enabled
	predicates := []predicate.Organization{
		organization.PersonalOrg(false),
		organization.HasSettingWith(
			organizationsetting.And(
				organizationsetting.AllowMatchingDomainsAutojoin(true),
				// allowed email domains only govern auto-join when SSO is not enforced; enforced
				// organizations provision members via the identity provider instead
				organizationsetting.IdentityProviderLoginEnforced(false),
				func(s *sql.Selector) {
					s.Where(sqljson.ValueContains(organizationsetting.FieldAllowedEmailDomains, userDomain))
				},
			),
		),
	}

	if utils.ModulesEnabled(dbClient) {
		predicates = append(predicates, organization.HasOrgModulesWith(
			orgmodule.Active(true),
			orgmodule.DeletedAtIsNil(),
			orgmodule.ModuleNEQ(models.CatalogBaseModule),
		))
	}

	orgs, err := dbClient.Organization.Query().
		Where(predicates...).
		WithSetting().All(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("unable to query organizations for auto-join")
		return err
	}

	lastOrgID := ""
	for _, org := range orgs {
		// check if user is already a member
		exists, err := dbClient.OrgMembership.Query().
			Where(
				orgmembership.UserID(user.ID),
				orgmembership.OrganizationID(org.ID),
			).
			Exist(auth.WithCrossOrgContext(ctx))
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("error checking organization membership")

			continue
		}

		if exists {
			continue
		}

		// add organization to the context for accepted invite hook
		// the user is not a member yet, internal operation lets the invite acceptance and membership create through
		ctx = auth.WithCaller(ctx, &auth.Caller{
			SubjectID:       user.ID,
			SubjectEmail:    user.Email,
			OrganizationID:  org.ID,
			OrganizationIDs: []string{org.ID},
			Capabilities:    auth.CapInternalOperation,
		})

		// this triggers the invitation hook which will add the user to the organization
		accepted, err := markPendingInvitesAsAccepted(ctx, dbClient, user.Email, org.ID)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to mark pending invites as accepted")
			return err
		}

		if accepted > 0 {
			lastOrgID = org.ID
			continue
		}

		// add user as a member to the organization if no invites were found
		defaultRole := enums.RoleMember
		input := generated.CreateOrgMembershipInput{
			OrganizationID: org.ID,
			UserID:         user.ID,
			Role:           &defaultRole,
		}

		if err := dbClient.OrgMembership.Create().
			SetInput(input).
			Exec(ctx); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("unable to auto-join user to organization")

			// swallowing this error means some transactions are not rolled back and you can end up in a partial membership state
			return err
		}

		logx.FromContext(ctx).Debug().Str("user_id", user.ID).Str("org_id", org.ID).Str("domain", userDomain).Msg("user auto-joined organization based on email domain match")

		lastOrgID = org.ID
	}

	if lastOrgID != "" {
		// set the user's default organization to the last one they were added to
		if _, err := dbClient.UserSetting.Update().
			Where(usersetting.UserID(user.ID), usersetting.DeletedAtIsNil()).
			SetDefaultOrgID(lastOrgID).
			Save(ctx); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("unable to update user's default organization after auto-join")

			return err
		}
	}

	return nil
}

func markPendingInvitesAsAccepted(ctx context.Context, dbClient *generated.Client, email, orgID string) (int, error) {
	invites, err := dbClient.Invite.Query().
		Where(
			invite.RecipientEqualFold(email),
			invite.OwnerID(orgID),
			invite.DeletedAtIsNil(),
		).
		All(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("unable to query pending invites")
		return 0, err
	}

	for _, i := range invites {
		if _, err := dbClient.Invite.UpdateOneID(i.ID).
			SetStatus(enums.InvitationAccepted).
			Save(ctx); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("unable to mark pending invite as accepted")
			return 0, err
		}
	}

	return len(invites), nil
}
