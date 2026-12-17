package schema

import (
	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/gertd/go-pluralize"
	"github.com/theopenlane/iam/entfga"

	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/interceptors"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/validator"
)

// Enrichment holds enriched data from external sources about a target entity
type Enrichment struct {
	SchemaFuncs

	ent.Schema
}

// SchemaEnrichment is the name of the Enrichment schema
const SchemaEnrichment = "enrichment"

// Name returns the name of the Enrichment schema
func (Enrichment) Name() string {
	return SchemaEnrichment
}

// GetType returns the type of the Enrichment schema
func (Enrichment) GetType() any {
	return Enrichment.Type
}

// PluralName returns the plural name of the Enrichment schema
func (Enrichment) PluralName() string {
	return pluralize.NewClient().Plural(SchemaEnrichment)
}

// Fields of the Enrichment
func (Enrichment) Fields() []ent.Field {
	return []ent.Field{
		field.String("source").
			Comment("origin of the data").
			NotEmpty().
			Annotations(
				entgql.OrderField("source"),
			),
		field.String("source_url").
			Comment("URL the data was read from").
			MaxLen(urlMaxLen).
			Validate(validator.ValidateURL()).
			Optional(),
		field.Time("observed_at").
			Comment("when the data was last read").
			GoType(models.DateTime{}).
			Optional().
			Nillable().
			Annotations(
				entgql.OrderField("observed_at"),
			),
		field.String("entity_id").
			Comment("entity described").
			Optional(),
		field.String("trust_center_id").
			Comment("trust center published on").
			Optional(),
		field.JSON("company", models.EnrichmentCompany{}).
			Comment("company profile").
			Optional(),
		field.JSON("contract", models.EnrichmentContract{}).
			Comment("contract terms").
			Optional(),
		field.JSON("security", models.EnrichmentSecurity{}).
			Comment("sign-in security").
			Optional(),
		field.JSON("contacts", []models.EnrichmentContact{}).
			Comment("points of contact").
			Optional(),
		field.JSON("products", []models.EnrichmentProduct{}).
			Comment("products offered").
			Optional(),
		field.JSON("compliance", []models.EnrichmentCompliance{}).
			Comment("compliance program standing").
			Optional(),
		field.JSON("documents", []models.EnrichmentDocument{}).
			Comment("published documents").
			Optional(),
		field.JSON("links", []models.EnrichmentLink{}).
			Comment("published links").
			Optional(),
		field.JSON("dependencies", []models.EnrichmentDependency{}).
			Comment("third party dependencies").
			Optional(),
	}
}

// Mixin of the Enrichment
func (e Enrichment) Mixin() []ent.Mixin {
	return mixinConfig{
		additionalMixins: []ent.Mixin{
			newObjectOwnedMixin[Enrichment](e,
				withParents(Entity{}, TrustCenter{}),
				withOrganizationOwner(),
				withAnonymousTrustCenterAccess(),
			),
		},
	}.getMixins(e)
}

// Edges of the Enrichment
func (e Enrichment) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: e,
			edgeSchema: Entity{},
			field:      "entity_id",
			comment:    "entity described",
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: e,
			edgeSchema: TrustCenter{},
			field:      "trust_center_id",
			comment:    "trust center published on",
		}),
	}
}

// Interceptors of the Enrichment
func (Enrichment) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		interceptors.AnonInterceptorTrustCenterChild(),
	}
}

// Policy of the Enrichment
func (Enrichment) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithOnMutationRules(ent.OpCreate,
			policy.CheckCreateAccess(),
		),
		policy.WithMutationRules(
			policy.CanCreateObjectsUnderParents([]string{
				Entity{}.Name(),
				TrustCenter{}.Name(),
			}),
			policy.CheckOrgWriteAccess(),
		),
	)
}

// Annotations of the Enrichment
func (Enrichment) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entfga.SelfAccessChecks(),
	}
}

// Modules of the Enrichment
func (Enrichment) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogEntityManagementModule,
		models.CatalogTrustCenterModule,
	}
}
