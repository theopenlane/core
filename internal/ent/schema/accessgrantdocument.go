package schema

import (
	"time"

	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/gertd/go-pluralize"
	"github.com/theopenlane/entx"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
)

// AccessGrantDocument holds the schema definition for the AccessGrantDocument entity
type AccessGrantDocument struct {
	SchemaFuncs

	ent.Schema
}

// SchemaAccessGrantDocument is the name of the AccessGrantDocument schema
const SchemaAccessGrantDocument = "access_grant_document"

// Name returns the name of the AccessGrantDocument schema
func (AccessGrantDocument) Name() string {
	return SchemaAccessGrantDocument
}

// GetType returns the type of the AccessGrantDocument schema
func (AccessGrantDocument) GetType() any {
	return AccessGrantDocument.Type
}

// PluralName returns the plural name of the AccessGrantDocument schema
func (AccessGrantDocument) PluralName() string {
	return pluralize.NewClient().Plural(SchemaAccessGrantDocument)
}

// Fields of the AccessGrantDocument
func (AccessGrantDocument) Fields() []ent.Field {
	return []ent.Field{
		field.String("access_grant_id").
			Comment("the access grant that names the document").
			Immutable(),
		field.String("trust_center_doc_id").
			Comment("the document the access grant names").
			Immutable(),
		field.Enum("status").
			Comment("whether the access grant gives access to the document").
			GoType(enums.AccessGrantStatus("")).
			Default(enums.AccessGrantStatusPending.String()),
		field.Time("requested_at").
			Comment("when the document was added to the access grant").
			Default(time.Now).
			Immutable(),
		field.Time("approved_at").
			Comment("when the document was approved for the access grant, which can be before it gives access").
			Optional().
			Nillable(),
		field.Enum("approval_method").
			Comment("how the document was approved for the access grant").
			GoType(enums.AccessGrantApprovalMethod("")).
			Optional().
			Nillable(),
		field.String("granted_by_user_id").
			Comment("the user who approved the document for the access grant, empty when it was approved automatically").
			Optional().
			Nillable(),
		field.String("access_rule_id").
			Comment("the access rule that approved the document for the access grant, empty when a user or the document's own method approved it").
			Optional().
			Nillable(),
		field.Time("granted_at").
			Comment("when the access grant began giving access to the document").
			Optional().
			Nillable().
			Annotations(
				entgql.OrderField("granted_at"),
			),
		field.Time("revoked_at").
			Comment("when access to the document was revoked or declined").
			Optional().
			Nillable(),
		field.String("revoked_by_user_id").
			Comment("the user who revoked or declined access to the document").
			Optional().
			Nillable(),
	}
}

// Edges of the AccessGrantDocument
func (a AccessGrantDocument) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: a,
			edgeSchema: AccessGrant{},
			field:      "access_grant_id",
			required:   true,
			immutable:  true,
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: a,
			edgeSchema: TrustCenterDoc{},
			field:      "trust_center_doc_id",
			required:   true,
			immutable:  true,
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: a,
			edgeSchema: AccessRule{},
			field:      "access_rule_id",
		}),
		edge.To("granted_by_user", User.Type).
			Field("granted_by_user_id").
			Unique(),
		edge.To("revoked_by_user", User.Type).
			Field("revoked_by_user_id").
			Unique(),
	}
}

// Indexes of the AccessGrantDocument
func (AccessGrantDocument) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("access_grant_id", "trust_center_doc_id").
			Unique(),
	}
}

// Mixin of the AccessGrantDocument
func (AccessGrantDocument) Mixin() []ent.Mixin {
	return mixinConfig{excludeTags: true, excludeSoftDelete: true}.getMixins(AccessGrantDocument{})
}

// Hooks of the AccessGrantDocument
func (AccessGrantDocument) Hooks() []ent.Hook {
	return []ent.Hook{
		hooks.HookAccessGrantDocument(),
	}
}

// Annotations of the AccessGrantDocument
func (AccessGrantDocument) Annotations() []schema.Annotation {
	return []schema.Annotation{
		// rows are written with the documents given on the access grant inputs, they have no inputs of their own
		entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
		entx.SchemaGenSkip(true),
		entx.QueryGenSkip(true),
		entx.FGACrudSkip(entx.SkipAll),
	}
}

// Policy of the AccessGrantDocument
func (AccessGrantDocument) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithQueryRules(
			rule.FilterAccessGrantDocuments(),
		),
	)
}

// Modules of the AccessGrantDocument
func (AccessGrantDocument) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogAnyModule,
	}
}
