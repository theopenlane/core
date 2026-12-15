package schema

import (
	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/gertd/go-pluralize"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/entx/history"
)

// UsageLimit caps how much of something an organization may create or run, such as 100 controls or 50 email sends an hour
type UsageLimit struct {
	SchemaFuncs

	ent.Schema
}

// SchemaUsageLimit is the name of the schema in snake case
const SchemaUsageLimit = "usage_limit"

// Name returns the name of the UsageLimit schema
func (UsageLimit) Name() string {
	return SchemaUsageLimit
}

// GetType returns the type of the UsageLimit schema
func (UsageLimit) GetType() any {
	return UsageLimit.Type
}

// PluralName returns the plural name of the UsageLimit schema
func (UsageLimit) PluralName() string {
	return pluralize.NewClient().Plural(SchemaUsageLimit)
}

// Fields of the UsageLimit
func (UsageLimit) Fields() []ent.Field {
	return []ent.Field{
		field.String("subject_type").
			Comment("what is being limited: a schema name such as control, or a named event such as an integration operation").
			NotEmpty().
			Nillable(),
		field.String("subject_id").
			Comment("the one thing of the subject type the limit applies to, such as an integration installation or a user; empty applies it to all of them").
			Optional(),
		field.JSON("match", []models.UsageLimitMatch{}).
			Comment("field predicates narrowing the limit to some rows or events of the subject; empty applies it to all of them").
			Optional(),
		field.Enum("metric").
			Comment("how usage is measured: a count of rows or events, or the sum of a field").
			GoType(enums.UsageLimitMetric("")).
			Default(enums.UsageLimitMetricCount.String()),
		field.String("sum_field").
			Comment("the numeric field added up when the metric is SUM, for example a file's size").
			Optional(),
		field.Int64("window_seconds").
			Comment("length of the window usage is measured over, in seconds; 0 measures the standing total").
			NonNegative().
			Default(0),
		field.Int64("amount_limit").
			Comment("the most usage allowed within the window").
			NonNegative(),
		field.Enum("enforcement").
			Comment("what happens when usage reaches the limit: block the change, or allow it and warn").
			GoType(enums.UsageLimitEnforcement("")).
			Default(enums.UsageLimitEnforcementBlock.String()),
		field.Bool("active").
			Comment("whether the limit is enforced").
			Default(true),
		field.Bool("dry_run").
			Comment("when true the limit is evaluated and a breach is only logged; nothing is blocked and nobody is notified").
			Default(true),
		field.String("description").
			Comment("what the limit is for").
			Optional(),
	}
}

// Indexes of the UsageLimit
func (UsageLimit) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("subject_type", "subject_id"),
	}
}

// Mixin of the UsageLimit
func (u UsageLimit) Mixin() []ent.Mixin {
	return mixinConfig{
		excludeTags:        true,
		excludeAnnotations: true,
		excludeSoftDelete:  true,
	}.getMixins(u)
}

// Annotations of the UsageLimit
func (UsageLimit) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entgql.Skip(entgql.SkipAll),
		entx.SchemaGenSkip(true),
		entx.QueryGenSkip(true),
		history.Annotations{
			Exclude: true,
		},
	}
}

// Policy of the UsageLimit
func (UsageLimit) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithSkipDenyOrganizationRule(),
		policy.WithMutationRules(
			rule.AllowMutationIfSystemAdmin(),
		),
	)
}
