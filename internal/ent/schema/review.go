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
	"github.com/theopenlane/iam/entfga"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/interceptors"
	"github.com/theopenlane/core/v2/internal/ent/mixin"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
)

// Review defines the review schema.
type Review struct {
	SchemaFuncs

	ent.Schema
}

// SchemaReview is the name of the review schema.
const SchemaReview = "review"

// Name returns the name of the review schema.
func (Review) Name() string {
	return SchemaReview
}

// GetType returns the type of the review schema.
func (Review) GetType() any {
	return Review.Type
}

// PluralName returns the plural name of the review schema.
func (Review) PluralName() string {
	return pluralize.NewClient().Plural(SchemaReview)
}

// Fields returns review fields.
func (Review) Fields() []ent.Field {
	return []ent.Field{
		field.String("external_owner_id").
			Comment("external identifier from the integration source for the review").
			Optional().
			Annotations(
				entx.FieldSearchable(),
				entgql.OrderField("external_owner_id"),
			),
		field.String("title").
			Comment("title of the review").
			NotEmpty().
			Annotations(
				entx.FieldSearchable(),
				entgql.OrderField("title"),
			),
		field.String("state").
			Comment("state of the review").
			Optional().
			Annotations(
				entgql.OrderField("state"),
				entgql.Directives(entgql.Deprecated("use review_state_name instead")),
			),
		field.Enum("status").
			GoType(enums.ReviewStatus("")).
			Default(enums.ReviewStatusOpen.String()).
			Comment("status of the review").
			Optional(),
		field.String("category").
			Comment("category for the review record").
			Optional().
			Annotations(
				entgql.Directives(entgql.Deprecated("use review_kind_name instead")),
			),
		field.String("classification").
			Comment("classification or sensitivity of the review record").
			Optional().
			Annotations(
				entgql.Directives(entgql.Deprecated("use review_classification_name instead")),
			),
		field.Text("summary").
			Comment("summary text for the review").
			Optional(),
		field.Text("details").
			Comment("detailed notes captured during the review").
			Optional(),
		field.String("reporter").
			Comment("person or system that created the review").
			Optional().
			Annotations(
				entgql.Directives(entgql.Deprecated("use created_by or responsibility fields instead")),
			),
		field.Bool("approved").
			Comment("true when the review has been approved").
			Default(false).
			Optional(),
		field.Time("reviewed_at").
			Comment("timestamp when the review was completed").
			GoType(models.DateTime{}).
			Optional().
			Nillable(),
		field.Time("reported_at").
			Comment("timestamp when the review was reported or opened").
			GoType(models.DateTime{}).
			Optional().
			Nillable(),
		field.Time("approved_at").
			Comment("timestamp when the review was approved").
			GoType(models.DateTime{}).
			Optional().
			Nillable(),
		field.String("reviewer_id").
			Comment("identifier for the user primarily responsible for the review").
			Optional().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
				entgql.Directives(entgql.Deprecated("use reviewed_by_user_id instead")),
			),
		field.String("source").
			Comment("system that produced the review record").
			Optional(),
		field.String("external_uri").
			Comment("link to the review in the source system").
			Optional(),
		field.JSON("metadata", map[string]any{}).
			Comment("raw metadata payload for the review from the source system").
			Optional(),
		field.JSON("raw_payload", map[string]any{}).
			Comment("raw payload received from the integration for auditing and troubleshooting").
			Optional(),
	}
}

