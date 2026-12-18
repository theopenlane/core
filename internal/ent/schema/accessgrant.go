package schema

import (
	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/gertd/go-pluralize"
	"github.com/theopenlane/entx/accessmap"
	"github.com/theopenlane/iam/entfga"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/validator"
)

// AccessGrant holds the schema definition for the AccessGrant entity, a record that a person outside the
// organization may access a set of objects. Approval and a signed agreement are recorded as separate facts,
// the grant gives access only once it is approved and any agreement it requires is signed
type AccessGrant struct {
	SchemaFuncs

	ent.Schema
}

// SchemaAccessGrant is the name of the AccessGrant schema
const SchemaAccessGrant = "access_grant"

// Name returns the name of the AccessGrant schema
func (AccessGrant) Name() string {
	return SchemaAccessGrant
}

// GetType returns the type of the AccessGrant schema
func (AccessGrant) GetType() any {
	return AccessGrant.Type
}

// PluralName returns the plural name of the AccessGrant schema
func (AccessGrant) PluralName() string {
	return pluralize.NewClient().Plural(SchemaAccessGrant)
}

// Fields of the AccessGrant
func (AccessGrant) Fields() []ent.Field {
	return []ent.Field{
		field.String("trust_center_id").
			Comment("ID of the trust center the grant belongs to, a credential issued for the grant only works for this trust center").
			NotEmpty().
			Immutable().
			Optional(),
		field.String("email").
			Comment("email address of the person the grant is for, stored as a bare lower case address").
			NotEmpty().
			Immutable().
			Validate(validator.ValidateNormalizedEmail()).
			Annotations(
				entgql.OrderField("email"),
			),
		field.String("name").
			Comment("name of the person the grant is for").
			Optional(),
		field.String("company_name").
			Comment("company of the person the grant is for").
			Optional().
			Nillable(),
		field.Enum("status").
			Comment("status of the grant, set when the grant is approved, completed by a signed agreement, or revoked").
			GoType(enums.AccessGrantStatus("")).
			Default(enums.AccessGrantStatusPending.String()).
			Annotations(
				entgql.OrderField("status"),
				entgql.Skip(entgql.SkipMutationCreateInput|entgql.SkipMutationUpdateInput),
			),
		field.Enum("scope").
			Comment("whether the grant covers every object included in full access grants or only the objects linked to it").
			GoType(enums.AccessGrantScope("")).
			Default(enums.AccessGrantScopeAll.String()),
		field.Enum("approval_method").
			Comment("how the grant was approved").
			GoType(enums.AccessGrantApprovalMethod("")).
			Optional().
			Nillable().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			),
		field.Time("granted_at").
			Comment("when the grant was approved").
			Optional().
			Nillable().
			Annotations(
				entgql.OrderField("granted_at"),
				entgql.Skip(entgql.SkipMutationCreateInput|entgql.SkipMutationUpdateInput),
			),
		field.String("granted_by_user_id").
			Comment("ID of the user who approved the grant, empty when it was approved automatically").
			Optional().
			Nillable().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			),
		field.Bool("agreement_required").
			Comment("whether the person must sign an agreement before the grant gives access").
			Default(false).
			Immutable(),
		field.Time("agreement_signed_at").
			Comment("when the person signed the agreement the grant requires").
			Optional().
			Nillable().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			),
		field.Time("revoked_at").
			Comment("when the grant was revoked").
			Optional().
			Nillable().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			),
		field.String("revoked_by_user_id").
			Comment("ID of the user who revoked the grant").
			Optional().
			Nillable().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			),
		field.Time("expires_at").
			Comment("when the grant stops giving access, empty for no expiry").
			Optional().
			Nillable().
			Annotations(
				entgql.OrderField("expires_at"),
			),
	}
}

// Mixin of the AccessGrant
func (a AccessGrant) Mixin() []ent.Mixin {
	return mixinConfig{
		excludeTags: true,
		additionalMixins: []ent.Mixin{
			newObjectOwnedMixin[generated.AccessGrant](a,
				withParents(TrustCenter{}),
				withOrganizationOwner(),
			),
		},
	}.getMixins(a)
}

// Edges of the AccessGrant
func (a AccessGrant) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: a,
			edgeSchema: TrustCenter{},
			field:      "trust_center_id",
			immutable:  true,
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: a,
			edgeSchema: TrustCenterDoc{},
			comment:    "the documents the grant covers when its scope is selected",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(TrustCenterDoc{}.Name()),
			},
		}),
		edge.To("granted_by_user", User.Type).
			Field("granted_by_user_id").
			Unique().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			),
		edge.To("revoked_by_user", User.Type).
			Field("revoked_by_user_id").
			Unique().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			),
	}
}

// Hooks of the AccessGrant
func (AccessGrant) Hooks() []ent.Hook {
	return []ent.Hook{
		hooks.HookAccessGrant(),
	}
}

// Annotations of the AccessGrant
func (AccessGrant) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entfga.SelfAccessChecks(),
	}
}

// Policy of the AccessGrant
func (AccessGrant) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithMutationRules(
			rule.AllowIfTrustCenterEditor(),
			policy.CheckCreateAccess(),
			entfga.CheckEditAndDeleteAccess[*generated.AccessGrantMutation](),
		),
	)
}

// Indexes of the AccessGrant
func (AccessGrant) Indexes() []ent.Index {
	return []ent.Index{
		// one grant for a person on a trust center, its documents are changed instead of adding a second grant
		// the email validator only accepts one form of an address, so the index cannot be passed with another casing
		index.Fields("trust_center_id", "email").
			Unique().
			Annotations(entsql.IndexWhere("deleted_at is NULL")),
	}
}

// Modules of the AccessGrant
func (AccessGrant) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogAnyModule,
	}
}
