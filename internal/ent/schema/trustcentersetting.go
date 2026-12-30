package schema

import (
	"net/mail"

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

	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/interceptors"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/validator"
)

// TrustCenterSetting holds the schema definition for the TrustCenterSetting entity
type TrustCenterSetting struct {
	SchemaFuncs

	ent.Schema
}

const SchemaTrustCenterSetting = "trust_center_setting"

func (TrustCenterSetting) Name() string {
	return SchemaTrustCenterSetting
}
func (TrustCenterSetting) GetType() any {
	return TrustCenterSetting.Type
}

func (TrustCenterSetting) PluralName() string {
	return pluralize.NewClient().Plural(SchemaTrustCenterSetting)
}

// Fields of the TrustCenterSetting
func (TrustCenterSetting) Fields() []ent.Field {
	return []ent.Field{
		field.String("trust_center_id").
			Comment("the ID of the trust center the settings belong to").
			NotEmpty(). // validate its not empty
			Immutable().
			Optional(),
		field.String("title").
			Comment("title of the trust center").
			MaxLen(trustCenterNameMaxLen).
			Optional(),
		field.String("company_name").
			Comment("company name for the trust center, defaults to the organization's display name").
			MaxLen(trustCenterNameMaxLen).
			Optional(),
		field.Text("company_description").
			Comment("company description for the trust center").
			MaxLen(trustCenterDescriptionMaxLen).
			Optional(),
		field.Text("overview").
			Comment("overview of the trust center").
			Optional(),
		field.Bool("overview_rich_text_enabled").
			Comment("whether the trust center renders the overview with its headings, bulleted lists, links and other formatting; when false the overview renders as it did before formatting was supported").
			Default(false).
			Optional(),
		field.String("logo_remote_url").
			Comment("URL of the logo").
			MaxLen(urlMaxLen).
			Validate(validator.ValidateURL()).
			Optional().
			Nillable(),
		field.String("logo_local_file_id").
			Comment("The local logo file id, takes precedence over the logo remote URL").
			Optional().
			Annotations(
				// this field is not exposed to the graphql schema, it is set by the file upload handler
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			).
			Nillable(),
		field.String("favicon_remote_url").
			Comment("URL of the favicon").
			MaxLen(urlMaxLen).
			Validate(validator.ValidateURL()).
			Optional().
			Nillable(),
		field.String("favicon_local_file_id").
			Comment("The local favicon file id, takes precedence over the favicon remote URL").
			Optional().
			Annotations(
				// this field is not exposed to the graphql schema, it is set by the file upload handler
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			).
			Nillable(),
		field.String("hero_image_local_file_id").
			Comment("Image to be used for the trust center top banner, will override brand gradient if set, recommended 1600 × 600 px (8:3 aspect ratio)").
			Optional().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			).
			Nillable(),
		// Color/font settings
		field.Enum("theme_mode").
			Comment("Theme mode for the trust center").
			GoType(enums.TrustCenterThemeMode("")).
			Default(enums.TrustCenterThemeModeEasy.String()).
			Optional(),
		// Easy options
		field.String("primary_color").
			Comment("primary color for the trust center").
			Validate(validator.HexColorValidator).
			Optional(),
		// Advanced options
		field.String("font").
			Comment("font for the trust center").
			Optional(),
		field.String("foreground_color").
			Comment("foreground color for the trust center").
			Validate(validator.HexColorValidator).
			Optional(),
		field.String("background_color").
			Comment("background color for the trust center").
			Validate(validator.HexColorValidator).
			Optional(),
		field.String("accent_color").
			Comment("accent/brand color for the trust center").
			Validate(validator.HexColorValidator).
			Optional(),
		field.String("secondary_background_color").
			Comment("secondary background color for the trust center").
			Validate(validator.HexColorValidator).
			Optional(),
		field.String("secondary_foreground_color").
			Comment("secondary foreground color for the trust center").
			Validate(validator.HexColorValidator).
			Optional(),
		field.Enum("environment").
			GoType(enums.TrustCenterEnvironment("")).
			Default(enums.TrustCenterEnvironmentLive.String()).
			Immutable().
			Optional().
			Comment("environment of the trust center"),
		field.Bool("remove_branding").
			Comment("whether to remove branding from the trust center").
			Default(false).
			Optional().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			),
		field.String("company_domain").
			Comment("URL to the company's homepage").
			MaxLen(urlMaxLen).
			Validate(validator.ValidateURL()).
			Optional().
			Nillable(),
		field.String("security_contact").
			Comment("email address for security contact").
			Optional().
			Nillable().
			Validate(func(email string) error {
				_, err := mail.ParseAddress(email)
				return err
			}),
		field.Bool("nda_approval_required").
			Comment("whether NDA requests require approval before being processed").
			Default(false).
			Optional(),
		field.Bool("allow_subscribers").
			Comment("whether the trust center accepts new subscriber registrations; when false, subscriber creation for the trust center is blocked").
			Default(true).
			Optional(),
		field.Bool("notify_subscribers_on_subprocessor_change").
			Comment("whether to email trust center subscribers when subprocessors are added, updated, or removed").
			Default(false).
			Optional(),
		field.Time("subprocessors_notified_at").
			Comment("watermark of the most recent subprocessor change subscribers have been notified about").
			Optional().
			Nillable().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			),
		field.String("nda_approver_group_id").
			Comment("group whose members approve trust center NDA requests").
			Optional().
			Nillable(),
		field.String("access_approver_group_id").
			Comment("group whose members are notified to approve requests for documents that need manual approval").
			Optional().
			Nillable(),
		field.JSON("access_approval_rules", models.TrustCenterNDARequestSetting{}).
			Comment("rules that send a request for an automatically approved document to manual approval").
			Default(models.TrustCenterNDARequestSetting{
				ManualApprovalOnFailure: true,
			}).
			Optional().
			Annotations(entgql.Skip(entgql.SkipWhereInput, entgql.SkipOrderField)),
		field.String("status_page_url").
			Comment("URL to the company's status page").
			MaxLen(urlMaxLen).
			Validate(validator.ValidateURL()).
			Optional().
			Nillable(),
		field.Bool("noindex_default_domain").
			Comment("allow trustcenter to be indexed on google").
			Default(true).
			Optional(),
		field.Bool("enable_auto_approval").
			Comment("enable auto approval rules provides configurable settings to skip manual approvals").
			Optional(),
		field.JSON("auto_approval_rules", models.TrustCenterNDARequestSetting{}).
			Comment("rules for approving trust center NDA requests").
			Default(models.TrustCenterNDARequestSetting{
				WorkEmailOnly:                    true,
				ApproveFromExistingRequestDomain: true,
				ApproveIfContactExists:           true,
				ManualApprovalOnFailure:          true,
			}).
			Optional().
			Annotations(entgql.Skip(entgql.SkipWhereInput, entgql.SkipOrderField)),
		field.String("product_url").
			Comment("URL to the website of the product or service the trust center covers").
			MaxLen(urlMaxLen).
			Validate(validator.ValidateURL()).
			Optional().
			Nillable(),
		field.String("secure_configuration_url").
			Comment("URL to the guidance for configuring the product or service securely").
			MaxLen(urlMaxLen).
			Validate(validator.ValidateURL()).
			Optional().
			Nillable(),
		field.String("programmatic_access_url").
			Comment("URL to the programmatic access to the trust center").
			MaxLen(urlMaxLen).
			Validate(validator.ValidateURL()).
			Optional().
			Nillable(),
		field.JSON("contacts", []models.TrustCenterContact{}).
			Comment("points of contact shown on the trust center").
			Optional().
			Annotations(entgql.Skip(entgql.SkipWhereInput, entgql.SkipOrderField)),
		field.JSON("service_overview", models.TrustCenterServiceOverview{}).
			Comment("overview of the service offering the trust center represents").
			Optional().
			Annotations(entgql.Skip(entgql.SkipWhereInput, entgql.SkipOrderField)),
		field.Enum("service_model").
			Comment("how the service offering is delivered").
			GoType(enums.TrustCenterServiceModel("")).
			Optional().
			Nillable(),
		field.Enum("deployment_model").
			Comment("where the service offering runs").
			GoType(enums.TrustCenterDeploymentModel("")).
			Optional().
			Nillable(),
		field.Enum("business_category").
			Comment("business category the service offering falls in").
			GoType(enums.TrustCenterBusinessCategory("")).
			Optional().
			Nillable(),
		field.Enum("certification_type").
			Comment("variant of the FedRAMP program the service offering is certified under").
			GoType(enums.TrustCenterCertificationType("")).
			Optional().
			Nillable(),
		field.Enum("certification_path").
			Comment("route the service offering takes through the FedRAMP program").
			GoType(enums.TrustCenterCertificationPath("")).
			Optional().
			Nillable(),
		field.Enum("certification_class").
			Comment("class of the FedRAMP certification of the service offering").
			GoType(enums.TrustCenterCertificationClass("")).
			Optional().
			Nillable(),
		field.JSON("services", []models.TrustCenterService{}).
			Comment("named services within the offering the trust center represents").
			Optional().
			Annotations(entgql.Skip(entgql.SkipWhereInput, entgql.SkipOrderField)),
		field.Bool("api_access_enabled").
			Comment("whether holders of an access grant can create API tokens and read the trust center documents programmatically").
			Default(false).
			Optional(),
		field.Bool("fedramp_checks_enabled").
			Comment("whether the console shows FedRAMP compatibility checks for the trust center settings").
			Default(false).
			Optional(),
		field.Bool("disable_default_domain").
			Default(true).
			Comment("if disabled, the default domain will not work and your trustcenter will not be viewable with the slug based routing").
			Optional(),
	}
}

