package schema

import (
	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/gertd/go-pluralize"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/entx/history"

	"github.com/theopenlane/core/v2/internal/ent/generated/privacy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/validator"
)

// OauthVisitor holds the schema definition for an application connected by a trust center visitor
// a visitor is only a verified email address, never an Openlane user or a member of an organization
type OauthVisitor struct {
	SchemaFuncs

	ent.Schema
}

// SchemaOauthVisitor is the name of the OauthVisitor schema
const SchemaOauthVisitor = "oauth_visitor"

// Name returns the name of the OauthVisitor schema
func (OauthVisitor) Name() string {
	return SchemaOauthVisitor
}

// GetType returns the type of the OauthVisitor schema
func (OauthVisitor) GetType() any {
	return OauthVisitor.Type
}

// PluralName returns the plural name of the OauthVisitor schema
func (OauthVisitor) PluralName() string {
	return pluralize.NewClient().Plural(SchemaOauthVisitor)
}

// Fields of the OauthVisitor
func (OauthVisitor) Fields() []ent.Field {
	return []ent.Field{
		field.String("email").
			Comment("the email address the visitor proved control of, stored as a bare lower case address").
			NotEmpty().
			Immutable().
			Validate(validator.ValidateNormalizedEmail()),
		field.String("client_id").
			Comment("the OAuth client_id of the connected application, the URL of its client metadata document").
			NotEmpty().
			Immutable(),
		field.String("client_name").
			Comment("the application's display name from its client metadata document").
			NotEmpty(),
		field.Time("revoked_at").
			Comment("when the connection was revoked").
			Optional().
			Nillable(),
	}
}

// Edges of the OauthVisitor
func (v OauthVisitor) Edges() []ent.Edge {
	return []ent.Edge{
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    v,
			edgeSchema:    OauthToken{},
			cascadeDelete: "OauthVisitor",
			comment:       "authorization codes, access tokens, and refresh tokens issued under this connection",
			annotations: []schema.Annotation{
				entgql.Skip(entgql.SkipAll),
			},
		}),
	}
}

// Indexes of the OauthVisitor
func (OauthVisitor) Indexes() []ent.Index {
	return []ent.Index{
		// one active connection per application for each email address, revoked connections are kept as history
		index.Fields("client_id", "email").
			Unique().
			Annotations(entsql.IndexWhere("revoked_at is NULL")),
	}
}

// Mixin of the OauthVisitor
func (v OauthVisitor) Mixin() []ent.Mixin {
	return mixinConfig{
		excludeSoftDelete:  true,
		excludeTags:        true,
		excludeAnnotations: true,
	}.getMixins(v)
}

// Annotations of the OauthVisitor
func (OauthVisitor) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entgql.Skip(entgql.SkipAll),
		entx.SchemaGenSkip(true),
		entx.QueryGenSkip(true),
		history.Annotations{
			Exclude: true,
		},
	}
}

// Policy of the OauthVisitor
func (OauthVisitor) Policy() ent.Policy {
	// internal operations are allowed by the pre-policy, everything else is denied
	return policy.NewPolicy(
		policy.WithSkipDenyOrganizationRule(),
		policy.WithQueryRules(
			privacy.AlwaysDenyRule(),
		),
		policy.WithMutationRulesBeforeScope(
			privacy.AlwaysDenyRule(),
		),
	)
}
