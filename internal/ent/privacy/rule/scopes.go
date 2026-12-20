package rule

import (
	"context"
	"errors"
	"strings"

	"entgo.io/ent"
	"github.com/stoewer/go-strcase"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/common/fgascopes"

	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/intercept"
	"github.com/theopenlane/core/v2/internal/ent/generated/privacy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
)

const (
	// CanManageIntegrationsRelation is the organization relation required to run integration operations
	CanManageIntegrationsRelation = "can_manage_integrations"
	// CanManageShareLinkRelation is the organization relation required to create, manage, and read share links
	CanManageShareLinkRelation = "can_manage_share_link"
	// CanEditOrganizationSetting is the org setting required to edit an org settings
	CanEditOrganizationSetting = "can_edit_organization_setting"
	// CanViewShareLinkRelation is the organization relation required to read share links
	CanViewShareLinkRelation = fgax.CanView + "_share_link"
	// CanViewShareLinkAccessEventRelation is the organization relation required to read share link access events
	CanViewShareLinkAccessEventRelation = fgax.CanView + "_share_link_access_event"
	// CanViewAccessEventRelation is the relation required to read access events
	CanViewAccessEventRelation = fgax.CanView + "_access_event"
	// CanViewAccessRuleRelation is the organization relation required to read access rules
	CanViewAccessRuleRelation = fgax.CanView + "_access_rule"
	// CanEditAccessRuleRelation is the organization relation required to manage access rules
	CanEditAccessRuleRelation = fgax.CanEdit + "_access_rule"
)

// scopedRelation returns the scoped relation based on the object type, relation, and operation. A operation is checked for for create, update, delete. If instead a specific relation should be checked, that should be passed instead of the operation
func scopedRelation(objectType string, relation string, op *ent.Op) string {
	object := strcase.SnakeCase(objectType)
	if object == "" {
		return ""
	}

	if op != nil {
		switch {
		case op.Is(ent.OpCreate):
			return fgax.ScopeRelation(fgax.CanCreate, object)
		case op.Is(ent.OpUpdate | ent.OpUpdateOne):
			return fgax.ScopeRelation(fgax.CanEdit, object)
		case op.Is(ent.OpDelete | ent.OpDeleteOne):
			return fgax.ScopeRelation(fgax.CanDelete, object)
		}
	}

	switch relation {
	case fgax.CanEdit, fgax.CanView, fgax.CanDelete:
		return fgax.ScopeRelation(relation, object)
	default:
		return ""
	}
}

// getFGAObjectType returns the object type for the query
// for membership tables, it will return the type with the membership suffix removed
// e.g. GroupMembership -> Group
func GetFGAObjectType(q intercept.Query) string {
	// Membership tables should use the object_id field,
	// e.g. GroupMembership should use group_id
	isMembership := strings.Contains(q.Type(), "Membership")

	objectType := q.Type()
	if isMembership {
		objectType = strings.ReplaceAll(q.Type(), "Membership", "")
	}

	return objectType
}

// AllowIfTokenHasMutationScope is a rule that allows mutation if the api token has the appropriate scope
// for the object type and operation
// this is used on the base mutation policy to enforce api token scope checks
func AllowIfTokenHasMutationScope() privacy.MutationRuleFunc {
	return privacy.MutationRuleFunc(func(ctx context.Context, m ent.Mutation) error {
		objectType := m.Type()

		// do not skip scope, force trust center edit permissions checked
		_, okTC := m.(utils.TrustCenterMutation)
		if okTC {
			return privacy.Skip
		}

		// strip history suffix for history tables
		objectType = strings.TrimSuffix(objectType, "History")

		// run payment check for token creation before CheckSubjectScope fast-allows API token auth,
		// which would otherwise bypass the RequirePaymentMethod rule in the schema policy
		if m.Op().Is(ent.OpCreate) && objectType == generated.TypeAPIToken {
			if err := RequirePaymentMethod()(ctx, m); !errors.Is(err, privacy.Skip) {
				return err
			}
		}

		op := m.Op()
		return CheckSubjectScope(ctx, objectType, "", &op)
	})
}

// CheckSubjectScope enforces that the authorized subject has the required scope for the given object type, relation, and operation.
// Returns privacy.Skip if the rule should be skipped (no scoped relation), privacy.Allow if access is granted, or an error if denied
func CheckSubjectScope(ctx context.Context, objectType string, relation string, op *ent.Op) error {
	ctx = logx.WithFields(ctx, map[string]any{"scope": relation, "object_type": objectType})

	// api tokens can view api tokens, but only users can create, update, or delete them
	if auth.IsAPITokenAuthentication(ctx) && objectType == generated.TypeAPIToken {
		if relation == fgax.CanView && op == nil {
			return privacy.Allow
		}

		return generated.ErrPermissionDenied
	}

	// allow organizations, as they are needed for for requests
	// filters will be enforced elsewhere
	if objectType == generated.TypeOrganization && relation == fgax.CanView {
		return privacy.Allow
	}

	scopedRelation := scopedRelation(objectType, relation, op)
	if scopedRelation == "" {
		return privacy.Skip
	}

	if auth.HasInContextCaller(ctx, auth.CapOrgSupport) {
		return supportUserAccess(ctx, scopedRelation, objectType)
	}

	if !fgascopes.IsServiceScope(scopedRelation) {
		return privacy.Skip
	}

	caller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return privacy.Skip
	}

	// this could happen before user is logged in, or if the token is missing organization scope, so we will log and skip the scope check in this case
	orgID := caller.OrganizationID
	if orgID == "" {
		return privacy.Skip
	}

	hasAccess, err := checkOrgScope(ctx, caller.SubjectID, auth.GetAuthzSubjectType(ctx), scopedRelation, orgID)
	if err != nil {
		logx.FromContext(ctx).Debug().Err(err).Str("subject_id", caller.SubjectID).Str("organization_id", orgID).Msg("failed scope check, unable to determine access")

		return privacy.Skip
	}

	if hasAccess {
		return privacy.Allow
	}

	if auth.IsServiceAuthentication(ctx) {
		logx.FromContext(ctx).Info().Str("token_id", caller.SubjectID).Msg("token does not have required scope to make request")

		return ErrRequiredScopeNotSet
	}

	return privacy.Skip
}

// checkOrgScope reports whether the subject holds the scoped relation on the organization
func checkOrgScope(ctx context.Context, subjectID, subjectType, relation, orgID string) (bool, error) {
	return utils.CheckAccess(ctx, utils.AuthzClientFromContext(ctx), fgax.AccessCheck{
		SubjectID:   subjectID,
		SubjectType: subjectType,
		Relation:    relation,
		ObjectType:  generated.TypeOrganization,
		ObjectID:    orgID,
	})
}

// supportUserAccess checks scopes for the support user and allows access based on specific scopes, denying all organization delete
func supportUserAccess(ctx context.Context, scopedRelation string, objectType string) error {
	// support user should be able to perform delete objects asides the actual organization
	relation, _, _ := fgax.ParseScopeRelation(scopedRelation)

	switch relation == fgax.CanDelete {
	case false:
		return privacy.Allow

	case true:
		if objectType != generated.TypeOrganization {
			return privacy.Allow
		}

		// go into the default case if this is an organization to be deleted
		fallthrough
	default:
		logx.FromContext(ctx).Info().Msg("support attempting to perform action thats not allowed")

		return ErrRequiredScopeNotSet

	}
}
