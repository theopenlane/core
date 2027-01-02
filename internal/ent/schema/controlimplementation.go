package schema

import (
	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"github.com/gertd/go-pluralize"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/entx/oscalgen"

	"github.com/theopenlane/iam/entfga"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/mixin"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
)

// ControlImplementation holds the schema definition for the ControlImplementation entity
type ControlImplementation struct {
	SchemaFuncs

	ent.Schema
}

// SchemaImplementation is the name of the ControlImplementation schema.
const SchemaImplementation = "control_implementation"

// Name returns the name of the ControlImplementation schema.
func (ControlImplementation) Name() string {
	return SchemaImplementation
}

// GetType returns the type of the ControlImplementation schema.
func (ControlImplementation) GetType() any {
	return ControlImplementation.Type
}

// PluralName returns the plural name of the ControlImplementation schema.
func (ControlImplementation) PluralName() string {
	return pluralize.NewClient().Plural(SchemaImplementation)
}

// Fields of the ControlImplementation
func (ControlImplementation) Fields() []ent.Field {
	return []ent.Field{
		field.String("title").
			Optional().
			Annotations(
				entx.FieldSearchable(),
				entgql.OrderField("title"),
			).
			Comment("the title of the implementation"),
		field.Enum("status").
			GoType(enums.DocumentStatus("")).
			Default(enums.DocumentDraft.String()).
			Optional().
			Annotations(
				entgql.OrderField("STATUS"),
			).
			Comment("status of the %s, e.g. draft, published, archived, etc."),
		field.Enum("statement_type").
			GoType(enums.ControlStatementType("")).
			Default(enums.ControlStatementTypeImplementation.String()).
			Optional().
			Comment("what the statement describes, how the control is implemented, validated or assessed"),
		field.Time("implementation_date").
			Optional().
			Annotations(
				entgql.OrderField("implementation_date"),
			).
			Comment("date the control was implemented"),
		field.Bool("verified").
			Optional().
			Annotations(
				entgql.OrderField("verified"),
			).
			Comment("set to true if the control implementation has been verified"),
		field.Time("verification_date").
			Optional().
			Annotations(
				entgql.OrderField("verification_date"),
			).
			Comment("date the control implementation was verified"),
		field.Text("details").
			Optional().
			Annotations(
				oscalgen.NewOSCALField(
					oscalgen.OSCALFieldRoleImplementationDetails,
					oscalgen.WithOSCALFieldModels(oscalgen.OSCALModelComponentDefinition, oscalgen.OSCALModelSSP),
				),
			).
			Comment("details of the control implementation"),
		field.JSON("details_json", []any{}).
			Optional().
			Annotations(
				entgql.Type("[Any!]"),
				oscalgen.NewOSCALField(
					oscalgen.OSCALFieldRoleImplementationDetails,
					oscalgen.WithOSCALFieldModels(oscalgen.OSCALModelComponentDefinition, oscalgen.OSCALModelSSP),
				),
			).
			Comment("structured details of the control implementation in JSON format"),
	}
}

// Mixin of the ControlImplementation
func (c ControlImplementation) Mixin() []ent.Mixin {
	return mixinConfig{
		additionalMixins: []ent.Mixin{
			newProvenanceMixin(c),
			newObjectOwnedMixin[generated.ControlImplementation](c,
				withParents(Control{}, Subcontrol{}, Platform{}, SystemDetail{}),
				withOrganizationOwner(),
				withSkipForSystemAdmin(),
			),
			newGroupPermissionsMixin(),
			newResponsibilityMixin(c, withInternalOwner(), withDelegate()),
			mixin.NewSystemOwnedMixin(mixin.SkipTupleCreation()),
		},
	}.getMixins(c)
}

// Edges of the ControlImplementation
func (c ControlImplementation) Edges() []ent.Edge {
	return []ent.Edge{
		edgeFromWithPagination(&edgeDefinition{
			fromSchema: c,
			edgeSchema: Control{},
			annotations: []schema.Annotation{
				oscalgen.NewOSCALRelationship(
					oscalgen.OSCALRelationshipRoleLinksToControlID,
					oscalgen.WithOSCALRelationshipModels(oscalgen.OSCALModelComponentDefinition, oscalgen.OSCALModelSSP),
				),
			},
		}),
		edgeFromWithPagination(&edgeDefinition{
			fromSchema: c,
			edgeSchema: Subcontrol{},
			annotations: []schema.Annotation{
				oscalgen.NewOSCALRelationship(
					oscalgen.OSCALRelationshipRoleLinksToStatementID,
					oscalgen.WithOSCALRelationshipModels(oscalgen.OSCALModelComponentDefinition, oscalgen.OSCALModelSSP),
				),
			},
		}),

		defaultEdgeToWithPagination(c, Task{}),
		defaultEdgeFromWithPagination(c, Evidence{}),
		defaultEdgeFromWithPagination(c, Platform{}),
		defaultEdgeFromWithPagination(c, SystemDetail{}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: c,
			name:       "comments",
			t:          Note.Type,
			comment:    "discussion threads captured during the control implementation",
			annotations: []schema.Annotation{
				entx.CSVRef().FromColumn("Comment").CreateChild("text"),
			},
		}),
	}
}

// Hooks of the ControlImplementation
func (ControlImplementation) Hooks() []ent.Hook {
	return []ent.Hook{
		hooks.HookControlImplementation(),
		hooks.HookSlateJSON(),
	}
}

func (ControlImplementation) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogComplianceModule,
	}
}

// Annotations of the ControlImplementation
func (c ControlImplementation) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entfga.SelfAccessChecks(),
		oscalgen.NewOSCALModel(
			oscalgen.WithOSCALModels(oscalgen.OSCALModelComponentDefinition, oscalgen.OSCALModelSSP),
			oscalgen.WithOSCALAssembly("implemented-requirement"),
		),
		entx.FGACrudParent(Control{}.Name()),
		entx.IntegrationMappingSchema().
			StockPersist(),
	}
}

// Policy of the ControlImplementation
func (c ControlImplementation) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithMutationRules(
			policy.CanCreateObjectsUnderParents([]string{
				Control{}.PluralName(),
				Subcontrol{}.PluralName(),
				Platform{}.PluralName(),
				SystemDetail{}.PluralName(),
			}),
			policy.CheckCreateAccess(),
			rule.CheckIfCommentOnly(),
			rule.CheckObjectAccess(),
		),
	)
}
