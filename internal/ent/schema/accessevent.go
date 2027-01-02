package schema

import (
	"time"

	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/gertd/go-pluralize"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/entx/history"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
)

// AccessEvent holds the schema definition for the AccessEvent entity
type AccessEvent struct {
	SchemaFuncs

	ent.Schema
}

// SchemaAccessEvent is the name of the AccessEvent schema
const SchemaAccessEvent = "access_event"

// Name returns the name of the AccessEvent schema
func (AccessEvent) Name() string {
	return SchemaAccessEvent
}

// GetType returns the type of the AccessEvent schema
func (AccessEvent) GetType() any {
	return AccessEvent.Type
}

// PluralName returns the plural name of the AccessEvent schema
func (AccessEvent) PluralName() string {
	return pluralize.NewClient().Plural(SchemaAccessEvent)
}

// Fields of the AccessEvent
func (AccessEvent) Fields() []ent.Field {
	return []ent.Field{
		field.String("event_id").
			Comment("identifier assigned where the access was served").
			Immutable().
			Optional(),
		field.Time("occurred_at").
			Comment("when the access was served").
			Immutable().
			Default(time.Now).
			Annotations(
				entgql.OrderField("occurred_at"),
			),
		field.Enum("action").
			Comment("action taken").
			GoType(enums.AccessEventAction("")).
			Immutable().
			Annotations(
				entgql.OrderField("action"),
			),
		field.String("trust_center_id").
			Comment("trust center served from").
			Immutable().
			Optional(),
		field.String("access_grant_id").
			Comment("access grant served under").
			Immutable().
			Optional(),
		field.String("token_id").
			Comment("id of the credential presented").
			Immutable().
			Optional(),
		field.String("resource_type").
			Comment("type of content served").
			Immutable().
			Optional().
			Annotations(
				entgql.OrderField("resource_type"),
			),
		field.String("resource_id").
			Comment("id of content served").
			Immutable().
			Optional(),
		field.String("resource_path").
			Comment("request path").
			Immutable().
			Optional(),
		field.String("file_id").
			Comment("file downloaded").
			Immutable().
			Optional(),
		field.String("subject_id").
			Comment("caller id").
			Immutable().
			Optional(),
		field.String("subject_name").
			Comment("caller name").
			Immutable().
			Optional(),
		field.String("subject_email").
			Comment("caller email").
			Immutable().
			Optional().
			Annotations(
				entgql.OrderField("subject_email"),
			),
		field.String("host").
			Comment("host the request arrived on").
			Immutable().
			Optional(),
		field.String("ip_address").
			Comment("client address").
			Immutable().
			Optional(),
		field.String("user_agent").
			Comment("client user agent").
			Immutable().
			Optional(),
	}
}

// Mixin of the AccessEvent
func (a AccessEvent) Mixin() []ent.Mixin {
	return mixinConfig{
		excludeTags:       true,
		excludeSoftDelete: true,
		additionalMixins: []ent.Mixin{
			newProvenanceMixin(a, withoutExternalID()),
			newOrgOwnedMixin(a),
		},
	}.getMixins(a)
}

// Edges of the AccessEvent
func (a AccessEvent) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: a,
			edgeSchema: TrustCenter{},
			field:      "trust_center_id",
			immutable:  true,
			comment:    "trust center served from",
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: a,
			edgeSchema: AccessGrant{},
			field:      "access_grant_id",
			immutable:  true,
			comment:    "access grant served under",
		}),
	}
}

// Indexes of the AccessEvent
func (AccessEvent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("trust_center_id", "occurred_at"),
		index.Fields("access_grant_id", "occurred_at"),
		index.Fields("event_id").
			Unique(),
	}
}

// Policy of the AccessEvent
func (AccessEvent) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithQueryRules(
			policy.CheckOrgRelationAccess(rule.CanViewAccessEventRelation),
		),
		policy.WithMutationRules(
			rule.AllowMutationIfSystemAdmin(),
		),
	)
}

// Annotations of the AccessEvent
func (AccessEvent) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entgql.QueryField(),
		entgql.RelayConnection(),
		entx.SchemaGenSkip(true),
		entx.QueryGenSkip(true),
		entx.FGACrudSkip(entx.SkipCreate | entx.SkipUpdate | entx.SkipDelete),
		entx.NewExportable(),
		entx.IntegrationMappingSchema().StockPersist().LookupAlternative("event_id"),
		history.Annotations{
			Exclude: true,
		},
	}
}

// Modules of the AccessEvent
func (AccessEvent) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogAnyModule,
	}
}
