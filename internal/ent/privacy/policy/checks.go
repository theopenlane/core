package policy

import (
	"context"
	"errors"
	"fmt"

	"entgo.io/ent"
	"github.com/samber/lo"
	"github.com/stoewer/go-strcase"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/authzgenerated"
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/privacy"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	access "github.com/theopenlane/core/v2/internal/ent/privacy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/mapx"
)

// CheckCreateAccess checks if the user has access to create an object in the org
// for create operations
func CheckCreateAccess() privacy.MutationRule {
	return privacy.OnMutationOperation(
		rule.CheckGroupBasedObjectCreationAccess(),
		ent.OpCreate,
	)
}

// CheckServiceCreateAccess checks if the user has access to create an object in the org
// for create operations
func CheckServiceCreateAccess() privacy.MutationRule {
	return privacy.OnMutationOperation(
		rule.CheckServiceScopeCreationAccess(),
		ent.OpCreate,
	)
}

// AllowCreate is mutation that allows any user to create a that mutation type
// this is only for the actual mutation type; edges are checked by edge access
// hooks
func AllowCreate() privacy.MutationRule {
	return privacy.OnMutationOperation(
		privacy.MutationRuleFunc(func(_ context.Context, m generated.Mutation) error {
			if m.Op() == ent.OpCreate {
				return privacy.Allow
			}

			return privacy.Skip
		}),

		ent.OpCreate,
	)
}

// CanCreateObjectsUnderParents will check edit access to the specified
// edges that allow the user to create objects under.
// If the mutation has no permission edges a privacy.Skip will be returned
// If there are edges, if the user does not have edit
// access to one of the edges, a privacy.Deny will be returned
// If there are parent permission edges, and the user has edit access to all of them
// they will be allowed to create the object
func CanCreateObjectsUnderParents(edges []string) privacy.MutationRuleFunc {
	return privacy.MutationRuleFunc(func(ctx context.Context, m generated.Mutation) error {
		if m.Op() != generated.OpCreate {
			return privacy.Skip
		}

		addedEdges := m.AddedEdges()

		edgesToCheck := mapx.MapIntersectionUnique(edges, addedEdges)

		if len(edgesToCheck) == 0 {
			return privacy.Skipf("no parent permission edges, cannot authorize creation")
		}

		if err := CheckEdgesForAddedAccess(ctx, m, edgesToCheck); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("access not allowed to parent, cannot authorize creation")

			return privacy.Denyf("user does not have access to parent object, cannot authorize creation")
		}

		return privacy.Allow
	})
}

// CanEditObjectUnderParents checks edit access on update/delete, granting access if the
// user can edit any of the given parents
func CanEditObjectUnderParents(parents []string, fetch func(ctx context.Context, m generated.Mutation, field string) (string, error)) privacy.MutationRuleFunc {
	return privacy.MutationRuleFunc(func(ctx context.Context, m generated.Mutation) error {
		if m.Op() == generated.OpCreate {
			return privacy.Skip
		}

		caller, ok := auth.CallerFromContext(ctx)
		if !ok {
			return auth.ErrNoAuthUser
		}

		authzClient := utils.AuthzClient(ctx, m)
		if authzClient == nil {
			return privacy.Skipf("unable to get authz client for parent access check")
		}

		for _, parent := range parents {
			objectID, err := fetch(ctx, m, parent+"_id")
			if err != nil || objectID == "" {
				continue
			}

			ac := fgax.AccessCheck{
				Relation:    fgax.CanEdit,
				ObjectType:  fgax.Kind(parent),
				ObjectID:    objectID,
				SubjectType: caller.SubjectType(),
				SubjectID:   caller.SubjectID,
			}

			if access, err := authzClient.CheckAccess(ctx, ac); err == nil && access {
				return privacy.Allow
			}
		}

		return privacy.Skip
	})
}

