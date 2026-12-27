package schema

import (
	"context"
	"fmt"
	"slices"

	"entgo.io/ent"
	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"entgo.io/ent/schema/mixin"

	"github.com/rs/zerolog/log"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/entx"
	"github.com/theopenlane/entx/accessmap"

	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/interceptors"
	access "github.com/theopenlane/core/v2/internal/ent/privacy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/privacy/token"
)

// ObjectOwnedMixin is a mixin for object owned entities
type ObjectOwnedMixin struct {
	mixin.Schema
	// Ref table for the id
	Ref string
	// SchemaName is the singular name of the schema, used to name the indexes
	SchemaName string
	// Kind of the object, only used for Organization owned flavors, its set by default either
	// with the OrgOwnedMixin or using the withOrganizationOwner option
	Kind any
	// FieldNames are the name of the field in the schema that can own / controls permissions of the object, e.g. "owner_id" or "program_id"
	FieldNames []string
	// OwnerRelation is the relation of the owner (user or service) that created the object, defaults to "parent"
	OwnerRelation string
	// AllowEmptyForSystemAdmin allows the owner id field to be empty for system admins
	AllowEmptyForSystemAdmin bool
	// SkipOrgInterceptorType skips the org interceptor for that schema for all queries, or specific types,
	// this is useful for tokens, etc
	SkipOrgInterceptorType interceptors.SkipMode
	// SkipListFilterInterceptor skips the the filter for list queries, this can be used to bypass fga checks
	// when permissions can be determined solely based on the organization filter and group permissions
	SkipListFilterInterceptor interceptors.SkipMode
	// SkipListFilterInterceptorSkipperFunc is a custom function to determine if the list filter interceptor should be skipped
	SkipListFilterInterceptorSkipperFunc func(ctx context.Context) bool
	// ForceFilterFn when set, prevents the scope check from short-circuiting the filter
	// use this for schemas where org-wide scope does not imply access to all objects of this type
	ForceFilterFn func(ctx context.Context) bool
	// SkipTokenType skips the traverser or hook if the token type is found in the context
	SkipTokenType []token.PrivacyToken
	// IncludeOrganizationOwner adds the organization owner_id field and hooks to the schema
	IncludeOrganizationOwner bool
	// HookFuncs is the hook functions for the object owned mixin
	// that will be called on all mutations
	HookFuncs []HookFunc
	// InterceptorFunc is the interceptor function for the object owned mixin
	// that will be called on all queries
	InterceptorFuncs []InterceptorFunc
	// AnonymousTrustCenterScope limits anonymous trust center callers to rows of the active trust center, nil denies them
	AnonymousTrustCenterScope interceptors.AnonTrustCenterScope
	// UseListObjectsFilter allows to use the list objects filter for the object owned mixin instead of batch checks
	// use sparingly, as list objects can be expensive
	UseListObjectsFilter bool
	// OwnerFieldName is the field name for the owner, defaults to "owner_id"
	OwnerFieldName string
	// SkipDeletedAt indicates if the schema has not included the soft delete mixin
	SkipDeletedAt bool
	// WorkflowEdgeEligible marks owner edges as workflow-eligible for trigger detection.
	WorkflowEdgeEligible bool
	// SkipParentContextTuple skips the parent context tuple creation for schemas that have owner_id but permissions
	// are not based on the parent organization, and instead based on other parents
	SkipParentContextTuple bool
	filterInterceptorFunc  InterceptorFunc
}

type HookFunc func(o ObjectOwnedMixin) ent.Hook

type InterceptorFunc func(o ObjectOwnedMixin) ent.Interceptor

