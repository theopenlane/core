package hooks

import (
	"context"

	"entgo.io/ent"

	"github.com/theopenlane/iam/fgax"

	emaildef "github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	slackdef "github.com/theopenlane/core/v2/internal/integrations/definitions/slack"
	"github.com/theopenlane/utils/rout"

	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/ent/generated/usersetting"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/privacy/token"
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

// HookUserSettingEmailConfirmation sends the welcome email once the email is confirmed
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

			// the confirming user may have no caller yet, the lookup is pinned to the setting being updated
			user, err := m.Client().User.Query().
				Where(user.HasSettingWith(usersetting.ID(userSettingID))).
				Only(auth.WithInternalReadContext(ctx))
			if err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("unable to get user for welcome email")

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
