package rule

import (
	"context"
	"strings"

	"entgo.io/ent"
	"entgo.io/ent/privacy"
	"github.com/99designs/gqlgen/graphql"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
)

// CheckObjectAccess requires edit access to each existing object being mutated.
func CheckObjectAccess() privacy.MutationRule {
	return validateObjectAccess(nil, fgax.CanEdit)
}

// CheckObjectEditAndDeleteAccess uses a separate delete permission on schemas that define one.
func CheckObjectEditAndDeleteAccess() privacy.MutationRule {
	return validateObjectAccess(nil, fgax.CanDelete)
}

// CheckParentAccess requires edit access to the parent of each membership or settings row.
func CheckParentAccess(parent *entityops.Schema) privacy.MutationRule {
	return validateObjectAccess(parent, fgax.CanEdit)
}

func validateObjectAccess(parent *entityops.Schema, deleteRelation string) privacy.MutationRule {
	return privacy.MutationRuleFunc(func(ctx context.Context, m ent.Mutation) error {
		// Preserve the existing policy boundary for non-GraphQL callers.
		if graphql.GetFieldContext(ctx) == nil || (parent == nil && m.Op().Is(ent.OpCreate)) {
			return privacy.Skip
		}

		schema, ok := entityops.LookupSchema(m.Type())
		if !ok {
			return generated.ErrPermissionDenied
		}

		target := schema
		var field string
		if parent != nil {
			target = parent
			field = parentFieldFor(schema, parent)
			if field == "" {
				return generated.ErrPermissionDenied
			}
		}

		ids, err := objectIDsForCheck(ctx, m, schema, field)
		if generated.IsNotFound(err) {
			return err
		}

		if err != nil || len(ids) == 0 {
			return generated.ErrPermissionDenied
		}

		relation := fgax.CanEdit
		if m.Op().Is(ent.OpDelete | ent.OpDeleteOne) {
			relation = deleteRelation
		}

		return checkObjectIDsAccess(ctx, m, target, relation, ids)
	})
}

func checkObjectIDsAccess(ctx context.Context, m ent.Mutation, target *entityops.Schema, relation string, ids []string) error {
	caller, ok := auth.CallerFromContext(ctx)
	if !ok || caller == nil {
		return generated.ErrPermissionDenied
	}

	domain := caller.SubjectEmail
	if _, suffix, found := strings.Cut(domain, "@"); found {
		domain = suffix
	}

	orgContext := &map[string]any{"email_domain": domain}
	checks := make([]fgax.AccessCheck, 0, len(ids))
	for _, id := range lo.Uniq(ids) {
		if id == "" {
			return generated.ErrPermissionDenied
		}

		checks = append(checks, fgax.AccessCheck{
			ObjectType:  fgax.Kind(target.Snake),
			ObjectID:    id,
			Relation:    relation,
			SubjectType: caller.SubjectType(),
			SubjectID:   caller.SubjectID,
			Context:     orgContext,
		})
	}

	client := utils.AuthzClient(ctx, m)
	if client == nil {
		return generated.ErrPermissionDenied
	}

	allowed, err := client.BatchCheckObjectAccess(ctx, checks)
	if err != nil || len(allowed) != len(checks) {
		return generated.ErrPermissionDenied
	}

	return privacy.Allow
}

// parentFieldFor rejects ambiguous edges. Some trust center settings expose only the FK.
func parentFieldFor(schema, parent *entityops.Schema) string {
	var field string
	for _, edge := range schema.Edges {
		if edge.Unique && edge.Field != "" && (edge.Target == parent || edge.TargetType == parent.Name) {
			if field != "" {
				return ""
			}

			field = edge.Field
		}
	}

	if field != "" {
		return field
	}

	f, _ := schema.FieldByName(parent.Snake + "_id")
	return f.Name
}

// objectIDsForCheck reads the proposed parent only on create. Existing rows must
// be authorized against their stored parent even when the input changes the FK.
func objectIDsForCheck(ctx context.Context, m ent.Mutation, schema *entityops.Schema, field string) ([]string, error) {
	if m.Op().Is(ent.OpCreate) {
		id, _ := entityops.ChangeSetFromMutation(m).ProposedChanges[field].(string)
		return []string{id}, nil
	}

	mut, ok := m.(utils.GenericMutation)
	if !ok {
		return nil, generated.ErrPermissionDenied
	}

	readCtx := auth.WithInternalReadContext(ctx)
	var ids []string
	if m.Op().Is(ent.OpUpdateOne | ent.OpDeleteOne) {
		id, ok := mut.ID()
		if !ok || id == "" {
			return nil, generated.ErrPermissionDenied
		}

		ids = []string{id}
	} else {
		var err error
		ids, err = mut.IDs(readCtx)
		if err != nil {
			return nil, err
		}
	}

	if field == "" {
		return ids, nil
	}

	if schema.Load == nil {
		return nil, generated.ErrPermissionDenied
	}

	client := mut.Client()
	for i, id := range ids {
		row, err := schema.Load(readCtx, client, id)
		if err != nil {
			return nil, err
		}

		ids[i] = entityops.FieldValue(row, field)
	}

	return ids, nil
}
