package schema

import (
	"time"

	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/theopenlane/entx"
	"github.com/theopenlane/entx/accessmap"
	"github.com/theopenlane/entx/oscalgen"
	"github.com/theopenlane/iam/entfga"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/ent/validator"
)

// Evidence holds the schema definition for the Evidence entity
type Evidence struct {
	SchemaFuncs

	ent.Schema
}

// SchemaEvidence is the name of the Evidence schema.
const SchemaEvidence = "evidence"

// Name returns the name of the Evidence schema.
func (Evidence) Name() string {
	return SchemaEvidence
}

// GetType returns the type of the Evidence schema.
func (Evidence) GetType() any {
	return Evidence.Type
}

// PluralName returns the plural name of the Evidence schema.
func (Evidence) PluralName() string {
	return SchemaEvidence // special case because evidences is a weird plural
}

// Fields of the Evidence
func (Evidence) Fields() []ent.Field {
	return []ent.Field{
		field.String("external_uuid").
			Comment("stable external UUID for deterministic OSCAL export and round-tripping").
			Optional().
			Nillable().
			Annotations(
				oscalgen.NewOSCALField(
					oscalgen.OSCALFieldRoleUUID,
					oscalgen.WithOSCALFieldModels(
						oscalgen.OSCALModelComponentDefinition,
						oscalgen.OSCALModelSSP,
						oscalgen.OSCALModelPOAM,
					),
					oscalgen.WithOSCALIdentityAnchor(),
				),
			),
		field.String("name").
			Comment("the name of the evidence").
			Annotations(
				entx.FieldSearchable(),
				entx.DisplayName(),
				entgql.OrderField("name"),
				oscalgen.NewOSCALField(
					oscalgen.OSCALFieldRoleTitle,
					oscalgen.WithOSCALFieldModels(
						oscalgen.OSCALModelComponentDefinition,
						oscalgen.OSCALModelSSP,
						oscalgen.OSCALModelPOAM,
					),
				),
			).
			NotEmpty(),
		field.String("description").
			Comment("the description of the evidence, what is contained in the uploaded file(s) or url(s)").
			Optional().
			Annotations(
				oscalgen.NewOSCALField(
					oscalgen.OSCALFieldRoleDescription,
					oscalgen.WithOSCALFieldModels(
						oscalgen.OSCALModelComponentDefinition,
						oscalgen.OSCALModelSSP,
						oscalgen.OSCALModelPOAM,
					),
				),
			),
		field.Text("collection_procedure").
			Comment("description of how the evidence was collected").
			Optional(),
		field.Enum("evidence_type").
			Comment("the type of the evidence").
			GoType(enums.EvidenceType("")).
			Optional().
			Nillable(),
		field.Text("content_text").
			Comment("the evidence content as text").
			Optional(),
		field.Time("creation_date").
			Comment("the date the evidence was retrieved").
			GoType(models.DateTime{}).
			Nillable().
			Annotations(
				entgql.OrderField("creation_date"),
			).
			Default(func() models.DateTime {
				now := time.Now()
				return models.DateTime(now)
			}),
		field.Time("renewal_date").
			Comment("the date the evidence should be renewed, defaults to a year from entry date").
			Default(func() models.DateTime {
				defaultRenewal := time.Now().UTC().AddDate(1, 0, 0)
				return models.DateTime(defaultRenewal)
			}).
			GoType(models.DateTime{}).
			Nillable().
			Annotations(
				entgql.OrderField("renewal_date"),
			).
			Optional(),
		field.String("source").
			Comment("the source of the evidence, e.g. system the evidence was retrieved from (splunk, github, etc)").
			Optional(),
		field.Bool("is_automated").
			Comment("whether the evidence was automatically generated").
			Optional().
			Default(false),
		field.String("url").
			Optional().
			Validate(validator.ValidateURL()).
			Comment("the url of the evidence if not uploaded directly to the system"),
		field.Enum("status").
			GoType(enums.EvidenceStatus("")).
			Annotations(
				entgql.OrderField("STATUS"),
			).
			Comment("the status of the evidence, ready, approved, needs renewal, missing artifact, rejected").
			Optional(),
		field.Enum("review_frequency").
			Comment("the cadence for reviewing the evidence").
			GoType(enums.Frequency("")).
			Default(enums.FrequencyYearly.String()).
			Optional().
			Annotations(
				entgql.OrderField("REVIEW_FREQUENCY"),
			),
		field.String("auditor_reference_id").
			Annotations(entx.FieldWorkflowEligible()).
			Optional().
			Comment("external auditor id of the control, can be used to map to external audit partner mappings"),
	}
}

// Indexes of the Evidence
func (Evidence) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("external_uuid", ownerFieldName).
			Annotations(entsql.IndexWhere("deleted_at is NULL")),
	}
}