// ParentIDFromMutation returns the stored value of a parent id field on the object being mutated
func ParentIDFromMutation(ctx context.Context, m generated.Mutation, field string) (string, error) {
	gm, ok := m.(utils.GenericMutation)
	if !ok {
		return "", nil
	}

	objectID, ok := gm.ID()
	if !ok {
		return "", nil
	}

	schema, ok := entityops.LookupSchema(gm.Type())
	if !ok || schema.Load == nil {
		return "", nil
	}

	row, err := schema.Load(ctx, gm.Client(), objectID)
	if err != nil {
		return "", err
	}

	return entityops.FieldValue(row, field), nil
}

// CheckOrgReadAccess checks if the requestor has access to read the organization
func CheckOrgReadAccess() privacy.QueryRule {
	return privacy.QueryRuleFunc(func(ctx context.Context, q ent.Query) error {
		if auth.IsTrustCenterFromContext(ctx) {
			return privacy.Denyf("anonymous users cannot access organization data")
		}

		relation := fgax.CanView

		if err := rule.CheckSubjectScope(ctx, generated.TypeOrganization, relation, nil); !errors.Is(err, privacy.Skip) {
			return err
		}

		// check if the user has access to view the organization
		// check the query first for the IDS
		query, ok := q.(*generated.OrganizationQuery)
		if ok {
			// if we get an error (privacy.Deny or privacy.Allow are both "errors")
			// return as the result
			// if its nil, we didn't check anything and should continue to the next check
			if err := rule.CheckOrgAccessBasedOnRequest(ctx, relation, query); err != nil {
				return err
			}
		}

		// otherwise check against the current context
		return rule.CheckCurrentOrgAccess(ctx, nil, relation)
	})
}

// CheckOrgReadAccess checks if the requestor has access to edit access the organization for
// some query operations
func CheckOrgEditAccess() privacy.QueryRule {
	return privacy.QueryRuleFunc(func(ctx context.Context, _ ent.Query) error {
		relation := fgax.CanEdit

		if err := rule.CheckSubjectScope(ctx, generated.TypeOrganization, relation, nil); !errors.Is(err, privacy.Skip) {
			return err
		}

		// otherwise check against the current context
		return rule.CheckCurrentOrgAccess(ctx, nil, relation)
	})
}

// CheckOrgRelationAccess checks if the requestor has the given relation on the current organization
func CheckOrgRelationAccess(relation string) privacy.QueryMutationRule {
	return privacy.ContextQueryMutationRule(func(ctx context.Context) error {
		if auth.IsInternalRequest(ctx) {
			return privacy.Allow
		}

		// without an organization CheckCurrentOrgAccess falls through to allow, so require one here
		if _, err := auth.GetOrganizationIDFromContext(ctx); err != nil {
			return privacy.Denyf("organization required to check %s access", relation)
		}

		return rule.CheckCurrentOrgAccess(ctx, nil, relation)
	})
}

// CheckOrgWriteAccess checks if the requestor has access to edit the organization
func CheckOrgWriteAccess() privacy.MutationRule {
	return privacy.MutationRuleFunc(func(ctx context.Context, m ent.Mutation) error {
		logx.FromContext(ctx).Debug().Msg("checking org write access")
		return rule.CheckCurrentOrgAccess(ctx, m, fgax.CanEdit)
	})
}

// CheckOrgAuditorAccess checks if the requestor has auditor access the organization
func CheckOrgAuditorAccess() privacy.QueryRule {
	return CheckOrgRelationAccess(fgax.AuditorRelation)
}

// CheckOrgAccess checks if the requestor has access to read the organization
func CheckOrgAccess() privacy.MutationRule {
	return privacy.MutationRuleFunc(func(ctx context.Context, m ent.Mutation) error {
		relation := fgax.CanView

		logx.FromContext(ctx).Debug().Msg("checking org read access")

		if err := rule.CheckSubjectScope(ctx, m.Type(), relation, nil); !errors.Is(err, privacy.Skip) {
			return err
		}

		return rule.CheckCurrentOrgAccess(ctx, m, relation)
	})
}

