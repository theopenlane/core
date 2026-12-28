package schema

import (
	"net/mail"
	"regexp"

	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/gertd/go-pluralize"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/iam/entfga"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/interceptors"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/validator"
)

// OrganizationSetting holds the schema definition for the OrganizationSetting entity
type OrganizationSetting struct {
	SchemaFuncs

	ent.Schema
}

// SchemaOrganizationSetting is the name of the OrganizationSetting schema.
const SchemaOrganizationSetting = "organization_setting"

// Name returns the name of the OrganizationSetting schema.
func (OrganizationSetting) Name() string {
	return SchemaOrganizationSetting
}

// GetType returns the type of the OrganizationSetting schema.
func (OrganizationSetting) GetType() any {
	return OrganizationSetting.Type
}

// PluralName returns the plural name of the OrganizationSetting schema.
func (OrganizationSetting) PluralName() string {
	return pluralize.NewClient().Plural(SchemaOrganizationSetting)
}

// Fields of the OrganizationSetting
func (OrganizationSetting) Fields() []ent.Field {
	return []ent.Field{
		field.Strings("domains").
			Comment("domains associated with the organization").
			Validate(validator.ValidateDomains()).
			Optional(),
		field.String("billing_contact").
			Comment("Name of the person to contact for billing").
			Optional(),
		field.String("billing_email").
			Comment("Email address of the person to contact for billing").
			Validate(func(email string) error {
				_, err := mail.ParseAddress(email)
				return err
			}).
			Optional(),
		field.String("billing_phone").
			Comment("Phone number to contact for billing").
			Validate(func(phone string) error {
				regex := `^\+[1-9]{1}[0-9]{3,14}$`
				_, err := regexp.MatchString(regex, phone)
				return err
			}).
			Optional(),
		field.JSON("billing_address", models.Address{}).
			Comment("the billing address to send billing information to").
			Optional(),
		field.String("tax_identifier").
			Comment("Usually government-issued tax ID or business ID such as ABN in Australia").
			Optional(),
		field.Enum("geo_location").
			GoType(enums.Region("")).
			Comment("geographical location of the organization").
			Default(enums.Amer.String()).
			Optional(),
		field.String("organization_id").
			Immutable().
			Comment("the ID of the organization the settings belong to").
			Optional(),
		field.Bool("billing_notifications_enabled").
			Comment("should we send email notifications related to billing").
			Default(true),
		field.Strings("allowed_email_domains").
			Comment("domains allowed to access the organization via autojoin").
			Validate(validator.ValidateDomains()).
			Optional(),
		field.Bool("allow_matching_domains_autojoin").
			Comment("allow users who can successfully confirm their email or who login via social providers with an email that matches the organizations configured allowed domain to auto-join the organization").
			Default(false).
			Optional(),
		field.Bool("external_sharing_enabled").
			Comment("allow members to create share links that grant people outside the organization downloads of files").
			Default(false).
			Optional(),
		field.Enum("identity_provider").
			Comment("SSO provider type for the organization").
			GoType(enums.SSOProvider("")).
			Optional().
			Default(string(enums.SSOProviderNone)),
		field.String("identity_provider_client_id").
			Comment("client ID for SSO integration").
			Nillable().
			Optional(),
		field.String("identity_provider_client_secret").
			Comment("client secret for SSO integration").
			Nillable().
			Optional().
			Sensitive().
			Annotations(
				entgql.Skip(entgql.SkipType | entgql.SkipWhereInput | entgql.SkipOrderField),
			),
		field.String("identity_provider_metadata_endpoint").
			Comment("metadata URL for the SSO provider").
			Optional(),
		field.Bool("identity_provider_auth_tested").
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput),
			).
			Default(false).
			Comment("has this sso configuration been tested to verify it works? SSO cannot be enforced unless this is done"),
		field.String("identity_provider_entity_id").
			Comment("SAML entity ID for the SSO provider").
			Optional(),
		field.String("oidc_discovery_endpoint").
			Comment("OIDC discovery URL for the SSO provider").
			Optional(),
		field.String("saml_signin_url").
			Comment("the sign in URL to be used for SAML-based authentication").
			Validate(validator.ValidateURL()).
			Optional(),
		field.String("saml_issuer").
			Comment("the SAML issuer").
			Optional(),
		field.Text("saml_cert").
			Comment("the x509 certificate used to validate SAML responses").
			Optional(),
		field.Bool("identity_provider_login_enforced").
			Comment("enforce SSO authentication for organization members").
			Default(false),
		field.Bool("identity_provider_jit_provisioning").
			Comment("when SSO login is enforced, automatically provision organization membership for users who successfully authenticate against the configured identity provider").
			Default(true),
		field.Strings("jit_allowed_email_domains").
			Comment("when set, restricts just-in-time provisioning to users whose authenticated email domain is in this list; when empty, any user who authenticates against the identity provider is provisioned").
			Validate(validator.ValidateDomains()).
			Optional(),
		field.Bool("multifactor_auth_enforced").
			Comment("enforce 2fa / multifactor authentication for organization members").
			Optional().
			Default(false),
		field.Strings("sso_exempt_domains").
			Comment("email domains whose existing members skip the SSO redirect even when SSO is enforced; TFA enforcement still applies").
			Validate(validator.ValidateDomains()).
			Optional(),
		field.Bool("allow_support_access").
			Comment("allow Openlane support to access this organization without a directory account").
			Default(false).
			Optional(),
		field.Bool("payment_method_added").
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput | entgql.SkipMutationUpdateInput | entgql.SkipOrderField),
			).
			Default(false).
			Comment("whether or not a payment method has been added to the account"),
		field.Time("pending_deletion_at").
			Comment("when will this organization be deleted? usually this is after org has not added a payment method after n period").
			GoType(models.DateTime{}).
			Optional().
			Nillable().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput),
			),
	}
}

