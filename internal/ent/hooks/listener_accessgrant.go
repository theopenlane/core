package hooks

import (
	"context"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	emaildef "github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	intruntime "github.com/theopenlane/core/v2/internal/integrations/runtime"
	"github.com/theopenlane/core/v2/pkg/gala"
)

func init() { registerListeners(AccessGrantListeners) }

// accessGrantSource marks access grant mutations whose grantee is notified by the flow that made them
type accessGrantSource struct {
	// SkipAccessGrantLink stops the grant from emailing its own access link
	SkipAccessGrantLink bool `json:"skipAccessGrantLink,omitempty"`
}

// withoutAccessGrantLink marks the access grant mutations made with the returned context as notified elsewhere
func withoutAccessGrantLink(ctx context.Context) (context.Context, error) {
	oc, _ := gala.OperationContextFromContext(ctx)

	if err := gala.SetAttributes(&oc, accessGrantSource{SkipAccessGrantLink: true}); err != nil {
		return nil, err
	}

	return gala.WithOperationContext(ctx, oc), nil
}

// AccessGrantListeners email the grantee an access link when a grant becomes active
func AccessGrantListeners() []gala.Registration {
	return []gala.Registration{
		entityops.MutationListener{
			Schema:     entityops.SchemaAccessGrant,
			Operations: []string{entityops.OpCreate, entityops.OpUpdateOne},
			Fields:     []string{accessgrant.FieldStatus},
			Handle:     handleAccessGrantActivated,
			Caller: func(restored *auth.Caller, _ entityops.MutationPayload) *auth.Caller {
				return auth.NewOrgInternalCaller(restored.OrganizationID)
			},
		},
	}
}

// handleAccessGrantActivated sends the access link of a grant that has just become active
func handleAccessGrantActivated(inv entityops.Invocation, payload entityops.MutationPayload) error {
	oc, _ := gala.OperationContextFromContext(inv.Context)

	source, _ := gala.DecodeAttributes[accessGrantSource](oc)
	if source.SkipAccessGrantLink {
		return nil
	}

	if payload.Operation != entityops.OpCreate && !payload.FieldChanged(accessgrant.FieldStatus) {
		return nil
	}

	grant, ok, err := entityops.LoadEntity(inv.Context, inv.EntityID, inv.Client.AccessGrant.Get)
	if err != nil || !ok {
		return err
	}

	if grant.Status != enums.AccessGrantStatusActive {
		return nil
	}

	return SendAccessGrantLink(inv.Context, grant)
}

// SendAccessGrantLink emails the grantee of an active grant on a trust center a link that carries a
// credential for the grant. A repeat within the cooldown sends nothing, so the anonymous request for
// a new link cannot flood the grantee
func SendAccessGrantLink(ctx context.Context, grant *generated.AccessGrant) error {
	if grant.TrustCenterID == "" {
		return nil
	}

	rt := intruntime.Default()
	if rt == nil {
		return nil
	}

	allowed, err := rt.AllowN(ctx, accessGrantLinkKeyPrefix+grant.ID, 1, 1, ndaNotificationCooldown)
	if err != nil {
		return err
	}

	if !allowed {
		logx.FromContext(ctx).Debug().Str("access_grant_id", grant.ID).Msg("access grant link already sent within the cooldown, skipping")

		return nil
	}

	return sendSystemEmail(auth.WithOrgInternalCaller(ctx, grant.OwnerID), emaildef.TCAuthOp.Name(), emaildef.TrustCenterAuthEmail{
		Email:         grant.Email,
		AccessGrantID: grant.ID,
		TrustCenterID: grant.TrustCenterID,
	})
}

// accessGrantLinkKeyPrefix scopes the access link cooldown to one grant
const accessGrantLinkKeyPrefix = "accessgrant:link:"
