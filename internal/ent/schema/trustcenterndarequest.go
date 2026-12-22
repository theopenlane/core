package schema

import (
	"net/mail"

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

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/interceptors"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
)

// TrustCenterNDARequest holds the schema definition for the TrustCenterNDARequest entity
type TrustCenterNDARequest struct {
	SchemaFuncs

	ent.Schema
}

// SchemaTrustCenterNDARequest is the name of the TrustCenterNDARequest schema.
const SchemaTrustCenterNDARequest = "trust_center_nda_request"

// Name returns the name of the TrustCenterNDARequest schema.
func (TrustCenterNDARequest) Name() string {
	return SchemaTrustCenterNDARequest
}

// GetType returns the type of the TrustCenterNDARequest schema.
func (TrustCenterNDARequest) GetType() any {
	return TrustCenterNDARequest.Type
}

// PluralName returns the plural name of the TrustCenterNDARequest schema.
func (TrustCenterNDARequest) PluralName() string {
	return pluralize.NewClient().Plural(SchemaTrustCenterNDARequest)
}

// Fields of the TrustCenterNDARequest
func (TrustCenterNDARequest) Fields() []ent.Field {
	return []ent.Field{
		field.String("trust_center_id").
			Comment("ID of the trust center").
			NotEmpty().
			Annotations(
				entx.AnonymousField(),
			).
			Immutable().
			Optional(),
		field.String("first_name").
			Comment("first name of the requester").
			Annotations(
				entx.AnonymousField(),
			).
			NotEmpty(),
		field.String("last_name").
			Comment("last name of the requester").
			Annotations(
				entx.AnonymousField(),
			).
			NotEmpty(),
		field.String("email").
			Comment("email address of the requester").
			NotEmpty().
			Annotations(
				entx.AnonymousField(),
			).
			Validate(func(email string) error {
				_, err := mail.ParseAddress(email)
				return err
			}),
		field.String("company_name").
			Comment("company name of the requester").
			Optional().
			Annotations(
				entx.AnonymousField(),
			).
			Nillable(),
		field.String("reason").
			Comment("reason for the NDA request").
			Optional().
			Annotations(
				entx.AnonymousField(),
			).
			Nillable(),
		field.Enum("access_level").
			GoType(enums.TrustCenterNDARequestAccessLevel("")).
			Default(enums.TrustCenterNDARequestAccessLevelFull.String()).
			Optional().
			Annotations(
				entx.AnonymousField(),
			).
			Comment("access level requested"),
		field.Enum("status").
			GoType(enums.TrustCenterNDARequestStatus("")).
			Default(enums.TrustCenterNDARequestStatusRequested.String()).
			Optional().
			Comment("status of the NDA request"),
		field.Time("approved_at").
			Comment("timestamp when the request was approved").
			GoType(models.DateTime{}).
			Optional().
			Nillable(),
		field.String("approved_by_user_id").
			Comment("ID of the user who approved the request").
			Optional().
			Nillable(),
		field.Bool("auto_approved").
			Default(false).
			Optional().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			),
		field.Time("signed_at").
			Comment("timestamp when the NDA was signed").
			GoType(models.DateTime{}).
			Optional().
			Nillable(),
		field.String("document_data_id").
			Comment("ID of the signed NDA document data").
			Optional().
			Nillable(),
		field.String("file_id").
			Comment("ID of the template file at the time the NDA was signed").
			Optional().
			Nillable(),
		field.String("access_grant_id").
			Comment("ID of the access grant created when the NDA was signed").
			Optional().
			Nillable().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			),
	}
}

// Mixin of the TrustCenterNDARequest
func (t TrustCenterNDARequest) Mixin() []ent.Mixin {
	return mixinConfig{
		additionalMixins: []ent.Mixin{
			newObjectOwnedMixin[generated.TrustCenterNDARequest](t,
				withParents(TrustCenter{}),
				withAnonymousTrustCenterAccess(),
			),
			newGroupPermissionsMixin(withSkipViewPermissions()),
		},
	}.getMixins(t)
}

// Edges of the TrustCenterNDARequest
func (t TrustCenterNDARequest) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: t,
			edgeSchema: TrustCenter{},
			field:      "trust_center_id",
			immutable:  true,
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: t,
			name:       "documents_requested",
			edgeSchema: TrustCenterDoc{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(TrustCenterDoc{}.Name()),
				entx.AnonymousField(),
			},
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			edgeSchema: DocumentData{},
			field:      "document_data_id",
			comment:    "the signed NDA document data",
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			edgeSchema: File{},
			field:      "file_id",
			comment:    "the template file at the time the NDA was signed",
		}),
		edge.To("approved_by_user", User.Type).
			Field("approved_by_user_id").
			Unique(),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			edgeSchema: AccessGrant{},
			field:      "access_grant_id",
			comment:    "the access grant created when the NDA was signed",
			annotations: []schema.Annotation{
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			},
		}),
	}
}

// Interceptors of the TrustCenterNDARequest
func (TrustCenterNDARequest) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		interceptors.InterceptorTrustCenterChildDenyAnon(),
	}
}

// Hooks of the TrustCenterNDARequest
func (TrustCenterNDARequest) Hooks() []ent.Hook {
	return []ent.Hook{
		hooks.HookTrustCenterNDARequestCreate(),
		hooks.HookTrustCenterNDARequestUpdate(),
	}
}

// Policy of the TrustCenterNDARequest
func (TrustCenterNDARequest) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithOnMutationRules(ent.OpCreate,
			// allow the creation of trust center nda
			// with anon trust center JWTs
			rule.AllowIfTrustCenterAnonRequest(),
		),
		policy.WithMutationRules(
			rule.AllowIfTrustCenterEditor(),
			policy.CheckCreateAccess(),
			policy.CanCreateObjectsUnderParents([]string{
				TrustCenter{}.Name(),
			}),
			entfga.CheckEditAndDeleteAccess[*generated.TrustCenterNDARequestMutation](),
		),
	)
}

func (TrustCenterNDARequest) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogTrustCenterModule,
	}
}

// Indexes of the TrustCenterNDARequest
func (TrustCenterNDARequest) Indexes() []ent.Index {
	return []ent.Index{}
}

// Annotations of the TrustCenterNDARequest
func (TrustCenterNDARequest) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entx.FileCategory(SchemaTrustCenterNDARequest),
		entx.SequentialBulkCreate(),
		entfga.SelfAccessChecks(),
		entx.ConsoleRoute(entx.WithConsoleBase("trust-center/NDAs")),
	}
}
