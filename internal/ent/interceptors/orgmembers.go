package interceptors

import (
	"context"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"github.com/99designs/gqlgen/graphql"
	"github.com/samber/lo"

	"github.com/theopenlane/entx"
	"github.com/theopenlane/entx/history"
	"github.com/theopenlane/gqlgen-plugins/graphutils"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/common/fgascopes"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/intercept"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/privacy"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/ent/historygenerated/orgmembershiphistory"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
)

const (
	isDeletedProperty = "is_deleted"
)

// TraverseOrgMembers is middleware to change the Org Members query
func TraverseOrgMembers() ent.Interceptor {
	return intercept.TraverseOrgMembership(func(ctx context.Context, q *generated.OrgMembershipQuery) error {
		if auth.IsAnonymousFromContext(ctx) {
			return privacy.Denyf("anonymous users cannot access organization members")
		}

		ctxQuery := ent.QueryFromContext(ctx)

		if isRequestIncludingHistory(ctx) {
			// needed because we cannot always include this else it would fail if
			// client requests totalCount or others because the query would not contain this.
			q.Modify(withOrgMembershipHistoryModifier(ctxQuery.Op == "All"))
		}

		if auth.HasCrossOrgCapabilities(ctx) {
			return nil
		}

		// Organization list queries should not be deduped, they
		// will show up under each org they are a member of
		if ctxQuery.Type == generated.TypeOrganization {
			return nil
		}

		orgIDs, err := auth.GetOrganizationIDsFromContext(ctx)
		if err != nil {
			logx.FromContext(ctx).Error().Msg("unable to get authenticated user context while traversing org members")
			return auth.ErrNoAuthUser
		}

		// get all parent orgs to ensure we get all OrgMembers in the org tree
		allOrgsIDs, err := getAllParentOrgIDs(ctx, orgIDs)
		if err != nil {
			return err
		}

		// sets the organization id on the query for the current organization
		q.Where(orgmembership.OrganizationIDIn(allOrgsIDs...))

		return nil
	})
}

// InterceptorOrgMember is middleware to change the OrgMember query result
func InterceptorOrgMember() ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return intercept.OrgMembershipFunc(func(ctx context.Context, q *generated.OrgMembershipQuery) (generated.Value, error) {
			// run the query
			v, err := next.Query(ctx, q)
			if err != nil {
				return nil, err
			}

			if orgMembersSkipInterceptor(ctx) {
				return v, nil
			}

			// deduplicate the org members if the query is for org members
			members, ok := v.([]*generated.OrgMembership)
			if !ok || len(members) == 0 {
				return v, nil
			}

			if isRequestIncludingHistory(ctx) {
				for _, om := range members {
					if v, err := om.Value(isDeletedProperty); err == nil {
						om.IsDeleted, _ = v.(bool)
					}
				}

				if err := includeRemovedUserEdges(ctx, members); err != nil {
					return nil, err
				}
			}

			res, err := dedupeOrgMembers(ctx, members)
			if err != nil {
				return nil, err
			}

			if !graphutils.CheckForRequestedField(ctx, "additionalRoles") {
				return res, nil
			}

			// get additional roles per result
			for i, r := range res {
				res[i].AdditionalRoles, err = getFunctionalRoles(ctx, r.UserID)
				if err != nil {
					return nil, err
				}
			}

			return res, nil
		})
	})
}

func getFunctionalRoles(ctx context.Context, userID string) ([]string, error) {
	orgID, err := auth.GetOrganizationIDFromContext(ctx)
	if err != nil {
		return []string{}, nil
	}

	return GetFunctionalRolesForSubject(ctx, auth.UserSubjectType, userID, orgID)
}

// GetFunctionalRolesForSubject returns the display names of the functional/organization roles
// assigned to the given subject on the organization. The subject is a user or a group tupleset
// (e.g. subjectType "group" with subjectID "<groupID>#member"), matching how the roles were assigned.
func GetFunctionalRolesForSubject(ctx context.Context, subjectType, subjectID, orgID string) ([]string, error) {
	_, ok := auth.CallerFromContext(ctx)
	if !ok {
		return []string{}, nil
	}

	req := fgax.ListAccess{
		SubjectType: subjectType,
		SubjectID:   subjectID,
		ObjectID:    orgID,
		ObjectType:  fgax.Kind(generated.TypeOrganization),
		Relations:   fgascopes.OrganizationRoleIDs,
	}

	client := utils.AuthzClientFromContext(ctx)
	if client == nil {
		return []string{}, nil
	}

	assignedRoles, err := client.ListRelations(ctx, req, fgax.WithHighConsistency())
	if err != nil {
		return []string{}, err
	}

	return fgascopes.OrganizationRoleNames(assignedRoles), nil
}

