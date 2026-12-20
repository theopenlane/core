package schema

import (
	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/gertd/go-pluralize"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
)

// AccessRule holds the schema definition for the AccessRule entity
type AccessRule struct {
	SchemaFuncs

	ent.Schema
}

// SchemaAccessRule is the name of the AccessRule schema
const SchemaAccessRule = "access_rule"

// Name returns the name of the AccessRule schema
func (AccessRule) Name() string {
	return SchemaAccessRule
}

// GetType returns the type of the AccessRule schema
func (AccessRule) GetType() any {
	return AccessRule.Type
}

// PluralName returns the plural name of the AccessRule schema
func (AccessRule) PluralName() string {
	return pluralize.NewClient().Plural(SchemaAccessRule)
}

// Fields of the AccessRule
func (AccessRule) Fields() []ent.Field {
	return []ent.Field{
		field.String("name").
			Comment("name of the rule").
			NotEmpty().
			Annotations(
				entgql.OrderField("name"),
			),
		field.String("trust_center_id").
			Comment("trust center the rule applies to, empty for every one in the organization").
			Immutable().
			Optional(),
		field.JSON("email_domains", []string{}).
			Comment("email domains the rule matches, a leading dot matches every domain ending in it").
			Optional(),
		field.Bool("federal_domains").
			Comment("whether the rule matches every domain registered to a federal agency").
			Default(false),
		field.Enum("approval_method").
			Comment("whether a user approves a matching request or it is approved automatically, overrides the method of the document").
			GoType(enums.AccessGrantApprovalMethod("")).
			Default(enums.AccessGrantApprovalMethodManual.String()).
			Annotations(
				entgql.OrderField("approval_method"),
			),
		field.Bool("agreement_waived").
			Comment("whether a matching request gets access without signing the agreement a document requires").
			Default(false),
		field.Enum("scope").
			Comment("whether the rule covers every document or only the documents linked to it").
			GoType(enums.AccessGrantScope("")).
			Default(enums.AccessGrantScopeAll.String()),
		field.Bool("enabled").
			Comment("whether the rule is applied").
			Default(true).
			Annotations(
				entgql.OrderField("enabled"),
			),
	}
}

// Mixin of the AccessRule
func (a AccessRule) Mixin() []ent.Mixin {
	return mixinConfig{
		excludeTags: true,
		additionalMixins: []ent.Mixin{
			newOrgOwnedMixin(a),
		},
	}.getMixins(a)
}

// Edges of the AccessRule
func (a AccessRule) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: a,
			edgeSchema: TrustCenter{},
			field:      "trust_center_id",
			immutable:  true,
			comment:    "trust center the rule applies to",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: a,
			edgeSchema: TrustCenterDoc{},
			comment:    "the documents the rule covers when its scope is selected",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: a,
			edgeSchema: AccessGrant{},
			comment:    "the access grants the rule approved",
			annotations: []schema.Annotation{
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: a,
			edgeSchema: AccessGrantDocument{},
			comment:    "the documents of access grants the rule approved",
			annotations: []schema.Annotation{
				entgql.Skip(entgql.SkipAll),
			},
		}),
	}
}

// Indexes of the AccessRule
func (AccessRule) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("trust_center_id", "enabled"),
	}
}

// Policy of the AccessRule
func (AccessRule) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithQueryRules(
			policy.CheckOrgRelationAccess(rule.CanViewAccessRuleRelation),
		),
		policy.WithMutationRules(
			policy.CheckOrgRelationAccess(rule.CanEditAccessRuleRelation),
		),
	)
}

// Modules of the AccessRule
func (AccessRule) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogAnyModule,
	}
}
