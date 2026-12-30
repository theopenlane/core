package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/gertd/go-pluralize"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/entx/history"
)

// DNSVerification holds the schema definition for the DNSVerification
type DNSVerification struct {
	SchemaFuncs

	ent.Schema
}

const (
	// SchemaDNSVerification is the name of the DNSVerification schema.
	SchemaDNSVerification = "dns_verification"
	maxTXTValueLen        = 255
	cloudflareIDMaxLen    = 64
	maxStatusReasonLen    = 255
)

// Name returns the name of the DNSVerification schema.
func (DNSVerification) Name() string {
	return SchemaDNSVerification
}

// GetType returns the type of the DNSVerification schema.
func (DNSVerification) GetType() any {
	return DNSVerification.Type
}

// PluralName returns the plural name of the DNSVerification schema.
func (DNSVerification) PluralName() string {
	return pluralize.NewClient().Plural(SchemaDNSVerification)
}

// Fields of the DNSVerification
func (DNSVerification) Fields() []ent.Field {
	return []ent.Field{
		field.String("cloudflare_hostname_id").
			Comment("The ID of the custom domain in cloudflare").
			Immutable().
			NotEmpty().
			MaxLen(cloudflareIDMaxLen),
		field.String("dns_txt_record").
			Comment("the name of the dns txt record").
			MaxLen(maxDomainNameLen).
			NotEmpty(),
		field.String("dns_txt_value").
			Comment("the expected value of the dns txt record").
			MaxLen(maxTXTValueLen).
			NotEmpty(),
		field.Enum("dns_verification_status").
			Comment("Status of the domain verification").
			Default(string(enums.DNSVerificationStatusPending)).
			GoType(enums.DNSVerificationStatus("")),
		field.String("dns_verification_status_reason").
			Comment("Reason of the dns verification status, for giving the user diagnostic info").
			MaxLen(maxStatusReasonLen).
			Optional(),
	}
}

// Mixin of the DNSVerification
func (e DNSVerification) Mixin() []ent.Mixin {
	return mixinConfig{
		additionalMixins: []ent.Mixin{
			newOrgOwnedMixin(e, withSkipForSystemAdmin()),
		},
	}.getMixins(e)
}

// Edges of the DNSVerification
func (e DNSVerification) Edges() []ent.Edge {
	return []ent.Edge{
		defaultEdgeToWithPagination(e, CustomDomain{}),
	}
}

// Indexes of the DNSVerification
func (DNSVerification) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("cloudflare_hostname_id").
			Unique().Annotations(entsql.IndexWhere("deleted_at is NULL")),
	}
}

// Modules of the DNSVerification
func (DNSVerification) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogTrustCenterModule,
		models.CatalogAssessmentCustomDomainAddon,
	}
}

// Policy of the DNSVerification
func (DNSVerification) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithDenyAppMutations(),
		policy.WithMutationRules(
			rule.AllowMutationIfSystemAdmin(),
		),
	)
}

// Annotations of the DNSVerification
func (DNSVerification) Annotations() []schema.Annotation {
	return []schema.Annotation{
		history.Annotations{
			Exclude: true,
		},
	}
}