// DenyQueryIfNotAuthenticated denies a query if the user is not authenticated
func DenyQueryIfNotAuthenticated() privacy.QueryRule {
	return privacy.QueryRuleFunc(func(ctx context.Context, _ ent.Query) error {
		_, ok := auth.CallerFromContext(ctx)
		if !ok {
			logx.FromContext(ctx).Info().Msg("unable to get authenticated user context")

			return auth.ErrNoAuthUser
		}

		return nil
	})
}

// DenyMutationIfNotAuthenticated denies a mutation if the user is not authenticated
func DenyMutationIfNotAuthenticated() privacy.MutationRule {
	return privacy.MutationRuleFunc(func(ctx context.Context, _ ent.Mutation) error {
		_, ok := auth.CallerFromContext(ctx)
		if !ok {
			logx.FromContext(ctx).Info().Msg("unable to get authenticated user context")

			return auth.ErrNoAuthUser
		}

		return nil
	})
}

// CheckFeatureAccess ensures the requesting organization has the given feature enabled.
func CheckFeatureAccess(feature string) privacy.QueryMutationRule {
	return rule.AllowIfHasFeature(feature)
}

// CheckAnyFeatureAccess ensures the requesting organization has at least one of the provided features enabled.
func CheckAnyFeatureAccess(features ...models.OrgModule) privacy.QueryMutationRule {
	return rule.AllowIfHasAnyFeature(features...)
}

// CheckEdgesForAddedAccess checks if the user has access to the object they are trying to add permissions to
// it will look at the AddedEdges and check if the user has access to the object
func CheckEdgesForAddedAccess(ctx context.Context, m ent.Mutation, edges []string) error {
	return checkEdgesEditAccess(ctx, m, edges, true)
}

// CheckEdgesForRemovedAccess checks if the user has access to the object they are trying to remove permissions from
func CheckEdgesForRemovedAccess(ctx context.Context, m ent.Mutation, edges []string) error {
	return checkEdgesEditAccess(ctx, m, edges, false)
}