// Edges of the Review
func (r Review) Edges() []ent.Edge {
	return []ent.Edge{
		edgeFromWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: Integration{},
			comment:    "integration that produced the review",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Organization{}.Name()),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: Finding{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Finding{}.Name()),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: Vulnerability{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Vulnerability{}.Name()),
			},
		}),
		defaultEdgeToWithPagination(r, ActionPlan{}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: Remediation{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Remediation{}.Name()),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: Control{},
			annotations: []schema.Annotation{
				entx.CSVRef().FromColumn("ControlRefCodes").MatchOn("ref_code"),
				accessmap.EdgeViewCheck(Control{}.Name()),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: Subcontrol{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Subcontrol{}.Name()),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: Risk{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Risk{}.Name()),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: Program{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Program{}.Name()),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: Asset{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Asset{}.Name()),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: Entity{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Entity{}.Name()),
			},
		}),
		defaultEdgeToWithPagination(r, Task{}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: r,
			name:       "reviewer",
			t:          User.Type,
			field:      "reviewer_id",
			comment:    "primary reviewer responsible for the record",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(User{}.Name()),
				entgql.Directives(entgql.Deprecated("use reviewed_by_user instead")),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			name:       "comments",
			t:          Note.Type,
			comment:    "discussion threads captured during the review",
			annotations: []schema.Annotation{
				accessmap.EdgeAuthCheck(Note{}.Name()),
				entx.CSVRef().FromColumn("Comment").CreateChild("text"),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: r,
			edgeSchema: File{},
			comment:    "supporting files or evidence for the review",
		}),
		defaultEdgeFromWithPagination(r, Platform{}),
		defaultEdgeFromWithPagination(r, SystemDetail{}),
		defaultEdgeToWithPagination(r, InternalPolicy{}),
	}
}

// Mixin of the Review
func (r Review) Mixin() []ent.Mixin {
	return mixinConfig{
		// prefix: "RVW",
		additionalMixins: []ent.Mixin{
			newProvenanceMixin(r, withSearchableExternalID(), withoutExternalIDIndex(), withoutExternalIDLookupKey()),
			newObjectOwnedMixin[generated.Review](r,
				withParents(
					Program{},
					Control{},
					Subcontrol{},
					Risk{},
					ActionPlan{},
					Finding{},
					Vulnerability{},
					Asset{},
					Entity{},
					Task{},
					Platform{},
					SystemDetail{},
				),
				withOrganizationOwner(),
				withSkipForSystemAdmin(),
				withSkipFilterInterceptor(interceptors.SkipAllQuery|interceptors.SkipIDsQuery),
			),
			newGroupPermissionsMixin(withSkipViewPermissions(), withGroupPermissionsInterceptor()),
			newResponsibilityMixin(r, withInternalOwner(), withDelegate(), withReviewedBy()),
			mixin.NewSystemOwnedMixin(mixin.SkipTupleCreation()),
			newCustomEnumMixin(r, withGroupByEnum()),
			newCustomEnumMixin(r, withEnumFieldName("classification"), withGroupByEnum()),
			newCustomEnumMixin(r, withEnumFieldName("state")),
			newCustomEnumMixin(r, withEnumFieldName("environment"), withGlobalEnum()),
			newCustomEnumMixin(r, withEnumFieldName("scope"), withGlobalEnum()),
		},
	}.getMixins(r)
}

// Indexes of the Review
func (Review) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields(externalIDFieldName, "external_owner_id", ownerFieldName).
			Unique().
			Annotations(
				entsql.IndexWhere("deleted_at is NULL"),
			),
		// null owners are distinct in the composite index so enforce uniqueness without one
		index.Fields(externalIDFieldName, ownerFieldName).
			Unique().
			Annotations(
				entsql.IndexWhere("deleted_at is NULL AND external_owner_id is NULL"),
			),
	}
}

func (Review) Hooks() []ent.Hook {
	return []ent.Hook{
		hooks.HookFiles("reviewFiles"),
		hooks.HookReviews(),
	}
}

// Annotations of the Review
func (Review) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entx.FileCategory(SchemaReview),
		entfga.SelfAccessChecks(),
		entx.NewExportable(),
		entx.IntegrationMappingSchema().
			StockPersist().
			LookupAlternative(externalIDFieldName, "external_owner_id").
			LookupAlternative(externalIDFieldName),
	}
}

// Policy of the Review
func (r Review) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithMutationRules(
			policy.CheckCreateAccess(),
			rule.CheckIfCommentOnly(),
			policy.CheckOrgWriteAccess(),
			entfga.CheckEditAccess[*generated.ReviewMutation](),
		),
	)
}

func (Review) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogComplianceModule,
		models.CatalogVulnerabilityManagementModule,
	}
}