// Mixin of the TrustCenterSetting
func (t TrustCenterSetting) Mixin() []ent.Mixin {
	return mixinConfig{
		excludeTags: true,
		additionalMixins: []ent.Mixin{
			newObjectOwnedMixin[generated.TrustCenterSetting](t,
				withParents(TrustCenter{}),
				withAnonymousTrustCenterAccess(),
			),
			newGroupPermissionsMixin(withSkipViewPermissions()),
		},
	}.getMixins(t)
}

// Edges of the TrustCenterSetting
func (t TrustCenterSetting) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			name:       "logo_file",
			t:          File.Type,
			field:      "logo_local_file_id",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(File{}.Name()),
			},
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			name:       "favicon_file",
			t:          File.Type,
			field:      "favicon_local_file_id",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(File{}.Name()),
			},
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			name:       "hero_image_file",
			t:          File.Type,
			field:      "hero_image_local_file_id",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(File{}.Name()),
			},
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			name:       "nda_approver_group",
			t:          Group.Type,
			field:      "nda_approver_group_id",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Group{}.Name()),
			},
		}),
		uniqueEdgeTo(&edgeDefinition{
			fromSchema: t,
			name:       "access_approver_group",
			t:          Group.Type,
			field:      "access_approver_group_id",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Group{}.Name()),
			},
		}),
	}
}

