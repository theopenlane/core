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

	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/interceptors"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/validator"
	"github.com/theopenlane/core/v2/internal/graphapi/directives"
)

const (
	trustCenterNameMaxLen        = 160
	trustCenterDescriptionMaxLen = 1024
)

// TrustCenter holds the schema definition for the TrustCenter entity
type TrustCenter struct {
	SchemaFuncs

	ent.Schema
}

// SchemaTrustCenter is the name of the TrustCenter schema.
const SchemaTrustCenter = "trust_center"

// Name returns the name of the TrustCenter schema.
func (TrustCenter) Name() string {
	return SchemaTrustCenter
}

// GetType returns the type of the TrustCenter schema.
func (TrustCenter) GetType() any {
	return TrustCenter.Type
}

// PluralName returns the plural name of the TrustCenter schema.
func (TrustCenter) PluralName() string {
	return pluralize.NewClient().Plural(SchemaTrustCenter)
}

// Fields of the TrustCenter
func (TrustCenter) Fields() []ent.Field {
	return []ent.Field{
		field.String("slug").
			Comment("Slug for the trust center").
			MaxLen(trustCenterNameMaxLen).
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			).
			Optional(),
		field.String("custom_domain_id").
			Comment("custom domain id for the trust center").
			Nillable().
			Optional(),
		field.String("preview_domain_id").
			Comment("preview domain id for the trust center").
			Optional(),
		field.String("pirsch_domain_id").
			Comment("Pirsch domain ID").
			Annotations(
				directives.ReadOnlyDirectiveAnnotation,
			).
			Optional(),
		field.String("pirsch_identification_code").
			Comment("Pirsch ID code").
			Annotations(
				directives.ReadOnlyDirectiveAnnotation,
			).
			Optional(),
		field.String("pirsch_access_link").
			Comment("Pirsch access link").
			Annotations(
				directives.ReadOnlyDirectiveAnnotation,
			).
			Validate(validator.ValidateURL()).
			Optional(),
		field.Enum("preview_status").
			GoType(enums.TrustCenterPreviewStatus("")).
			Default(enums.TrustCenterPreviewStatusNone.String()).
			Optional().
			Comment("preview status of the trust center"),
		field.String("subprocessor_url").
			Comment("External URL for the trust center subprocessors").
			Validate(validator.ValidateURL()).
			Optional(),
	}
}

// Mixin of the TrustCenter
func (t TrustCenter) Mixin() []ent.Mixin {
	return mixinConfig{
		additionalMixins: []ent.Mixin{
			newOrgOwnedMixin(t,
				withAnonymousTrustCenterScope(interceptors.AnonScopeTrustCenter),
				withSkipForSystemAdmin(),
			),
			// allow for group group permissions to be assigned to trust centers, to give users full edit access
			// to trust center objects and their children
			newGroupPermissionsMixin(withSkipViewPermissions()),
		},
	}.getMixins(t)
}

// Edges of the TrustCenter
func (t TrustCenter) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeTo(&edgeDefinition{
			fromSchema:    t,
			edgeSchema:    CustomDomain{},
			field:         "custom_domain_id",
			required:      false,
			immutable:     false,
			cascadeDelete: "TrustCenterID",
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema:    t,
			t:             CustomDomain.Type,
			name:          "preview_domain",
			field:         "preview_domain_id",
			cascadeDelete: "TrustCenterID",
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			name:       "setting",
			t:          TrustCenterSetting.Type,
			annotations: []schema.Annotation{
				accessmap.EdgeNoAuthCheck(),
				// settings are created by the trust center hook, never attached by id
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			},
			cascadeDelete: "TrustCenterID",
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			name:       "preview_setting",
			t:          TrustCenterSetting.Type,
			annotations: []schema.Annotation{
				accessmap.EdgeNoAuthCheck(),
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			},
			cascadeDelete: "TrustCenterID",
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			name:       "watermark_config",
			t:          TrustCenterWatermarkConfig.Type,
			annotations: []schema.Annotation{
				entx.CascadeAnnotationField("TrustCenter"),
			},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: t,
			name:       "subprocessors",
			edgeSchema: TrustCenterSubprocessor{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Organization{}.Name()),
			},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			name:          "documents",
			edgeSchema:    TrustCenterDoc{},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			name:          "compliance",
			edgeSchema:    TrustCenterCompliance{},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			name:          "templates",
			edgeSchema:    Template{},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			name:          "posts",
			t:             Note.Type,
			comment:       "posts for the trust center feed",
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			name:          "entities",
			edgeSchema:    TrustCenterEntity{},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			name:          "nda_requests",
			edgeSchema:    TrustCenterNDARequest{},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			edgeSchema:    AccessGrant{},
			cascadeDelete: "TrustCenter",
			// a grant belongs to one trust center for its lifetime and its tuples are synced by its own hook
			annotations: []schema.Annotation{
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			name:          "faqs",
			edgeSchema:    TrustCenterFAQ{},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			name:          "subscribers",
			edgeSchema:    Subscriber{},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			name:          "email_templates",
			edgeSchema:    EmailTemplate{},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			name:          "campaigns",
			edgeSchema:    Campaign{},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    t,
			edgeSchema:    Enrichment{},
			comment:       "published enrichments",
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: t,
			edgeSchema: OauthGrant{},
			comment:    "access grants",
			annotations: []schema.Annotation{
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			},
			cascadeDelete: "TrustCenter",
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: t,
			edgeSchema: AccessEvent{},
			comment:    "access events",
			annotations: []schema.Annotation{
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			},
		}),
	}
}

// Hooks of the TrustCenter
func (TrustCenter) Hooks() []ent.Hook {
	return []ent.Hook{
		hooks.HookTrustCenter(),
		hook.On(
			hooks.OrgOwnedTuplesHook(),
			ent.OpCreate,
		),
		hooks.HookTrustCenterUpdate(),
		hooks.HookTrustCenterDelete(),
	}
}

// Policy of the TrustCenter
func (t TrustCenter) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithDenyAppMutations(),
		policy.WithQueryRules(
			rule.AllowQueryIfSystemAdmin(),
		),
		policy.WithMutationRules(
			policy.CheckOrgWriteAccess(),
			rule.AllowIfTrustCenterEditor(),
		),
	)
}

// Indexes of the TrustCenter
func (TrustCenter) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("slug").
			Unique().Annotations(entsql.IndexWhere("deleted_at is NULL")),
	}
}

func (TrustCenter) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogTrustCenterModule,
	}
}

// Annotations of the TrustCenter
func (t TrustCenter) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entfga.SelfAccessChecks(),
		entx.FGACrudSkip(entx.SkipDelete | entx.SkipCreate),
		entx.ConsoleRoute(
			entx.WithConsoleBase("trust-center")),
	}
}

// Interceptors of the TrustCenter
func (t TrustCenter) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		interceptors.InterceptorTrustCenter(),
	}
}