// dedupeOrgMembers removes duplicate org members from the list
func dedupeOrgMembers(ctx context.Context, members []*generated.OrgMembership) ([]*generated.OrgMembership, error) {

	missingOrgs := lo.Uniq(lo.FilterMap(members, func(om *generated.OrgMembership, _ int) (string, bool) {
		return om.OrganizationID, om.Edges.Organization == nil && om.OrganizationID != ""
	}))

	var orgsMap map[string]*generated.Organization

	if len(missingOrgs) > 0 {
		orgs, err := utils.EntClientFromContext(ctx).Organization.Query().
			Where(organization.IDIn(missingOrgs...)).
			Select(organization.FieldID, organization.FieldParentOrganizationID).
			All(entx.SkipSoftDelete(auth.WithInternalReadContext(ctx)))
		if err != nil {
			return nil, err
		}

		orgsMap = lo.KeyBy(orgs, func(o *generated.Organization) string {
			return o.ID
		})
	}

	seen := map[string]int{}
	deduped := make([]bool, len(members))

	for idx, om := range members {
		org := om.Edges.Organization
		if org == nil {
			org = orgsMap[om.OrganizationID]
		}

		if org == nil {
			seen[om.UserID] = idx

			continue
		}

		children, err := org.QueryChildren().All(ctx)
		if err != nil {
			return nil, err
		}

		shouldSkip := org.ParentOrganizationID == "" && len(children) == 0
		knownIdx, ok := seen[om.UserID]

		switch {
		case !ok, shouldSkip:
			seen[om.UserID] = idx
		case members[knownIdx].IsDeleted && !om.IsDeleted:
			deduped[knownIdx] = true
			seen[om.UserID] = idx
		default:
			deduped[idx] = true
		}
	}

	return lo.Filter(members, func(_ *generated.OrgMembership, index int) bool {
		return !deduped[index]
	}), nil
}

// orgMembersSkipInterceptor includes conditions to skip the org members interceptor
func orgMembersSkipInterceptor(ctx context.Context) bool {
	// internal requests don't need to dedupe the org members
	if auth.IsInternalRequest(ctx) {
		return true
	}

	// Organization list queries should not be deduped, they
	// will show up under each org they are a member of
	ctxQuery := ent.QueryFromContext(ctx)

	return ctxQuery.Type == generated.TypeOrganization
}

func isRequestIncludingHistory(ctx context.Context) bool {
	fCtx := graphql.GetFieldContext(ctx)
	if fCtx == nil {
		return false
	}

	where, ok := fCtx.Args["where"].(*generated.OrgMembershipWhereInput)
	if !ok || where == nil {
		return false
	}

	return lo.FromPtr(where.IncludeDeleted)
}

func includeRemovedUserEdges(ctx context.Context, members []*generated.OrgMembership) error {
	missingMembers := lo.Filter(members, func(om *generated.OrgMembership, _ int) bool {
		_, err := om.Edges.UserOrErr()
		return om.IsDeleted && om.UserID != "" && generated.IsNotFound(err)
	})
	if len(missingMembers) == 0 {
		return nil
	}

	userIDs := lo.Map(missingMembers, func(om *generated.OrgMembership, _ int) string {
		return om.UserID
	})

	users, err := utils.EntClientFromContext(ctx).User.Query().
		Where(user.IDIn(lo.Uniq(userIDs)...)).
		Select(user.FieldID, user.FieldDisplayName).
		All(entx.SkipSoftDelete(auth.WithInternalReadContext(ctx)))
	if err != nil {
		return err
	}

	groupByID := lo.KeyBy(users, func(u *generated.User) string {
		return u.ID
	})

	for _, om := range missingMembers {
		om.Edges.User = groupByID[om.UserID]
	}

	return nil
}

// withOrgMembershipHistoryModifier modifies the query to include the org_membership_history while preserving the
// pagination among others else we'd need to change how pagination loading works for history
// but since this is one off, we don't need to do that and others will ideally just go through the history
// schemas directly
func withOrgMembershipHistoryModifier(includeDeleted bool) func(*sql.Selector) {
	return func(s *sql.Selector) {
		cols := lo.Replace(orgmembership.Columns, orgmembership.FieldID,
			sql.As(orgmembershiphistory.FieldRef, orgmembership.FieldID), 1)

		sel := sql.Select(orgmembership.Columns...).
			AppendSelectExprAs(sql.Raw("FALSE"), isDeletedProperty).
			// the original org_memberships table does have the history timestamp
			AppendSelectExprAs(sql.Raw("NULL"), orgmembershiphistory.FieldHistoryTime).
			From(sql.Table(orgmembership.Table))

		histSel := sql.Select(cols...).
			AppendSelectExprAs(sql.Raw("TRUE"), isDeletedProperty).
			AppendSelect(orgmembershiphistory.FieldHistoryTime).
			From(sql.Table(orgmembershiphistory.Table)).
			Where(sql.EQ(orgmembershiphistory.FieldOperation, history.OpTypeDelete))

		latest := sql.SelectExpr(sql.Raw("DISTINCT ON (organization_id, user_id) *")).
			From(sel.UnionAll(histSel).As("memberships")).
			OrderBy(
				orgmembership.FieldOrganizationID,
				orgmembership.FieldUserID,
				isDeletedProperty,
				sql.Desc(orgmembershiphistory.FieldHistoryTime),
				sql.Desc(orgmembership.FieldID),
			)

		s.From(latest.As(orgmembership.Table))

		if includeDeleted {
			s.AppendSelect(s.C(isDeletedProperty))
		}
	}
}
