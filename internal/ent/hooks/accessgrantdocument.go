package hooks

import (
	"context"

	"entgo.io/ent"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrantdocument"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/hooks/contextx"
)

// HookAccessGrantDocument validates a document added to an access grant and syncs the tuples of the grant when its documents change
func HookAccessGrantDocument() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.AccessGrantDocumentFunc(func(ctx context.Context, m *generated.AccessGrantDocumentMutation) (generated.Value, error) {
			if contextx.IsAccessGrantDocumentBatch(ctx) {
				return next.Mutate(ctx, m)
			}

			grantIDs, err := accessGrantIDsFromDocumentMutation(ctx, m)
			if err != nil {
				return nil, err
			}

			before, err := loadAccessGrants(ctx, m.Client(), grantIDs)
			if err != nil {
				return nil, err
			}

			if m.Op().Is(ent.OpCreate) {
				docID, _ := m.TrustCenterDocID()
				trustCenterID := lo.FirstOrEmpty(lo.Map(before, func(g *generated.AccessGrant, _ int) string { return g.TrustCenterID }))

				if err := checkGrantableDocuments(ctx, m.Client(), trustCenterID, []string{docID}); err != nil {
					return nil, err
				}
			}

			v, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			if m.Op().Is(ent.OpCreate) {
				if err := settleAccessGrantDocuments(ctx, m.Client(), grantIDs); err != nil {
					return nil, err
				}
			}

			after, err := loadAccessGrants(ctx, m.Client(), grantIDs)
			if err != nil {
				return nil, err
			}

			if err := syncAccessGrantTuples(ctx, &m.Authz, before, after); err != nil {
				return nil, err
			}

			return v, nil
		})
	}, ent.OpCreate|ent.OpDelete|ent.OpDeleteOne)
}

// accessGrantIDsFromDocumentMutation returns the access grants whose documents the mutation adds or removes
func accessGrantIDsFromDocumentMutation(ctx context.Context, m *generated.AccessGrantDocumentMutation) ([]string, error) {
	if m.Op().Is(ent.OpCreate) {
		grantID, _ := m.AccessGrantID()

		return []string{grantID}, nil
	}

	ids, err := getMutationIDs(ctx, m)
	if err != nil {
		return nil, err
	}

	grantIDs, err := m.Client().AccessGrantDocument.Query().
		Where(accessgrantdocument.IDIn(ids...)).
		Select(accessgrantdocument.FieldAccessGrantID).
		Strings(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grants of removed documents")

		return nil, err
	}

	return lo.Uniq(grantIDs), nil
}

// AddAccessGrantDocuments adds the documents to the access grant, one row for each document it does not already name
func AddAccessGrantDocuments(ctx context.Context, client *generated.Client, grantID string, docIDs []string) error {
	if len(docIDs) == 0 {
		return nil
	}

	held, err := client.AccessGrantDocument.Query().
		Where(accessgrantdocument.AccessGrantID(grantID), accessgrantdocument.TrustCenterDocIDIn(docIDs...)).
		Select(accessgrantdocument.FieldTrustCenterDocID).
		Strings(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grant documents")

		return err
	}

	added := lo.Without(lo.Uniq(docIDs), held...)
	if len(added) == 0 {
		return nil
	}

	grantIDs := []string{grantID}

	before, err := loadAccessGrants(ctx, client, grantIDs)
	if err != nil {
		return err
	}

	trustCenterID := lo.FirstOrEmpty(lo.Map(before, func(g *generated.AccessGrant, _ int) string { return g.TrustCenterID }))

	if err := checkGrantableDocuments(ctx, client, trustCenterID, added); err != nil {
		return err
	}

	builders := lo.Map(added, func(docID string, _ int) *generated.AccessGrantDocumentCreate {
		return client.AccessGrantDocument.Create().SetAccessGrantID(grantID).SetTrustCenterDocID(docID)
	})

	if err := client.AccessGrantDocument.CreateBulk(builders...).Exec(contextx.WithAccessGrantDocumentBatch(auth.WithInternalOperationContext(ctx))); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to add access grant documents")

		return err
	}

	// documents added to an active grant are approved with it
	if err := approveAccessGrantDocuments(ctx, client,
		accessgrantdocument.AccessGrantID(grantID),
		accessgrantdocument.TrustCenterDocIDIn(added...),
		accessgrantdocument.HasAccessGrantWith(accessgrant.StatusEQ(enums.AccessGrantStatusActive)),
	); err != nil {
		return err
	}

	if err := settleAccessGrantDocuments(ctx, client, grantIDs); err != nil {
		return err
	}

	after, err := loadAccessGrants(ctx, client, grantIDs)
	if err != nil {
		return err
	}

	return syncAccessGrantTuples(ctx, &client.Authz, before, after)
}

// RemoveAccessGrantDocuments removes the documents from the access grant
func RemoveAccessGrantDocuments(ctx context.Context, client *generated.Client, grantID string, docIDs []string) error {
	if len(docIDs) == 0 {
		return nil
	}

	if _, err := client.AccessGrantDocument.Delete().
		Where(accessgrantdocument.AccessGrantID(grantID), accessgrantdocument.TrustCenterDocIDIn(docIDs...)).
		Exec(auth.WithInternalOperationContext(ctx)); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to remove access grant documents")

		return err
	}

	return nil
}
