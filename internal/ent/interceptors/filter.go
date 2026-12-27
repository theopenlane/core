package interceptors

import (
	"context"
	"errors"
	"strings"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"github.com/rs/zerolog"
	"github.com/stoewer/go-strcase"
	"github.com/theopenlane/entx/history"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/intercept"
	"github.com/theopenlane/core/v2/internal/ent/hooks/contextx"
	access "github.com/theopenlane/core/v2/internal/ent/privacy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/jsonx"
	"github.com/theopenlane/utils/mapx"
)

const (
	// this allows auditors access to view the top level organization, without having full read access to everything only org owned
	canViewOrg fgax.Relation = "can_view_org"
)

// ownerParents maps a schema with no organization owner to the parent that has one, set by the schema mixins at startup
var ownerParents = map[string]string{}

// SetOwnerParent records the parent that owns a schema
func SetOwnerParent(schemaName, parent string) {
	ownerParents[schemaName] = parent
}

// FilterListQuery filters any list query to only include the objects that the user has access to
// This is automatically added to all schemas using the ObjectOwnedMixin, so should not be added
// directly if that mixin is used
// This function is intended to filter the query before it is run using the ListObjectsRequest
// and should not be used for large lists
func FilterListQuery() ent.Interceptor {
	return TraverseFunc(AddIDPredicate)
}

// AddIDPredicate adds a predicate to the query to only include the objects that the user has access to
// This should only be used for queries where we are not directly filtering on the `id` field of the object
// e.g. memberships and history tables, and when there are a limited number of objects to filter
// the FilterQueryResults function should be used in most cases due to performance issues of ListObjectsRequest
func AddIDPredicate(ctx context.Context, q Query) error {
	// bypass checks on internal read requests
	if auth.IsInternalReadRequest(ctx) {
		return nil
	}

	// Membership tables should use the object_id field,
	// e.g. GroupMembership should use group_id
	isMembership := strings.Contains(q.Type(), "Membership")

	// types that are filtered by another field than id
	// History uses `ref`
	isHistory := strings.Contains(q.Type(), "History")

	objectType := rule.GetFGAObjectType(q)

	// limit memberships and history to the caller's organizations before the scope check can skip the filter
	if (isMembership || isHistory) && !auth.HasCrossOrgCapabilities(ctx) {
		caller, ok := auth.CallerFromContext(ctx)
		if !ok {
			return auth.ErrNoAuthUser
		}

		if isHistory {
			if err := addHistoryOrgFilter(ctx, q, caller); err != nil {
				return err
			}
		} else if err := addObjectOwnerFilter(ctx, q, strcase.SnakeCase(objectType), caller.OrgIDs()); err != nil {
			return err
		}
	}

	// Never skip the filter for organization queries, as we need to ensure the user has access to the organization itself
	isOrganizationQuery := strings.EqualFold(objectType, "organization")

	var relation fgax.Relation
	if !isOrganizationQuery {
		relation = fgax.CanView
		// skip filter if the subject has full organization view access for the object type
		if err := rule.CheckSubjectScope(ctx, objectType, fgax.CanView, nil); err != nil {
			if access.Allow(err) {
				return nil
			}

			if errors.Is(err, rule.ErrRequiredScopeNotSet) {
				return err
			}
		}
	} else {
		// organization queries should allow auditor access
		relation = canViewOrg
	}

	objectIDs, err := GetAuthorizedObjectIDs(ctx, objectType, relation)
	if err != nil {
		return err
	}

	switch {
	case isHistory:
		q.WhereP(
			sql.FieldIn("ref", objectIDs...),
		)

	case isMembership:
		column := strings.ToLower(objectType) + "_id"
		q.WhereP(
			sql.FieldIn(column, objectIDs...),
		)
	default:
		q.WhereP(
			sql.FieldIn("id", objectIDs...),
		)
	}

	return nil
}

