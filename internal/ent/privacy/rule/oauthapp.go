package rule

import (
	"context"
	"strings"

	"entgo.io/ent"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/common/enums"
	fgamodel "github.com/theopenlane/core/v2/fga/model"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/intercept"
	"github.com/theopenlane/core/v2/internal/ent/generated/privacy"
	"github.com/theopenlane/core/v2/internal/oauthserver"
)

// DenyIfReadOnlyOAuthApp denies every mutation made by an installed application granted read-only access
func DenyIfReadOnlyOAuthApp() privacy.MutationRule {
	return privacy.MutationRuleFunc(func(ctx context.Context, _ ent.Mutation) error {
		if g, ok := oauthserver.CallerGrantFromContext(ctx); ok && g.Access != enums.OAuthAccessLevelWrite {
			return privacy.Denyf("%w", ErrOAuthAppReadOnly)
		}

		return privacy.Skip
	})
}

// DenyIfOAuthAppMissingMutationScope denies a personal connection's mutation unless its scopes cover the object type
func DenyIfOAuthAppMissingMutationScope() privacy.MutationRule {
	return privacy.MutationRuleFunc(func(ctx context.Context, m ent.Mutation) error {
		g, ok := oauthserver.CallerGrantFromContext(ctx)
		if !ok || !g.WriteLimited() {
			return privacy.Skip
		}

		op := m.Op()

		return checkOAuthAppScope(ctx, g, scopedRelation(strings.TrimSuffix(m.Type(), "History"), "", &op))
	})
}

// DenyIfOAuthAppMissingReadScope denies a personal connection's query unless its scopes cover the object type
func DenyIfOAuthAppMissingReadScope() privacy.QueryRule {
	return privacy.QueryRuleFunc(func(ctx context.Context, q generated.Query) error {
		g, ok := oauthserver.CallerGrantFromContext(ctx)
		if !ok || !g.ReadLimited() {
			return privacy.Skip
		}

		query, err := intercept.NewQuery(q)
		if err != nil {
			return err
		}

		// membership types have their own scopes, so use the type as is rather than GetFGAObjectType
		objectType := strings.TrimSuffix(query.Type(), "History")

		// organizations are needed for every request, like CheckSubjectScope
		if objectType == generated.TypeOrganization {
			return privacy.Skip
		}

		// users have no scope, the user interceptor limits reads to the caller and their org's members
		if query.Type() == generated.TypeUser {
			return privacy.Skip
		}

		return checkOAuthAppScope(ctx, g, scopedRelation(objectType, fgax.CanView, nil))
	})
}

// checkOAuthAppScope denies unless the grant's service subject holds relation on the organization
// a relation outside the scope model can't be granted, so it always denies
func checkOAuthAppScope(ctx context.Context, g oauthserver.CallerGrant, relation string) error {
	scopeSet, err := fgamodel.DefaultServiceScopeSet()
	if err != nil {
		return err
	}

	if _, ok := scopeSet[relation]; !ok {
		return privacy.Denyf("%w: %s", ErrOAuthAppScopeMissing, relation)
	}

	orgID, err := auth.GetOrganizationIDFromContext(ctx)
	if err != nil {
		return err
	}

	allowed, err := checkOrgScope(ctx, g.ID, auth.ServiceSubjectType, relation, orgID)
	if err != nil {
		return err
	}

	if !allowed {
		return privacy.Denyf("%w: %s", ErrOAuthAppScopeMissing, relation)
	}

	return privacy.Skip
}

// DenyIfOAuthApp denies mutations made by any installed application, for schemas marked with policy.WithDenyAppMutations or policy.WithDenyOAuthApp
func DenyIfOAuthApp() privacy.MutationRule {
	return privacy.MutationRuleFunc(func(ctx context.Context, _ ent.Mutation) error {
		return denyOAuthApp(ctx)
	})
}

// DenyIfOAuthAppQuery denies queries made by any installed application, for schemas applications have no reason to read
func DenyIfOAuthAppQuery() privacy.QueryRule {
	return privacy.QueryRuleFunc(func(ctx context.Context, _ generated.Query) error {
		return denyOAuthApp(ctx)
	})
}

// denyOAuthApp denies any request made by an installed application, internal requests are skipped
func denyOAuthApp(ctx context.Context) error {
	if auth.IsInternalRequest(ctx) {
		return privacy.Skip
	}

	if _, ok := oauthserver.CallerGrantFromContext(ctx); ok {
		return privacy.Denyf("%w", ErrOAuthAppNotAllowed)
	}

	return privacy.Skip
}
