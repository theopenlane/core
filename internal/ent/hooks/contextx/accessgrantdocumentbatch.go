package contextx

import (
	"context"

	utilsctx "github.com/theopenlane/utils/contextx"
)

// accessGrantDocumentBatchKey marks document creates the caller checks, settles and syncs as one batch
var accessGrantDocumentBatchKey = utilsctx.NewKey[bool]()

// WithAccessGrantDocumentBatch returns a new context that has the access grant document hook skip the creates
func WithAccessGrantDocumentBatch(ctx context.Context) context.Context {
	return accessGrantDocumentBatchKey.Set(ctx, true)
}

// IsAccessGrantDocumentBatch reports whether the document creates are handled as one batch
func IsAccessGrantDocumentBatch(ctx context.Context) bool {
	batch, _ := accessGrantDocumentBatchKey.Get(ctx)

	return batch
}