// addHistoryOrgFilter limits history to the caller's organizations, fga alone allows public records from any organization
func addHistoryOrgFilter(ctx context.Context, q Query, caller *auth.Caller) error {
	schema, ok := entityops.LookupSchema(strings.TrimSuffix(q.Type(), "History"))
	if !ok {
		logx.FromContext(ctx).Error().Str("query_type", q.Type()).Msg("history has no matching schema")

		return ErrRetrievingObjects
	}

	orgIDs := caller.OrgIDs()

	switch {
	case schema.OwnerField != "":
		// system owned records have no owner
		q.WhereP(sql.OrPredicates(sql.FieldIn(schema.OwnerField, orgIDs...), sql.FieldIsNull(schema.OwnerField)))
	case schema.Name == generated.TypeOrganization:
		q.WhereP(sql.FieldIn("ref", orgIDs...))
	case schema.Name == generated.TypeFile:
		// support callers skip fga, so they cannot see files without an organization
		q.WhereP(fileHistoryOwnedByOrgsP(orgIDs, !caller.Has(auth.CapOrgSupport)))
	default:
		// this returns an error when the schema has no owner parent
		return addObjectOwnerFilter(ctx, q, ownerParents[schema.Snake], orgIDs)
	}

	return nil
}

// addObjectOwnerFilter limits the query to rows whose parent object is owned by one of the given organizations
func addObjectOwnerFilter(ctx context.Context, q Query, objectOwner string, orgIDs []string) error {
	parentSchema, ok := entityops.LookupSchema(objectOwner)
	if !ok || parentSchema.OwnerField == "" {
		logx.FromContext(ctx).Error().Str("query_type", q.Type()).Str("object_owner", objectOwner).Msg("object owner has no organization scoping")

		return ErrRetrievingObjects
	}

	q.WhereP(parentOwnedByOrgsP(parentSchema.Plural, parentSchema.OwnerField, objectOwner+"_id", orgIDs))

	return nil
}

// GetAuthorizedObjectIDs does a list objects request to pull all ids the current user
// has access to within the FGA system
func GetAuthorizedObjectIDs(ctx context.Context, queryType string, relation fgax.Relation) ([]string, error) {
	caller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return []string{}, nil
	}

	// get the type of the query, removing the History suffix
	objectType := strings.Replace(queryType, "History", "", 1)

	req := fgax.ListRequest{
		SubjectID:   caller.SubjectID,
		SubjectType: caller.SubjectType(),
		ObjectType:  strcase.SnakeCase(objectType),
		Relation:    relation.String(),
	}

	if strings.Contains(queryType, "History") {
		logx.FromContext(ctx).Debug().Msg("adding history relation to list request")

		req.Relation = fgax.CanViewAuditLog
	}

	resp, err := utils.AuthzClientFromContext(ctx).ListObjectsRequest(ctx, req)
	if err != nil {
		return []string{}, err
	}

	objectIDs := make([]string, 0, len(resp.Objects))

	for _, obj := range resp.Objects {
		entity, err := fgax.ParseEntity(obj)
		if err != nil {
			return []string{}, nil
		}

		objectIDs = append(objectIDs, entity.Identifier)
	}

	return objectIDs, nil
}

// SkipperFunc is a function that determines whether the FGA filter should be skipped for a query
type SkipperFunc func(ctx context.Context) bool

// SkipQueryOps returns a SkipperFunc that skips the FGA filter for the given query modes.
// Use this on schemas that cannot use withSkipFilterInterceptor (e.g. those backed by newOrgOwnedMixin)
// but are safe to skip FGA on list queries because org membership implies view access and blocked
// groups are already enforced at the SQL level via GroupPermissionsMixin
func SkipQueryOps(mode SkipMode) SkipperFunc {
	return func(ctx context.Context) bool {
		if mode == SkipNone {
			return false
		}

		if mode == SkipAll {
			return true
		}

		ctxQuery := ent.QueryFromContext(ctx)
		if ctxQuery == nil {
			return false
		}

		switch ctxQuery.Op {
		case AllOperation:
			return mode&SkipAllQuery != 0
		case OnlyOperation:
			return mode&SkipOnlyQuery != 0
		case ExistOperation:
			return mode&SkipExistsQuery != 0
		case IDsOperation:
			return mode&SkipIDsQuery != 0
		default:
			return false
		}
	}
}