// newOrgOwnedMixin creates a new OrgOwnedMixin using the plural name of the schema
// and all defaults. The schema must implement the SchemaFuncs interface to be used.
// options can be passed to customize the mixin
func newObjectOwnedMixin[V any](schema any, opts ...objectOwnedOption) ObjectOwnedMixin {
	sch := toSchemaFuncs(schema)

	// defaults settings
	o := ObjectOwnedMixin{
		Ref:              sch.PluralName(),
		SchemaName:       sch.Name(),
		HookFuncs:        []HookFunc{defaultTupleUpdateFunc},
		InterceptorFuncs: []InterceptorFunc{},
		OwnerRelation:    fgax.ParentRelation,
		OwnerFieldName:   ownerFieldName,
	}

	// apply options
	for _, opt := range opts {
		opt(&o)
	}

	if (!o.IncludeOrganizationOwner) && o.AllowEmptyForSystemAdmin {
		log.Fatal().Msg("ObjectOwnedMixin: AllowEmptyForSystemAdmin cannot be set to true if withOrganizationOwner is false")
	}

	o.InterceptorFuncs = append(o.InterceptorFuncs, anonTrustCenterInterceptorFunc, getObjectInterceptor[V])

	return o
}

// withSkipTokenTypesObjects allows to set custom token types to skip the traverser or hook
func withSkipTokenTypesObjects(tokens ...token.PrivacyToken) objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.SkipTokenType = tokens
	}
}

// withHookFuncs allows to set custom hook functions
func withHookFuncs(hookFuncs ...HookFunc) objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		if hookFuncs == nil {
			o.HookFuncs = []HookFunc{}

			return
		}

		o.HookFuncs = hookFuncs
	}
}

// withSkipForSystemAdmin allows the owner id field to be empty for system admins
func withSkipForSystemAdmin() objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.AllowEmptyForSystemAdmin = true
	}
}

// withSkipperFunc allows to set a custom skipper function for the list filter interceptor
func withSkipperFunc(skipper func(ctx context.Context) bool) objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.SkipListFilterInterceptorSkipperFunc = skipper
	}
}

// withAnonymousTrustCenterAccess allows anonymous users from the trust center to access rows of the active trust center
func withAnonymousTrustCenterAccess() objectOwnedOption {
	return withAnonymousTrustCenterScope(interceptors.AnonScopeTrustCenterID)
}

// withAnonymousTrustCenterScope allows anonymous users from the trust center to access the rows matched by the scope
func withAnonymousTrustCenterScope(scope interceptors.AnonTrustCenterScope) objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.AnonymousTrustCenterScope = scope
	}
}

// anonTrustCenterInterceptorFunc scopes or denies anonymous trust center callers for every object owned schema
var anonTrustCenterInterceptorFunc InterceptorFunc = func(o ObjectOwnedMixin) ent.Interceptor {
	return interceptors.InterceptorAnonTrustCenter(o.AnonymousTrustCenterScope)
}

// withWorkflowOwnedEdges marks object owner edges as workflow-eligible.
func withWorkflowOwnedEdges() objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.WorkflowEdgeEligible = true
	}
}

// withOwnerRelation allows to set custom owner relation for the object, the default is "parent"
func withOwnerRelation(relation string) objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.OwnerRelation = relation
	}
}

// withParents allows to set custom parents for the object and it will automatically
// set the field name to be <parent>_id
func withParents(schemas ...any) objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		for _, schema := range schemas {
			sch := toSchemaFuncs(schema)

			o.FieldNames = append(o.FieldNames, fmt.Sprintf("%s_id", sch.Name()))
		}

		// with more than one parent there is no single owner
		if len(schemas) == 1 {
			interceptors.SetOwnerParent(o.SchemaName, toSchemaFuncs(schemas[0]).Name())
		}
	}
}

// orgOwnedSettings are settings common for schemas with parent organizations owners
func orgOwnedSettings(o *ObjectOwnedMixin) {
	o.IncludeOrganizationOwner = true

	o.HookFuncs = append(o.HookFuncs, orgHookCreateFunc)
	o.InterceptorFuncs = append(o.InterceptorFuncs, defaultOrgInterceptorFunc)
}

// withOrganizationOwner adds the organization owner_id field and hooks to the schema
// and optionally allows system admins to have empty owner_id
func withOrganizationOwner() objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		orgOwnedSettings(o)
	}
}

