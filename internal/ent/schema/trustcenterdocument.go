package schema

import (
	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"github.com/gertd/go-pluralize"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/entx/accessmap"
	"github.com/theopenlane/iam/entfga"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/interceptors"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
)

// TrustCenterDoc holds the schema definition for the TrustCenterDoc entity
type TrustCenterDoc struct {
	SchemaFuncs

	ent.Schema
}

// SchemaTrustCenterDoc is the name of the TrustCenterDoc schema.
const SchemaTrustCenterDoc = "trust_center_doc"

// Name returns the name of the TrustCenterDoc schema.
func (TrustCenterDoc) Name() string {
	return SchemaTrustCenterDoc
}

// GetType returns the type of the TrustCenterDoc schema.
func (TrustCenterDoc) GetType() any {
	return TrustCenterDoc.Type
}

// PluralName returns the plural name of the TrustCenterDoc schema.
func (TrustCenterDoc) PluralName() string {
	return pluralize.NewClient().Plural(SchemaTrustCenterDoc)
}

// Fields of the TrustCenterDoc
func (TrustCenterDoc) Fields() []ent.Field {
	return []ent.Field{
		field.String("trust_center_id").
			Comment("ID of the trust center").
			NotEmpty().
			Immutable().
			Optional(),
		field.String("title").
			Comment("title of the document").
			NotEmpty(),
		field.String("file_id").
			Comment("ID of the file containing the document").
			Annotations(
				// this field is not exposed to the graphql schema, it is set by the file upload handler
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			).
			Optional().
			Nillable(),
		field.String("original_file_id").
			Comment("ID of the file containing the document, before any watermarking").
			Annotations(
				// this field is not exposed to the graphql schema, it is set by the file upload handler
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			).
			Optional().
			Nillable(),
		field.Bool("watermarking_enabled").
			Optional().
			Comment("whether watermarking is enabled for the document, this will only take effect if there is a global watermarking config for the trust center"),
		field.Enum("watermark_status").
			GoType(enums.WatermarkStatus("")).
			Default(enums.WatermarkStatusPending.String()).
			Optional().
			Comment("status of the watermarking"),
		field.Enum("visibility").
			GoType(enums.TrustCenterDocumentVisibility("")).
			Default(enums.TrustCenterDocumentVisibilityNotVisible.String()).
			Optional().
			Comment("visibility of the document"),
		field.Bool("agreement_required").
			Comment("whether a signed agreement is required before an access grant gives access to the document").
			Default(true),
		field.Enum("approval_method").
			Comment("whether a user approves each request for the document or it is approved automatically").
			GoType(enums.AccessGrantApprovalMethod("")).
			Default(enums.AccessGrantApprovalMethodAutomatic.String()),
		field.String("standard_id").
			Comment("ID of the standard").
			Optional(),
	}
}

// Mixin of the TrustCenterDoc
func (t TrustCenterDoc) Mixin() []ent.Mixin {
	return mixinConfig{
		additionalMixins: []ent.Mixin{
			newObjectOwnedMixin[generated.TrustCenterDoc](t,
				withParents(TrustCenter{}),
				withSkipperFunc(skipInterceptorForSystemAdmins),
				withAnonymousTrustCenterAccess(),
			),
			newCustomEnumMixin(t),
			newGroupPermissionsMixin(withSkipViewPermissions()),
		},
	}.getMixins(t)
}

// Edges of the TrustCenterDoc
func (t TrustCenterDoc) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: t,
			edgeSchema: TrustCenter{},
			field:      "trust_center_id",
			immutable:  true,
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: t,
			edgeSchema: Standard{},
			field:      "standard_id",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Standard{}.Name()),
			},
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema:    t,
			edgeSchema:    File{},
			field:         "file_id",
			comment:       "the file containing the document content",
			cascadeDelete: "TrustCenterDoc",
		}),
		uniqueEdgeTo(&edgeDefinition{
			name:          "original_file",
			fromSchema:    t,
			t:             File.Type,
			field:         "original_file_id",
			comment:       "the file containing the document content, pre watermarking",
			cascadeDelete: "TrustCenterDoc",
		}),
		edge.From("access_grants", AccessGrant.Type).
			Ref("trust_center_docs").
			Comment("the access grants that name the document").
			Annotations(
				entgql.RelayConnection(),
				entgql.Skip(entgql.SkipAll),
			).
			Through("access_grant_documents", AccessGrantDocument.Type),
		edgeFromWithPagination(&edgeDefinition{
			fromSchema: t,
			edgeSchema: AccessRule{},
			comment:    "the access rules that name the document",
			annotations: []schema.Annotation{
				entgql.Skip(entgql.SkipAll),
			},
		}),
		edgeFromWithPagination(&edgeDefinition{
			fromSchema: t,
			edgeSchema: TrustCenterNDARequest{},
			comment:    "the NDA requests that asked for the document",
			annotations: []schema.Annotation{
				entgql.Skip(entgql.SkipAll),
			},
		}),
	}
}

// Hooks of the TrustCenterDoc
func (TrustCenterDoc) Hooks() []ent.Hook {
	return []ent.Hook{
		// first, so grant flags are written after the other hooks succeed
		hooks.HookTrustCenterDocGrantAccess(),
		hooks.HookCreateTrustCenterDoc(),
		hooks.HookUpdateTrustCenterDoc(),
	}
}

// Policy of the TrustCenterDoc
func (TrustCenterDoc) Policy() ent.Policy {
	return policy.NewPolicy(
		// allow system admins to update trust center documents for watermarking status updates
		policy.WithOnMutationRules(ent.OpUpdate|ent.OpUpdateOne,
			rule.AllowMutationIfSystemAdmin(),
		),
		policy.WithMutationRules(
			rule.AllowIfTrustCenterEditor(),
			policy.CheckCreateAccess(),
			policy.CanCreateObjectsUnderParents([]string{
				TrustCenter{}.Name(),
			}),
			rule.CheckParentAccess(entityops.SchemaTrustCenter),
		),
	)
}

func (TrustCenterDoc) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogTrustCenterModule,
	}
}

// Indexes of the TrustCenterDoc
func (TrustCenterDoc) Indexes() []ent.Index {
	return []ent.Index{}
}

// Annotations of the TrustCenterDoc
func (TrustCenterDoc) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entx.FileCategory(SchemaTrustCenterDoc),
		entfga.SettingsChecks(TrustCenter{}.Name()),
		entfga.SelfAccessChecks(),
	}
}

// Interceptors of the TrustCenterDoc
func (TrustCenterDoc) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		interceptors.InterceptorTrustCenterChild(),
	}
}