// logObjectIDs logs object IDs with full details at debug level, just counts at info level
func logObjectIDs(ctx context.Context, objectType string, objectIDs []string, msg string) {
	logger := logx.FromContext(ctx)

	if logger.GetLevel() == zerolog.DebugLevel {
		logger.Debug().Str("object_type", objectType).Strs("object_ids", objectIDs).Msg(msg)
	} else {
		logger.Info().Str("object_type", objectType).Int("object_count", len(objectIDs)).Msg(msg)
	}
}

// FilterQueryResults filters the results of a query to only include the objects that the user has access to
// This is automatically added to all schemas using the ObjectOwnedMixin, so should not be added
// directly if that mixin is used
// This function is intended to filter results after the query is run using the BatchCheck in FGA
// which is more performant than the ListObjectsRequest, especially for large lists
func FilterQueryResults[V any](forceFilter SkipperFunc, customSkip ...SkipperFunc) ent.InterceptFunc {
	return func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, query ent.Query) (ent.Value, error) {
			return filterQueryResults[V](ctx, query, next, forceFilter, customSkip...)
		})
	}
}

// filterQueryResults filters the results of a query to only include the objects that the user has access to
// using the BatchCheck in FGA and returns the filtered results as the ent.Value based on the provided type
func filterQueryResults[V any](ctx context.Context, query ent.Query, next ent.Querier, forceFilter SkipperFunc, customSkip ...SkipperFunc) (ent.Value, error) {
	// by pass checks on invite or pre-allowed request
	// convert the query to an intercept query
	q, err := intercept.NewQuery(query)
	if err != nil {
		return nil, err
	}

	if skipFilter(ctx, q, forceFilter, customSkip...) {
		return next.Query(ctx, query)
	}

	v, err := next.Query(ctx, query)
	if err != nil {
		return nil, err
	}

	ctxQuery := ent.QueryFromContext(ctx)

	switch ctxQuery.Op {
	case ent.OpQueryCount:
		// nothing to filter if we're just counting
		return v, nil
	case ent.OpQueryIDs, ent.OpQueryFirstID, ent.OpQueryOnlyID:
		// note: OpQueryOnlyID uses IDs() internally, and returns a slice, not a single id
		ids, ok := v.([]string)
		if !ok {
			logx.FromContext(ctx).Error().Str("query_type", q.Type()).Str("operation", string(ctxQuery.Op)).Msgf("failed to cast query results to expected slice %T", v)

			return nil, ErrRetrievingObjects
		}

		return filterIDList(ctx, ids, rule.GetFGAObjectType(q))
	default:
		switch t := v.(type) {
		case []*V:
			contextx.SetRawCount(ctx, len(t))

			return filterListObjects[V](ctx, t, q)
		case *V:
			return singleObjectCheck[V](ctx, t, q)
		default:
			// non-standard query results, return as is
			return v, nil
		}
	}
}

func skipFilter(ctx context.Context, q intercept.Query, forceFilter SkipperFunc, customSkipperFunc ...SkipperFunc) bool {
	// bypass checks on internal read requests
	if auth.IsInternalReadRequest(ctx) {
		return true
	}

	if ok := history.IsHistoryRequest(ctx); ok {
		// skip filtering for history requests
		return true
	}

	// skip object owned filtering for the support user
	if auth.HasInContextCaller(ctx, auth.CapOrgSupport) {
		return true
	}

	// skip filter if the subject has full organization view access for the object type
	objectType := rule.GetFGAObjectType(q)

	// only check subject scope when the caller has not indicated that filtering must always run
	if forceFilter == nil || !forceFilter(ctx) {
		if err := rule.CheckSubjectScope(ctx, objectType, fgax.CanView, nil); access.Allow(err) {
			return true
		}
	}

	// if the custom skipper function is set and returns true, skip the filter
	for _, f := range customSkipperFunc {
		if f(ctx) {
			return true
		}
	}

	return false
}

// filterIDList filters a list of object ids to only include the objects that the user has access to
func filterIDList(ctx context.Context, ids []string, objectType string) ([]string, error) {
	allowedIDs, err := filterAuthorizedObjectIDs(ctx, objectType, ids)
	if err != nil {
		return nil, err
	}

	return allowedIDs, nil
}