// Edges of the OrganizationSetting
func (o OrganizationSetting) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: o,
			edgeSchema: Organization{},
			field:      "organization_id",
			immutable:  true,
			ref:        "setting",
		}),
		defaultEdgeToWithPagination(o, File{}),
	}
}

// Annotations of the OrganizationSetting
func (o OrganizationSetting) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entx.FileCategory(SchemaOrganizationSetting),
		entfga.SettingsChecks(Organization{}.Name()),
		entx.FGACrudSkip(entx.SkipDelete | entx.SkipCreate),
		entx.FGACrudParent(Organization{}.Name()),
	}
}

// Hooks of the OrganizationSetting
func (OrganizationSetting) Hooks() []ent.Hook {
	return []ent.Hook{
		hooks.HookValidateIdentityProviderConfig(),
		hooks.HookOrganizationCreatePolicy(),
		hooks.HookOrganizationUpdatePolicy(),
		hooks.HookBillingEmailChange(),
	}
}

// Interceptors of the OrganizationSetting
func (o OrganizationSetting) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		interceptors.InterceptorOrganizationSetting(),
	}
}

// Mixin of the OrganizationSetting
func (OrganizationSetting) Mixin() []ent.Mixin {
	return getDefaultMixins(OrganizationSetting{})
}

// Policy defines the privacy policy of the OrganizationSetting
func (OrganizationSetting) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithDenyAppMutations(),
		policy.WithQueryRules(
			policy.CheckOrgReadAccess(), // access based on auth context
			rule.AllowQueryIfSystemAdmin(),
		),
		policy.WithMutationRules(
			rule.AllowMutationIfSystemAdmin(),
			rule.CheckParentAccess(entityops.SchemaOrganization),
			policy.CheckOrgWriteAccess(), // access based on auth context
		),
	)
}

func (OrganizationSetting) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogBaseModule,
	}
}