// Mixin of the Evidence
func (e Evidence) Mixin() []ent.Mixin {
	return mixinConfig{
		prefix: "EVD",
		additionalMixins: []ent.Mixin{
			newProvenanceMixin(e),
			newObjectOwnedMixin[generated.Evidence](e,
				withParents(
					Control{}, Subcontrol{}, ControlObjective{}, Program{},
					Task{}, Procedure{}, InternalPolicy{}, Platform{}, Scan{}), // used to create parent tuples for the evidence
				withOrganizationOwner(),
				withSkipForSystemAdmin(),
			),
			newCustomEnumMixin(e, withEnumFieldName("environment"), withGlobalEnum()),
			newCustomEnumMixin(e, withEnumFieldName("scope"), withGlobalEnum()),
			WorkflowApprovalMixin{},
		},
	}.getMixins(e)
}

// Edges of the Evidence
func (e Evidence) Edges() []ent.Edge {
	return []ent.Edge{
		// users with only view access should be able to link
		// controls to the evidence
		edgeToWithPagination(&edgeDefinition{
			fromSchema: e,
			edgeSchema: Control{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Control{}.Name()),
				entx.CSVRef().FromColumn("ControlRefCodes").MatchOn("ref_code"),
				oscalgen.NewOSCALRelationship(
					oscalgen.OSCALRelationshipRoleLinksToControlID,
					oscalgen.WithOSCALRelationshipModels(
						oscalgen.OSCALModelComponentDefinition,
						oscalgen.OSCALModelSSP,
						oscalgen.OSCALModelPOAM,
					),
				),
			},
		}),
		// users with only view access should be able to link
		// subcontrols to the evidence
		edgeToWithPagination(&edgeDefinition{
			fromSchema: e,
			edgeSchema: Subcontrol{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Subcontrol{}.Name()),
			},
		}),
		defaultEdgeToWithPagination(e, ControlObjective{}),
		defaultEdgeToWithPagination(e, ControlImplementation{}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: e,
			edgeSchema: InternalPolicy{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(InternalPolicy{}.Name()),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: e,
			edgeSchema: Procedure{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Procedure{}.Name()),
			},
		}),
		defaultEdgeToWithPagination(e, File{}),
		edgeFromWithPagination(&edgeDefinition{
			fromSchema: e,
			edgeSchema: Program{},
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Program{}.Name()),
			},
		}),
		defaultEdgeFromWithPagination(e, Task{}),
		defaultEdgeFromWithPagination(e, Platform{}),
		defaultEdgeFromWithPagination(e, Scan{}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema: e,
			name:       "comments",
			t:          Note.Type,
			comment:    "conversations related to the evidence",
			annotations: []schema.Annotation{
				entx.CSVRef().FromColumn("Comment").CreateChild("text"),
			},
		}),
		edgeFromWithPagination(&edgeDefinition{
			fromSchema: e,
			edgeSchema: WorkflowObjectRef{},
			ref:        "evidence",
			annotations: []schema.Annotation{
				entx.FieldWorkflowEligible(),
			},
		}),
	}
}

func (Evidence) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogComplianceModule,
		models.CatalogPolicyManagementAddon,
	}
}

// Annotations of the Evidence
func (e Evidence) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entx.FileCategory(SchemaEvidence),
		entfga.SelfAccessChecks(),
		entx.NewExportable(),
		entx.ConsoleRoute(entx.WithConsoleBase("evidence"), entx.WithConsoleIDParam("id")),
		oscalgen.NewOSCALModel(
			oscalgen.WithOSCALModels(
				oscalgen.OSCALModelComponentDefinition,
				oscalgen.OSCALModelSSP,
				oscalgen.OSCALModelPOAM,
			),
			oscalgen.WithOSCALAssembly("back-matter-resource"),
		),
		entx.IntegrationMappingSchema().
			StockPersist(),
	}
}

// Hooks of the Evidence
func (Evidence) Hooks() []ent.Hook {
	return []ent.Hook{
		hooks.HookEvidenceReviewDate(),
		hooks.HookEvidenceFiles(),
		hooks.HookFiles("evidenceFiles"),
		hooks.HookSystemOwnedControls(),
	}
}

// Policy of the Evidence
func (Evidence) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithMutationRules(
			// to create evidence under specific objects, this needs to run
			// before the generic CheckCreateAccess because that will
			// return a privacy.Deny, this will only return a privacy.Skip
			// if there are no parents
			policy.CanCreateObjectsUnderParents([]string{
				Program{}.PluralName(),
				Control{}.PluralName(),
				Subcontrol{}.PluralName(),
				Task{}.PluralName(),
			}),
			policy.CheckCreateAccess(), // generic create access on the organization level
			// users without org level can_create_evidence should be able
			rule.CheckIfCommentOnly(),
			rule.CheckObjectAccess(),
		),
	)
}