// filterListObjects filters a list of objects to only include the objects that the user has access to
// and returns the filtered list as the ent.Value
func filterListObjects[T any](ctx context.Context, v ent.Value, q intercept.Query) (ent.Value, error) {
	listResults := v.([]*T)
	if len(listResults) == 0 {
		return v, nil
	}

	objectIDs, err := getObjectIDsFromEntValues(v)
	if err != nil {
		return nil, err
	}

	allowedIDs, err := filterAuthorizedObjectIDs(ctx, rule.GetFGAObjectType(q), objectIDs)
	if err != nil {
		return nil, err
	}

	// if no results are allowed, return an empty list
	if len(allowedIDs) == 0 {
		return make([]*T, 0), nil
	}

	// if all the results are allowed, return early
	if len(allowedIDs) == len(objectIDs) {
		return v, nil
	}

	// filter the results based on the allowed ids
	// this must be done in the same order as the original list
	// to maintain the order of the results
	allowed := mapx.MapSetFromSlice(allowedIDs)

	filteredResults := make([]*T, 0, len(allowedIDs))

	for _, item := range listResults {
		objID, err := getObjectIDFromEntValue(item)
		if err != nil {
			return nil, err
		}

		if _, ok := allowed[objID]; ok {
			filteredResults = append(filteredResults, item)
		}
	}

	// return the filtered results
	return filteredResults, nil
}

// singleObjectCheck checks if a single object is allowed and returns the object if it is
func singleObjectCheck[T any](ctx context.Context, v ent.Value, q intercept.Query) (ent.Value, error) {
	objectIDs, err := getObjectIDsFromEntValues(v)
	if err != nil {
		return nil, err
	}

	allowedIDs, err := filterAuthorizedObjectIDs(ctx, rule.GetFGAObjectType(q), objectIDs)
	if err != nil {
		return nil, err
	}

	// if the query is a single result query, we don't need to filter, if it was allowed
	// it would have been returned
	if len(allowedIDs) == 0 {
		return nil, nil
	}

	return v, nil
}

// getObjectIDFromEntValues extracts the object id from a generic ent value (used for list queries)
// this function should be called after the query has been successful to get the returned object ids
func getObjectIDsFromEntValues(m ent.Value) ([]string, error) {
	type objectIDer struct {
		ID string `json:"id"`
	}

	var results []objectIDer
	if err := jsonx.RoundTrip(m, &results); err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(results))
	for _, d := range results {
		ids = append(ids, d.ID)
	}

	return ids, nil
}

// getObjectIDFromEntValue extracts the object id from a generic ent value (used for single object
// queries) this function should be called after the query has been successful to get the returned object ids from the object
func getObjectIDFromEntValue(m ent.Value) (string, error) {
	type objectIDer struct {
		ID string `json:"id"`
	}

	var res objectIDer
	if err := jsonx.RoundTrip(m, &res); err != nil {
		return "", err
	}

	return res.ID, nil
}

// filterAuthorizedObjectIDs takes all the object ids returned from a query and will filter the results
// this is intended to be used in place of GetAuthorizedObjectIDs when you already have the object ids
// and just need to filter them based on the user's permissions
func filterAuthorizedObjectIDs(ctx context.Context, objectType string, objectIDs []string) ([]string, error) {
	logObjectIDs(ctx, objectType, objectIDs, "filtering authorized object ids")

	var (
		subjectID   string
		subjectType string
	)

	caller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return []string{}, nil
	}

	subjectID = caller.SubjectID

	if caller.IsAnonymous() {
		subjectType = auth.UserSubjectType
	} else {
		subjectType = caller.SubjectType()
	}

	checks := []fgax.AccessCheck{}

	for _, id := range objectIDs {
		ac := fgax.AccessCheck{
			SubjectID:   subjectID,
			SubjectType: subjectType,
			ObjectID:    id,
			ObjectType:  fgax.Kind(strcase.SnakeCase(objectType)), // convert to snake case e.g. InternalPolicy -> internal_policy
			Relation:    fgax.CanView,
		}

		checks = append(checks, ac)
	}

	allowedIDs, err := utils.AuthzClientFromContext(ctx).BatchCheckObjectAccess(ctx, checks)
	if err != nil {
		return []string{}, err
	}

	return allowedIDs, nil
}
