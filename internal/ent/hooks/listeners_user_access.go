package hooks

import (
	"context"
	"errors"
	"time"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/tokens"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated/usersetting"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// tokenCutoffSkew covers the one-second granularity of the token issued-at claim
const tokenCutoffSkew = time.Second

// init registers the user access listeners so gala setup picks them up automatically
func init() { registerListeners(UserAccessListeners) }

// UserAccessListeners revokes a user's tokens and sessions when their status leaves active
func UserAccessListeners() []gala.Registration {
	return []gala.Registration{
		entityops.MutationListener{
			Schema:     entityops.SchemaUserSetting,
			Operations: []string{entityops.OpUpdate, entityops.OpUpdateOne},
			Fields:     []string{usersetting.FieldStatus, usersetting.FieldSuspendedAt},
			Match: []entityops.FieldMatch{
				{Field: usersetting.FieldStatus, In: []string{enums.UserStatusActive.String()}, Negate: true},
			},
			ContextKeys: []func(context.Context) context.Context{auth.WithInternalReadContext},
			Handle:      revokeUserAccess,
		},
	}
}

// revokeUserAccess invalidates the tokens and sessions of a user who is no longer active
func revokeUserAccess(inv entityops.Invocation, _ entityops.MutationPayload) error {
	setting, found, err := entityops.LoadEntity(inv.Context, inv.EntityID, inv.Client.UserSetting.Get)
	if err != nil || !found {
		return err
	}

	if setting.Status == enums.UserStatusActive {
		return nil
	}

	cutoff := time.Now().Add(tokenCutoffSkew)

	if err := inv.Client.TokenManager.RevokeUserTokensIssuedBefore(inv.Context, setting.UserID, cutoff); err != nil && !errors.Is(err, tokens.ErrRevocationNotConfigured) {
		return err
	}

	return inv.Client.SessionConfig.DestroyUserSessions(inv.Context, setting.UserID)
}
