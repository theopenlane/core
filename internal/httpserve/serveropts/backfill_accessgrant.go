package serveropts

import (
	"context"
	"errors"

	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/common/enums"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterdoc"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenterndarequest"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
)

const (
	// accessGrantBackfillName identifies the routine that moves signed nda requests to access grants
	accessGrantBackfillName = "access_grants"
	// accessGrantBackfillVersion is the version of the access grant backfill, change it to run the routine again
	accessGrantBackfillVersion = "v1"
)

// BackfillAccessGrants writes the grant flags of every document, then converts signed nda requests to access grants
func BackfillAccessGrants(ctx context.Context, client *ent.Client) error {
	if err := backfillDocumentGrantFlags(ctx, client); err != nil {
		return err
	}

	return backfillSignedNDARequests(ctx, client)
}

// backfillDocumentGrantFlags writes the grant flags of every document from its visibility and approval method
func backfillDocumentGrantFlags(ctx context.Context, client *ent.Client) error {
	lastID := ""

	for {
		docs, err := client.TrustCenterDoc.Query().
			Where(trustcenterdoc.IDGT(lastID)).
			Order(trustcenterdoc.ByID()).
			Limit(backfillBatchSize).
			Select(trustcenterdoc.FieldID, trustcenterdoc.FieldVisibility, trustcenterdoc.FieldApprovalMethod).
			All(ctx)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("backfill: failed to load trust center docs")

			return err
		}

		if len(docs) == 0 {
			return nil
		}

		var writes, deletes []fgax.TupleKey

		for _, doc := range docs {
			docWrites, docDeletes := hooks.TrustCenterDocGrantTuples(doc)
			writes = append(writes, docWrites...)
			deletes = append(deletes, docDeletes...)
		}

		if _, err := client.Authz.WriteTupleKeys(ctx, writes, deletes); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("backfill: failed to write trust center doc grant flags")

			return err
		}

		lastID = docs[len(docs)-1].ID
	}
}

// backfillSignedNDARequests converts every signed nda request without an access grant, failures are collected and returned
func backfillSignedNDARequests(ctx context.Context, client *ent.Client) error {
	var errs []error

	lastID := ""

	for {
		requests, err := client.TrustCenterNDARequest.Query().
			Where(
				trustcenterndarequest.IDGT(lastID),
				trustcenterndarequest.StatusEQ(enums.TrustCenterNDARequestStatusSigned),
				trustcenterndarequest.AccessGrantIDIsNil(),
			).
			WithTrustCenterDocs(func(q *ent.TrustCenterDocQuery) {
				q.Select(trustcenterdoc.FieldID)
			}).
			Order(trustcenterndarequest.ByID()).
			Limit(backfillBatchSize).
			All(ctx)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("backfill: failed to load signed nda requests")

			return err
		}

		if len(requests) == 0 {
			return errors.Join(errs...)
		}

		for _, request := range requests {
			if err := hooks.ConvertSignedNDARequest(ctx, client, request); err != nil {
				errs = append(errs, err)
			}
		}

		lastID = requests[len(requests)-1].ID
	}
}
