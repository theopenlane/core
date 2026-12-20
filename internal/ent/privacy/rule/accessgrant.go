package rule

import (
	"context"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrantdocument"
	"github.com/theopenlane/core/v2/internal/ent/generated/privacy"
)

// FilterAccessGrantDocuments limits a query to the documents of access grants the caller can view
func FilterAccessGrantDocuments() privacy.QueryRule {
	return privacy.AccessGrantDocumentQueryRuleFunc(func(ctx context.Context, q *generated.AccessGrantDocumentQuery) error {
		if auth.IsTrustCenterFromContext(ctx) {
			return privacy.Denyf("anonymous users cannot view access grants")
		}

		grantIDs, err := generated.FromContext(ctx).AccessGrant.Query().IDs(ctx)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to load viewable access grants")

			return err
		}

		q.Where(accessgrantdocument.AccessGrantIDIn(grantIDs...))

		return privacy.Skip
	})
}