// withOrganizationOwnerFieldOnly adds the organization owner_id field but
// does not have a parent_context check for the organization; schemas that use this inherit
// permissions from parents and not the organization directly
func withOrganizationOwnerFieldOnly() objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.SkipParentContextTuple = true

		orgOwnedSettings(o)
	}
}

// withOrganizationOwnerServiceOnly adds the organization owner_id field and interceptor
// but does NOT add the editor relation tuple. This is for system-driven objects where
// only services should be able to create/edit/delete, but users can view based on org membership.
// It also replaces the default tuple update hook with one that skips creating user parent tuples.
func withOrganizationOwnerServiceOnly() objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.IncludeOrganizationOwner = true

		// Replace the default tuple update hook with a service-only version
		// that skips creating user parent tuples (since users are not allowed as parent types)
		o.HookFuncs = []HookFunc{serviceOnlyTupleUpdateFunc, orgHookCreateServiceOnlyFunc}
		o.InterceptorFuncs = append(o.InterceptorFuncs, defaultOrgInterceptorFunc)
	}
}

// withFilterQueryResults enables the FilterQueryResults interceptor
func withFilterQueryResults[V any]() objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.filterInterceptorFunc = getObjectInterceptor[V]
	}
}

// withSkipFilterInterceptor allows to skip the filter interceptor for the object owned mixin
// WARNING: this will bypass all batch or list objects checks from FGA; results will only be filtered
// based on other interceptors on the schema. For example, if a schema is object owned and has
// the group permissions mixins, the results will be filtered based on the organization and group memberships
// but no further checks will be applied.
// It is recommended to only use this on list requests to ensure single checks are
// explicitly checked via FGA.
func withSkipFilterInterceptor(mode interceptors.SkipMode) objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.SkipListFilterInterceptor = mode
	}
}

// withForceFilter prevents the scope check from short-circuiting the filter for this schema
// use when org-wide scope does not imply access to all objects of this type (e.g. File)
func withForceFilter() objectOwnedOption {
	return func(o *ObjectOwnedMixin) {
		o.ForceFilterFn = func(_ context.Context) bool { return true }
	}
}

// Indexes of the ObjectOwnedMixin
func (o ObjectOwnedMixin) Indexes() []ent.Index {
	// add the organization owner index if the flag is set or the field name is included
	if !o.IncludeOrganizationOwner && !slices.Contains(o.FieldNames, o.OwnerFieldName) {
		return []ent.Index{}
	}

	// the storage key is set explicitly because the name ent derives is "<schema>_owner_id",
	// which on some schemas is also the name of a real column and makes ent resolve the index
	// to the wrong one
	return []ent.Index{
		index.Fields(o.OwnerFieldName).
			StorageKey(fmt.Sprintf("%s_%s_idx", o.SchemaName, o.OwnerFieldName)),
	}
}

// Fields of the ObjectOwnedMixin
func (o ObjectOwnedMixin) Fields() []ent.Field {
	var fields []ent.Field

	// add the organization owner field if the flag is set
	if o.IncludeOrganizationOwner {
		fields = append(fields,
			field.String(o.OwnerFieldName).
				Comment("the ID of the organization owner of the object").
				Immutable(). // Immutable because it is set on creation and never changes
				Optional().  // Optional because it doesn't need to be provided as input
				NotEmpty().  // NotEmpty because it is required to be set in the database
				Annotations(
					entx.IntegrationMappingField().SystemControlled(),
				))
	}

	// if the field name is not defined, skip adding fields
	// this only happens for the org owned objects
	if len(o.FieldNames) == 0 || o.Kind == nil {
		return fields
	}

	for _, fieldName := range o.FieldNames {
		objectIDField := field.
			String(fieldName).
			Optional().
			Comment(fmt.Sprintf("the %v id that owns the object", getName(o.Kind)))

		// if explicitly set to allow empty values, otherwise ensure it is not empty
		if !o.AllowEmptyForSystemAdmin {
			objectIDField.NotEmpty()
		}

		fields = append(fields, objectIDField)
	}

	return fields
}

