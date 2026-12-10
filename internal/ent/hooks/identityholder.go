package hooks

import (
	"context"

	"entgo.io/ent"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/directoryaccount"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/logx"
)

// HookAssignOpenlaneUser automatically (un)sets the is_openlane_user based off
// the existence of an org member with the same email address.
func HookAssignOpenlaneUser() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.IdentityHolderFunc(func(ctx context.Context, m *generated.IdentityHolderMutation) (generated.Value, error) {
			email, ok := m.Email()
			if !ok {
				return next.Mutate(ctx, m)
			}

			internalCtx := auth.WithInternalReadOperationContext(ctx)

			exists, err := m.Client().OrgMembership.Query().Where(
				orgmembership.HasUserWith(user.EmailEqualFold(email)),
			).
				Exist(internalCtx)
			if err != nil {
				return nil, err
			}

			m.SetIsOpenlaneUser(exists)

			return next.Mutate(ctx, m)
		})
	}, ent.OpCreate|ent.OpUpdateOne)
}

// HookIdentityHolderSoftDelete clears identity_holder_id on linked directory accounts
// when an identity holder is soft-deleted, preventing stale foreign key references
func HookIdentityHolderSoftDelete() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.IdentityHolderFunc(func(ctx context.Context, m *generated.IdentityHolderMutation) (generated.Value, error) {
			if !entx.CheckIsSoftDeleteType(ctx, m.Type()) {
				return next.Mutate(ctx, m)
			}

			holderID, ok := m.ID()
			if !ok {
				return next.Mutate(ctx, m)
			}

			retVal, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			if clearErr := m.Client().DirectoryAccount.Update().
				Where(directoryaccount.IdentityHolderID(holderID)).
				ClearIdentityHolderID().
				Exec(ctx); clearErr != nil {
				logx.FromContext(ctx).Error().Err(clearErr).Str("identity_holder_id", holderID).Msg("failed to clear identity_holder_id on directory accounts after identity holder soft-delete")

				return retVal, clearErr
			}

			return retVal, nil
		})
	}, ent.OpUpdate|ent.OpUpdateOne)
}
