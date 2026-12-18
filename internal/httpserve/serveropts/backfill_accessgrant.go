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

// BackfillAccessGrants gives every existing document its grant flags and then converts every signed
// nda request to an active access grant, so people who signed before access grants existed keep their
// access. Documents go first: a converted request loses its old tuple and depends on the flags
func BackfillAccessGrants(ctx context.Context, client *ent.Client) error {
	if err := backfillDocumentGrantFlags(ctx, client); err != nil {
		return err
	}

	return backfillSignedNDARequests(ctx, client)
}

// backfillDocumentGrantFlags writes the grant flags of every document from its visibility and access setting
func backfillDocumentGrantFlags(ctx context.Context, client *ent.Client) error {
	lastID := ""

	for {
		docs, err := client.TrustCenterDoc.Query().
			Where(trustcenterdoc.IDGT(lastID)).
			Order(trustcenterdoc.ByID()).
			Limit(backfillBatchSize).
			Select(trustcenterdoc.FieldID, trustcenterdoc.FieldVisibility, trustcenterdoc.FieldAccessSetting).
			All(ctx)
		if err != nil {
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
			return err
		}

		lastID = docs[len(docs)-1].ID
	}
}

// backfillSignedNDARequests converts every signed nda request that has no access grant. A request that
// fails is logged and skipped so the rest are converted, the routine then fails and is retried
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
			return err
		}

		if len(requests) == 0 {
			return errors.Join(errs...)
		}

		for _, request := range requests {
			if err := hooks.ConvertSignedNDARequest(ctx, client, request); err != nil {
				logx.FromContext(ctx).Error().Err(err).Str("trust_center_nda_request_id", request.ID).Msg("backfill: failed to convert signed nda request to an access grant")

				errs = append(errs, err)
			}
		}

		lastID = requests[len(requests)-1].ID
	}
}