// Edges of the ObjectOwnedMixin
func (o ObjectOwnedMixin) Edges() []ent.Edge {
	var edges []ent.Edge

	// add the organization owner edge if the flag is set
	if o.IncludeOrganizationOwner {
		edges = append(edges,
			edge.From("owner", Organization.Type).
				Field(o.OwnerFieldName).
				Immutable().
				Unique().
				Annotations(
					accessmap.EdgeNoAuthCheck(),
				).
				Ref(o.Ref))
	}

	if o.Kind == nil {
		return edges
	}

	for _, fieldName := range o.FieldNames {
		ownerEdge := edge.
			From("owner", getType(o.Kind)).
			Field(fieldName).
			Ref(o.Ref).
			Annotations(
				accessmap.EdgeNoAuthCheck(),
			).
			Unique()

		edges = append(edges, ownerEdge)
	}

	return edges
}

// Hooks of the ObjectOwnedMixin
func (o ObjectOwnedMixin) Hooks() []ent.Hook {
	res := []ent.Hook{}
	for _, hookFunc := range o.HookFuncs {
		res = append(res, hookFunc(o))
	}

	return res
}

// Interceptors of the ObjectOwnedMixin
func (o ObjectOwnedMixin) Interceptors() []ent.Interceptor {
	res := []ent.Interceptor{}
	for _, interceptorFunc := range o.InterceptorFuncs {
		res = append(res, interceptorFunc(o))
	}

	return res
}

func (o ObjectOwnedMixin) Annotations() []schema.Annotation {
	isOrgOwned := o.IncludeOrganizationOwner || slices.Contains(o.FieldNames, o.OwnerFieldName)
	if !isOrgOwned {
		return []schema.Annotation{}
	}

	annotations := []schema.Annotation{entx.OrgOwnedSchema{}}

	// org-owned schemas (newOrgOwnedMixin) without FilterQueryResults never filter list queries via FGA,
	// and schemas with withSkipFilterInterceptor explicitly bypass FGA on list queries
	// — neither needs the 10x pagination overfetch multiplier
	isOrgOwnedMixin := !o.IncludeOrganizationOwner && o.filterInterceptorFunc == nil
	hasSkipInterceptor := o.SkipListFilterInterceptor != interceptors.SkipNone
	if isOrgOwnedMixin || hasSkipInterceptor {
		annotations = append(annotations, SkipFGAOverfetch{Enabled: true})
	}

	return annotations
}

// P adds a storage-level predicate to the queries and mutations for the provided field name
func (o ObjectOwnedMixin) PWithField(w interface{ WhereP(...func(*sql.Selector)) }, fieldName string, objectIDs []string) {
	selector := sql.FieldIn(fieldName, objectIDs...)
	if o.AllowEmptyForSystemAdmin && fieldName == o.OwnerFieldName {
		// allow for empty values if the flag is set
		w.WhereP(
			sql.OrPredicates(
				sql.FieldIsNull(fieldName),
				selector,
			),
		)

		return
	}

	// otherwise we are using getting all objects filtered by the field name
	// usually "id" or "owner_id"
	w.WhereP(selector)
}

// P adds the predicate to the queries, using the "id" field
func (o ObjectOwnedMixin) P(w interface{ WhereP(...func(*sql.Selector)) }, objectIDs []string) {
	o.PWithField(w, "id", objectIDs)
}

// defaultTupleUpdateFunc is the default hook function for the object owned mixin
// to add tuples to the database when creating or updating an object based on the edges
// that can own the object
var defaultTupleUpdateFunc HookFunc = func(o ObjectOwnedMixin) ent.Hook {
	ownerRelation := fgax.ParentRelation
	if o.OwnerRelation != "" {
		ownerRelation = o.OwnerRelation
	}

	return hook.On(
		hooks.HookObjectOwnedTuples(o.FieldNames, ownerRelation),
		ent.OpCreate|ent.OpUpdateOne,
	)
}