// Interceptors of the TrustCenterSetting
func (t TrustCenterSetting) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		interceptors.InterceptorTrustCenterChild(),
	}
}

// Hooks of the TrustCenterSetting
func (TrustCenterSetting) Hooks() []ent.Hook {
	return []ent.Hook{
		hooks.HookSingleFile("logoFile", "logo_local_file_id"),
		hooks.HookSingleFile("faviconFile", "favicon_local_file_id"),
		hooks.HookSingleFile("heroImageFile", "hero_image_local_file_id"),
		hooks.HookTrustCenterSettingSanitize(),
		hooks.HookTrustCenterSetting(),
	}
}

// Policy of the TrustCenterSetting
func (t TrustCenterSetting) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithDenyAppMutations(),
		policy.WithOnMutationRules(ent.OpCreate,
			rule.AllowIfTrustCenterEditor(),
			policy.CanCreateObjectsUnderParents([]string{
				TrustCenter{}.Name(),
			}),
			policy.CheckOrgWriteAccess(),
		),
		policy.WithOnMutationRules(ent.OpUpdate|ent.OpUpdateOne|ent.OpDelete|ent.OpDeleteOne,
			rule.AllowIfTrustCenterEditor(),
			rule.CheckParentAccess(entityops.SchemaTrustCenter),
		),
	)
}

func (TrustCenterSetting) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("trust_center_id", "environment").
			Unique().Annotations(entsql.IndexWhere("deleted_at is NULL")),
	}
}

func (TrustCenterSetting) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogTrustCenterModule,
	}
}

func (t TrustCenterSetting) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entx.FileCategory(SchemaTrustCenterSetting),
		entfga.SettingsChecks("trust_center"),
		entx.FGACrudSkip(entx.SkipDelete | entx.SkipCreate),
	}
}
