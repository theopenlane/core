package hooks

import (
	"context"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/jsonx"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrantdocument"
	emaildef "github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	intruntime "github.com/theopenlane/core/v2/internal/integrations/runtime"
	"github.com/theopenlane/core/v2/pkg/gala"
)

func init() { registerListeners(AccessGrantListeners) }

const (
	// accessGrantLinkKeyPrefix scopes the access link cooldown to one grant
	accessGrantLinkKeyPrefix = "accessgrant:link:"
	// accessGrantApprovalKeyPrefix scopes the approver notification cooldown to one grant
	accessGrantApprovalKeyPrefix = "accessgrant:approval:"
)

// accessGrantSource marks access grant mutations whose grantee is notified by the flow that made them
type accessGrantSource struct {
	// SkipAccessGrantLink stops the grant from emailing its own access link
	SkipAccessGrantLink bool `json:"skipAccessGrantLink,omitempty"`
}

// withoutAccessGrantLink marks the access grant mutations made with the returned context as notified elsewhere
func withoutAccessGrantLink(ctx context.Context) (context.Context, error) {
	oc, _ := gala.OperationContextFromContext(ctx)

	if err := gala.SetAttributes(&oc, accessGrantSource{SkipAccessGrantLink: true}); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to mark access grant mutation as notified")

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
			RowMatch: []entityops.FieldMatch{
				{Field: accessgrant.FieldStatus, In: []string{enums.AccessGrantStatusActive.String()}},
			},
			Handle: handleAccessGrantActivated,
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

	grant, err := jsonx.Decode[generated.AccessGrant](inv.Row)
	if err != nil {
		logx.FromContext(inv.Context).Error().Err(err).Msg("failed to decode access grant row")

		return err
	}

	released, err := accessGrantDocumentsReleased(inv.Context, inv.Client, grant.ID)
	if err != nil || !released {
		return err
	}

	return SendAccessGrantLink(inv.Context, &grant)
}

// accessGrantDocumentsReleased reports whether no document of the grant waits for an approval or a signature
func accessGrantDocumentsReleased(ctx context.Context, client *generated.Client, grantID string) (bool, error) {
	waiting, err := client.AccessGrantDocument.Query().
		Where(
			accessgrantdocument.AccessGrantID(grantID),
			accessgrantdocument.StatusEQ(enums.AccessGrantStatusPending),
		).
		Exist(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to check access grant for documents waiting to be released")

		return false, err
	}

	return !waiting, nil
}

// SendAccessGrantLink emails the grantee a link carrying a credential for the grant, at most once per cooldown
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
		logx.FromContext(ctx).Error().Err(err).Msg("failed to check access grant link cooldown")

		return err
	}

	if !allowed {
		logx.FromContext(ctx).Debug().Msg("access grant link already sent within the cooldown, skipping")

		return nil
	}

	return sendSystemEmail(auth.WithOrgInternalCaller(ctx, grant.OwnerID), emaildef.TCAuthOp.Name(), emaildef.TrustCenterAuthEmail{
		Email:         grant.Email,
		AccessGrantID: grant.ID,
		TrustCenterID: grant.TrustCenterID,
	})
}