// serviceOnlyTupleUpdateFunc is a hook function for service-only objects that skips
// creating user parent tuples (since users are not allowed as parent types in the FGA model)
var serviceOnlyTupleUpdateFunc HookFunc = func(o ObjectOwnedMixin) ent.Hook {
	ownerRelation := fgax.ParentRelation
	if o.OwnerRelation != "" {
		ownerRelation = o.OwnerRelation
	}

	return hook.On(
		hooks.HookObjectOwnedTuples(o.FieldNames, ownerRelation),
		ent.OpCreate|ent.OpUpdateOne,
	)
}

// skipOrgHookForAdmins checks if the hook should be skipped for the given mutation for system admins
func (o ObjectOwnedMixin) skipOrgHookForAdmins(ctx context.Context) (bool, error) {
	if o.AllowEmptyForSystemAdmin && auth.IsSystemAdminFromContext(ctx) {
		// skip hook for system admins to create system level objects
		return true, nil
	}

	return false, nil
}

// skipQueryModeCheck checks if the query should be skipped based on the provided mode
// of the interceptor
func skipQueryModeCheck(ctx context.Context, mode interceptors.SkipMode) bool {
	if interceptors.SkipNone == mode {
		return false
	}

	if interceptors.SkipAll == mode {
		return true
	}

	ctxQuery := ent.QueryFromContext(ctx)

	switch ctxQuery.Op {
	case interceptors.AllOperation:
		if mode&interceptors.SkipAllQuery != 0 {
			return true
		}
	case interceptors.OnlyOperation:
		if mode&interceptors.SkipOnlyQuery != 0 {
			return true
		}
	case interceptors.ExistOperation:
		if mode&interceptors.SkipExistsQuery != 0 {
			return true
		}
	case interceptors.IDsOperation:
		if mode&interceptors.SkipIDsQuery != 0 {
			return true
		}
	default:
		return false
	}

	return false
}

// skipInterceptorForOrgMembers skips the interceptor if the user is an org members, allowing the view of the
// object owned objects without needing explicit tuples
// this can be used when an object adds tuples for explicit behavior, but all org members should be able to view the object
// for example, a questionnaire template owned by the organization but is sent to an external user to fill out
func skipInterceptorForOrgMembers(ctx context.Context) bool {
	if err := rule.CheckCurrentOrgAccess(ctx, nil, fgax.CanView); access.Allow(err) {
		return true
	}

	return false
}

// skipInterceptorForIntegrationManagers skips the filter interceptor for callers who can manage integrations in the org
func skipInterceptorForIntegrationManagers(ctx context.Context) bool {
	return access.Allow(rule.CheckCurrentOrgAccess(ctx, nil, rule.CanManageIntegrationsRelation))
}

// skipInterceptorForSystemAdmins skips the filter interceptor for system admins
func skipInterceptorForSystemAdmins(ctx context.Context) bool {
	return auth.IsSystemAdminFromContext(ctx)
}

// getObjectInterceptor returns the interceptor for the object owned mixin
// based on the settings configured in the mixin
func getObjectInterceptor[V any](o ObjectOwnedMixin) ent.Interceptor {
	// if the list objects filter is chosen, we will use the filter list objects interceptor
	// this is not recommend for large datasets as the query can be slow and expensive
	if o.UseListObjectsFilter {
		return interceptors.FilterListQuery()
	}

	// otherwise we will use the filter query results interceptor
	// which uses a batch check to filter the results
	// this is usually faster for large datasets where the the user has access to many objects
	customSkipperFunc := func(_ context.Context) bool {
		return false
	}

	if o.SkipListFilterInterceptor != interceptors.SkipNone {
		customSkipperFunc = func(ctx context.Context) bool {
			return skipQueryModeCheck(ctx, o.SkipListFilterInterceptor)
		}
	}

	if o.SkipListFilterInterceptorSkipperFunc != nil {
		originalFunc := customSkipperFunc

		customSkipperFunc = func(ctx context.Context) bool {
			return originalFunc(ctx) || o.SkipListFilterInterceptorSkipperFunc(ctx)
		}
	}

	return interceptors.FilterQueryResults[V](o.ForceFilterFn, customSkipperFunc)
}