// checkEdgesEditAccess takes a list of edges and looks for the permissions edges to confirm the user has edit access
func checkEdgesEditAccess(ctx context.Context, m ent.Mutation, edges []string, added bool) error {
	actor, ok := auth.CallerFromContext(ctx)
	if !ok {
		logx.FromContext(ctx).Error().Msg("unable to get caller from context for edge checks")

		return auth.ErrNoAuthUser
	}

	if actor.IsAnonymous() {
		// allow for anon creation setting on the trust center edge
		if allowTrustCenterEdgeForAnon(ctx, m, edges) {
			return nil
		}

		logx.FromContext(ctx).Error().Str("mutation", m.Type()).Strs("edges", edges).Msg("anon request trying to edit edge")

		return auth.ErrNoAuthUser
	}

	for _, edge := range edges {
		relationCheck := fgax.CanEdit

		edgeMap := mapEdgeToObjectType(ctx, m.Type(), edge)
		if edgeMap.SkipEditCheck {
			if edgeMap.CheckViewAccess {
				relationCheck = fgax.CanView
			} else {
				// not required to check the edge, so skip
				continue
			}
		}

		var ids []ent.Value
		if added {
			ids = m.AddedIDs(edge)
		} else {
			ids = m.RemovedIDs(edge)
		}

		for _, id := range ids {
			idStr, idOk := id.(string)
			if !idOk {
				logx.FromContext(ctx).Warn().Interface("id", id).Msg("id is not a string, unable to check access")

				continue
			}

			if idStr == "" {
				logx.FromContext(ctx).Debug().Msg("id is empty, nothing to check, validation will catch this later")

				continue
			}

			orgID := actor.OrganizationID
			if orgID == "" {
				logx.FromContext(ctx).Error().Msg("unable to get organization id from context")

				return auth.ErrNoAuthUser
			}

			if edgeMap.ObjectType == organization.Label {
				idStr = orgID
			}

			confirmedInOrganization := true
			if err := rule.EnsureObjectInOrganization(ctx, m, edgeMap.ObjectType, idStr, orgID); err != nil {
				if access.Deny(err) {
					// do not allow scope check if the object is not part of the organization, force
					// fga checks
					confirmedInOrganization = false
					// if its not system owned, return error - not access will be allowed
					if !edgeMap.HasSystemOwnedField || !rule.CheckIsSystemOwned(ctx, m, edgeMap.ObjectType, idStr) {
						logx.FromContext(ctx).Error().Err(err).Msg("object is not part of the organization")

						return fmt.Errorf("%s (id: %s) was not found: %w", edgeMap.ObjectType, idStr, generated.ErrPermissionDenied)
					}
				}
			}

			// check api token scope first, as api tokens will have full access to object types they have scope for
			if confirmedInOrganization {
				// if EnsureObjectInOrganization confirms the user is a member of the org,
				// we do not check fga for user ( as no tuples exists ).
				// the only check we need here is org membership validation
				if edgeMap.ObjectType == user.Label && edgeMap.CheckViewAccess {
					continue
				}

				if err := rule.CheckSubjectScope(ctx, edgeMap.ObjectType, relationCheck, nil); access.Allow(err) {
					// make sure continue so all edges are checked, but no need to check fga as access is already allowed
					continue
				}
			}

			ac := fgax.AccessCheck{
				Relation:    relationCheck,
				ObjectID:    idStr,
				ObjectType:  fgax.Kind(edgeMap.ObjectType),
				SubjectID:   actor.SubjectID,
				SubjectType: actor.SubjectType(),
			}

			if allow, err := utils.CheckAccess(ctx, utils.AuthzClient(ctx, m), ac); err != nil || !allow {
				logx.FromContext(ctx).Error().Err(err).Str("edge", edge).Str("relation", ac.Relation).Str("object_id", ac.ObjectID).Str("object_type", edgeMap.ObjectType).Msg("user does not have access to the object for edge permissions")

				if confirmedInOrganization {
					return generated.ErrPermissionDenied
				}

				// return privacy deny -> not found return if we did not confirm the object
				// was in the organization
				return privacy.Deny
			}
		}
	}

	return nil
}

// mapEdgeToObjectType maps the edge to the object type and returns the EdgeAccess
// based on the generated access map
func mapEdgeToObjectType(ctx context.Context, schema string, edge string) authzgenerated.EdgeAccess {
	logx.FromContext(ctx).Debug().Str("schema", schema).Str("edge", edge).Msg("mapping edge to object type")
	schemaType := strcase.SnakeCase(schema)

	schemaMap, ok := authzgenerated.EdgeAccessMap[schemaType]
	if !ok {
		logx.FromContext(ctx).Error().Str("schema", schema).Msg("schema not found in edge access map")
		return authzgenerated.EdgeAccess{}
	}

	edgeAccess, ok := schemaMap[edge]
	if !ok {
		logx.FromContext(ctx).Error().Str("edge", edge).Msg("edge not found in edge access map for schema")

		return authzgenerated.EdgeAccess{}
	}

	return edgeAccess
}

// allowTrustCenterEdgeForAnon reports whether an anonymous trust center caller may set the edges: the
// trust_center edge of a trust center child, and on a new nda request also the documents it asks for.
// The nda request hook verifies those documents belong to the trust center and can be granted
func allowTrustCenterEdgeForAnon(ctx context.Context, m ent.Mutation, edges []string) bool {
	if !auth.IsTrustCenterFromContext(ctx) {
		return false
	}

	allowed := []string{trustcenterndarequest.EdgeTrustCenter}
	if m.Type() == generated.TypeTrustCenterNDARequest && m.Op().Is(ent.OpCreate) {
		allowed = append(allowed, trustcenterndarequest.EdgeTrustCenterDocs)
	}

	return lo.Every(allowed, edges)
}
