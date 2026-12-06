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
	"github.com/theopenlane/entx/accessmap"
	"github.com/theopenlane/entx/history"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/utils/keygen"
)

// IntegrationWebhook holds the schema definition for integration webhooks.
type IntegrationWebhook struct {
	SchemaFuncs

	ent.Schema
}

// SchemaIntegrationWebhook is the name of the IntegrationWebhook schema.
const SchemaIntegrationWebhook = "integration_webhook"

// Name returns the name of the IntegrationWebhook schema.
func (IntegrationWebhook) Name() string {
	return SchemaIntegrationWebhook
}

// GetType returns the type of the IntegrationWebhook schema.
func (IntegrationWebhook) GetType() any {
	return IntegrationWebhook.Type
}

// PluralName returns the plural name of the IntegrationWebhook schema.
func (IntegrationWebhook) PluralName() string {
	return pluralize.NewClient().Plural(SchemaIntegrationWebhook)
}

// Fields of the IntegrationWebhook.
func (IntegrationWebhook) Fields() []ent.Field {
	return []ent.Field{
		field.String("integration_id").
			Comment("integration connection this webhook belongs to").
			Optional(),
		field.String("provider").
			Comment("provider identifier for webhook source").
			NotEmpty().
			Annotations(
				entgql.OrderField("provider"),
			),
		field.String("name").
			Comment("display name for the webhook endpoint").
			Optional().
			Annotations(
				entgql.OrderField("name"),
			),
		field.Enum("status").
			Comment("status of the webhook endpoint").
			GoType(enums.IntegrationWebhookStatus("")).
			Default(enums.IntegrationWebhookStatusPending.String()).
			Annotations(
				entgql.OrderField("STATUS"),
			),
		field.String("endpoint_id").
			Comment("stable external identifier for this webhook endpoint; survives integration record replacement").
			Optional().
			Nillable().
			Immutable().
			Annotations(
				entgql.Skip(entgql.SkipMutationUpdateInput),
			),
		field.String("endpoint_url").
			Comment("path used to receive webhook deliveries for this endpoint").
			Optional().
			Nillable().
			Annotations(
				entgql.OrderField("endpoint_url"),
			),
		field.String("secret_token").
			Comment("secret token for webhook signature validation").
			Sensitive().
			Immutable().
			Optional().
			DefaultFunc(func() string {
				return keygen.PrefixedSecret("tola_wsec")
			}).
			Annotations(
				entgql.Skip(entgql.SkipWhereInput, entgql.SkipMutationUpdateInput),
			),
		field.Strings("allowed_events").
			Comment("list of allowed event types for this webhook").
			Optional(),
		field.String("last_delivery_id").
			Comment("identifier of the last delivery attempt").
			Optional().
			Annotations(
				entgql.Skip(entgql.SkipMutationUpdateInput),
			),
		field.Time("last_delivery_at").
			Comment("timestamp of the last delivery attempt").
			Optional().
			Nillable().
			Annotations(
				entgql.OrderField("last_delivery_at"),
				entgql.Skip(entgql.SkipMutationUpdateInput),
			),
		field.String("last_delivery_status").
			Comment("status of the last delivery attempt").
			Optional().
			Annotations(
				entgql.Skip(entgql.SkipMutationUpdateInput),
			),
		field.Text("last_delivery_error").
			Comment("error details from the last delivery attempt").
			Optional().
			Annotations(
				entgql.Skip(entgql.SkipMutationUpdateInput),
			),
		field.String("external_event_id").
			Comment("upstream event identifier for idempotency").
			Optional().
			Nillable().
			Immutable().
			Annotations(
				entgql.OrderField("external_event_id"),
				entgql.Skip(entgql.SkipMutationUpdateInput),
			),
		field.JSON("metadata", map[string]any{}).
			Comment("additional webhook metadata").
			Optional().
			Annotations(
				entgql.Skip(entgql.SkipWhereInput),
			),
	}
}

// Indexes of the IntegrationWebhook.
func (IntegrationWebhook) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("integration_id", "name", "external_event_id").
			Unique().
			Annotations(entsql.IndexWhere("deleted_at is NULL AND external_event_id IS NOT NULL")),
		index.Fields("endpoint_id").
			Unique().
			Annotations(entsql.IndexWhere("deleted_at is NULL AND endpoint_id IS NOT NULL")),
	}
}

// Edges of the IntegrationWebhook.
func (w IntegrationWebhook) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: w,
			edgeSchema: Integration{},
			field:      "integration_id",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Organization{}.Name()),
			},
		}),
	}
}

// Mixin of the IntegrationWebhook.
func (w IntegrationWebhook) Mixin() []ent.Mixin {
	return mixinConfig{
		excludeTags:        true,
		excludeAnnotations: true,
		additionalMixins: []ent.Mixin{
			newObjectOwnedMixin[generated.IntegrationWebhook](w,
				withOrganizationOwnerServiceOnly(),
				withSkipForSystemAdmin(),
			),
		},
	}.getMixins(w)
}

// Modules of the IntegrationWebhook.
func (IntegrationWebhook) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogAnyModule,
	}
}

// Policy of the IntegrationWebhook.
func (IntegrationWebhook) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithDenyAppMutations(),
		policy.WithQueryRules(
			policy.CheckOrgRelationAccess(rule.CanManageIntegrationsRelation),
		),
		policy.WithMutationRules(
			rule.AllowMutationIfSystemAdmin(),
			policy.CheckOrgWriteAccess(),
		),
	)
}

// Annotations of the IntegrationWebhook.
func (w IntegrationWebhook) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entgql.Skip(entgql.SkipAll),
		entx.SchemaGenSkip(true),
		entx.QueryGenSkip(true),
		history.Annotations{
			Exclude: true,
		},
	}
}
