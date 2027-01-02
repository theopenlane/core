package schema

import (
	"entgo.io/contrib/entgql"
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"

	"github.com/gertd/go-pluralize"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/entx/accessmap"
	"github.com/theopenlane/iam/entfga"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/ent/interceptors"
	"github.com/theopenlane/core/v2/internal/ent/privacy/policy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
)

// Note holds the schema definition for the Note entity
type Note struct {
	SchemaFuncs

	ent.Schema
}

const SchemaNote = "note"

func (Note) Name() string {
	return SchemaNote
}

func (Note) GetType() any {
	return Note.Type
}

func (Note) PluralName() string {
	return pluralize.NewClient().Plural(SchemaNote)
}

// Fields of the Note
func (Note) Fields() []ent.Field {
	return []ent.Field{
		field.String("title").
			Comment("the title of the note").
			Optional().
			Nillable().
			Annotations(
				entx.DisplayName(),
			),
		field.Text("text").
			Comment("the text of the note").
			Annotations(
				entx.MentionSource(),
			).
			NotEmpty(),
		field.JSON("text_json", []any{}).
			Optional().
			Annotations(
				entgql.Type("[Any!]"),
				entx.MentionSource(),
			).
			Comment("structured details of the note in JSON format"),
		field.String("note_ref").
			Comment("ref location of the note").
			Optional(),
		field.String("discussion_id").
			Comment("the external discussion id this note is associated with").
			Optional(),
		field.Bool("is_edited").
			Comment("whether the note has been edited").
			Default(false),
		field.String("trust_center_id").
			Comment("the trust center this note belongs to, if applicable").
			Optional(),
		field.Bool("notify_subscribers").
			Comment("when set on a trust center post, sends the published update to the trust center's subscribers").
			Default(false).
			Optional().
			Annotations(
				// only meaningful at publish time; not an updatable property of the note
				entgql.Skip(entgql.SkipMutationUpdateInput),
			),
		field.Enum("update_type").
			Comment("kind of update a trust center post is").
			GoType(enums.TrustCenterUpdateType("")).
			Default(enums.TrustCenterUpdateTypeGeneral.String()).
			Optional(),
		field.Time("display_date").
			Comment("date shown with a trust center post, required for a compliance progress update as the date it was accomplished").
			GoType(models.DateTime{}).
			Optional().
			Nillable(),
		field.Bool("is_public").
			Comment("whether a trust center post is shown to everyone, when false it is shown only to holders of an access grant").
			Default(true).
			Optional(),
		field.JSON("change_notice", models.ChangeNotice{}).
			Comment("details of the change a trust center post announces").
			Optional(),
		field.Time("notified_at").
			Comment("when subscribers were notified about this post").
			Optional().
			Nillable().
			Annotations(
				entgql.Skip(entgql.SkipMutationCreateInput, entgql.SkipMutationUpdateInput),
			),
	}
}

// Mixin of the Note
func (n Note) Mixin() []ent.Mixin {
	return mixinConfig{
		prefix:      "NTE",
		excludeTags: true,
		additionalMixins: []ent.Mixin{
			newObjectOwnedMixin[generated.Note](
				n,
				withParents(InternalPolicy{}, Procedure{}, Control{}, Subcontrol{}, ControlObjective{}, ControlImplementation{}, Program{}, Task{}, TrustCenter{}, Risk{}, Evidence{}, Discussion{}, TrustCenterFAQ{}, Review{}, Vulnerability{}, Finding{}),
				withOrganizationOwner(),
				withOwnerRelation(fgax.OwnerRelation),
				withAnonymousTrustCenterScope(interceptors.AnonScopeNote),
			),
		},
	}.getMixins(n)
}

// Edges of the Note
func (n Note) Edges() []ent.Edge {
	return []ent.Edge{
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: Task{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Task{}.Name()),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: Control{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Control{}.Name()),
				entx.CSVRef().FromColumn("Control").MatchOn("ref_code"),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: Subcontrol{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Subcontrol{}.Name()),
				entx.CSVRef().FromColumn("Subcontrol").MatchOn("ref_code"),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: Procedure{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Procedure{}.Name()),
				entx.CSVRef().FromColumn("ProcedureName").MatchOn("name"),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: Risk{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Risk{}.Name()),
				entx.CSVRef().FromColumn("RiskName").MatchOn("name"),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: InternalPolicy{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(InternalPolicy{}.Name()),
				entx.CSVRef().FromColumn("PolicyName").MatchOn("name"),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: Review{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Review{}.Name()),
				entx.CSVRef().FromColumn("ReviewName").MatchOn("name"),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: Vulnerability{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Vulnerability{}.Name()),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: Finding{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Finding{}.Name()),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: ControlImplementation{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(ControlImplementation{}.Name()),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: Evidence{},
			ref:        "comments",
			annotations: []schema.Annotation{
				accessmap.EdgeViewCheck(Evidence{}.Name()),
			},
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: TrustCenter{},
			field:      "trust_center_id",
			ref:        "posts",
		}),
		uniqueEdgeFrom(&edgeDefinition{
			fromSchema: n,
			edgeSchema: Discussion{},
			ref:        "comments",
			field:      "discussion_id",
			annotations: []schema.Annotation{
				// you should only need to be able to view a discussion to add a comment to it
				accessmap.EdgeViewCheck(Discussion{}.Name()),
			},
		}),
		edgeToWithPagination(&edgeDefinition{
			fromSchema:    n,
			edgeSchema:    TrustCenterFAQ{},
			cascadeDelete: "Note",
		}),
		defaultEdgeToWithPagination(n, File{}),
	}
}

func (Note) Modules() []models.OrgModule {
	return []models.OrgModule{
		models.CatalogAnyModule,
	}
}

// Annotations of the Note
func (n Note) Annotations() []schema.Annotation {
	return []schema.Annotation{
		entx.FileCategory(SchemaNote),
		entfga.SelfAccessChecks(),
		// skip generating the schema for this type, this schema is used through extended types
		entx.SchemaGenSkip(true),
		entx.QueryGenSkip(true),
	}
}

// Policy of the Note
func (n Note) Policy() ent.Policy {
	return policy.NewPolicy(
		policy.WithMutationRules(
			policy.AllowCreate(),
			rule.CheckObjectAccess(),
		),
	)
}

// Interceptors of the Note
func (Note) Interceptors() []ent.Interceptor {
	return []ent.Interceptor{
		interceptors.InterceptorNoteVisibility(),
	}
}

// Hooks of the Note
func (Note) Hooks() []ent.Hook {
	return []ent.Hook{
		hooks.HookFiles("noteFiles"),
		hooks.HookSlateJSON(),
		hooks.HookDeleteDiscussion(),
		hooks.HookNoteComplianceProgressDate(),
	}
}
