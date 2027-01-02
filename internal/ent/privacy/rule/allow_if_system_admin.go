package rule

import (
	"context"

	"entgo.io/ent"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/v2/internal/ent/generated/privacy"
)

// AllowMutationIfSystemAdmin determines whether a mutation operation should be allowed based on whether the user is a system admin
func AllowMutationIfSystemAdmin() privacy.MutationRuleFunc {
	return privacy.MutationRuleFunc(func(ctx context.Context, _ ent.Mutation) error {
		return systemAdminCheck(ctx)
	})
}

// AllowSystemAdminFields allows a system admin update of one entity by id that only touches the given fields
func AllowSystemAdminFields(fields ...string) privacy.MutationRuleFunc {
	return privacy.MutationRuleFunc(func(ctx context.Context, m ent.Mutation) error {
		if !m.Op().Is(ent.OpUpdateOne) {
			return privacy.Skip
		}

		if !lo.Every(fields, append(m.Fields(), m.ClearedFields()...)) {
			return privacy.Skip
		}

		if len(m.AddedEdges())+len(m.RemovedEdges())+len(m.ClearedEdges()) > 0 {
			return privacy.Skip
		}

		return systemAdminCheck(ctx)
	})
}

// AllowQueryIfSystemAdmin determines whether a query operation should be allowed based on whether the user is a system admin
func AllowQueryIfSystemAdmin() privacy.QueryRule {
	return privacy.QueryRuleFunc(func(ctx context.Context, _ ent.Query) error {
		return systemAdminCheck(ctx)
	})
}

// systemAdminCheck checks if the user is a system admin and returns an error if not
// it uses the context, instead of checking the authz client directly
// this value will be set my the auth middleware
func systemAdminCheck(ctx context.Context) error {
	if auth.HasInLineageContextCaller(ctx, auth.CapSystemAdmin) {
		return privacy.Allow
	}

	// if not a system admin, skip to the next rule
	return privacy.Skip
}
