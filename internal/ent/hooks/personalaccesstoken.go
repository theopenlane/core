package hooks

import (
	"context"

	"entgo.io/ent"

	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
)

const (
	redacted = "*****************************"
)

// HookCreatePersonalAccessToken runs on access token mutations and sets the owner id
func HookCreatePersonalAccessToken() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.PersonalAccessTokenFunc(func(ctx context.Context, m *generated.PersonalAccessTokenMutation) (generated.Value, error) {
			userID, err := auth.GetSubjectIDFromContext(ctx)
			if err != nil {
				return nil, err
			}

			if err := validateTimeNotInPast(m.ExpiresAt()); err != nil {
				return nil, err
			}

			// set user on the token
			m.SetOwnerID(userID)

			if err := ensurePATOrgMemberships(ctx, m); err != nil {
				return nil, err
			}

			return next.Mutate(ctx, m)
		})
	}, ent.OpCreate)
}

// ensurePATOrgMemberships rejects adding an organization to a token unless the token owner is a member of it
func ensurePATOrgMemberships(ctx context.Context, m *generated.PersonalAccessTokenMutation) error {
	ssoOrgID, ssoRestricted := auth.SSOOrganizationIDFromContext(ctx)

	for _, orgID := range m.OrganizationsIDs() {
		if ssoRestricted && orgID != ssoOrgID {
			return auth.ErrSSOSessionRestricted
		}

		member, err := utils.CheckCallerOrgMembership(ctx, m.Authz, orgID)
		if err != nil {
			return err
		}

		if !member {
			return generated.ErrPermissionDenied
		}
	}

	return nil
}

// HookUpdatePersonalAccessToken runs on access token update and redacts the token
func HookUpdatePersonalAccessToken() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.PersonalAccessTokenFunc(func(ctx context.Context, m *generated.PersonalAccessTokenMutation) (generated.Value, error) {
			if err := ensurePATOrgMemberships(ctx, m); err != nil {
				return nil, err
			}

			retVal, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			// redact the token
			pat, ok := retVal.(*generated.PersonalAccessToken)
			if !ok {
				return retVal, nil
			}

			pat.Token = redacted

			return pat, nil
		})
	}, ent.OpUpdate|ent.OpUpdateOne)
}
