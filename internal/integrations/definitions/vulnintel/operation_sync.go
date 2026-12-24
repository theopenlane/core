package vulnintel

import (
	"context"
	"encoding/json"

	"github.com/theopenlane/core/v2/internal/integrations/definitions/objectstore"
	"github.com/theopenlane/core/v2/internal/integrations/providerkit"
	"github.com/theopenlane/core/v2/internal/integrations/types"
)

// OSVSync configures one OSV mirror sync cycle
type OSVSync struct {
	// MaxRecords caps the records the cycle writes, defaulting to 5000
	MaxRecords int `json:"maxRecords,omitempty"`
}

// OSVSyncOp is the scheduled operation that seeds the OSV mirror and then keeps it current
// it resumes from its last position, so its cadence does not matter
var OSVSyncOp = types.OperationPayloadOf[OSVSync]().
	HandlesRequest(runOSVSync).
	Policy(types.ExecutionPolicy{Scheduled: true, SkipRunRecord: true}).
	CustomerSelectable(false).
	SkipDefaultLookback()

// runOSVSync runs one sync cycle and encodes the refreshed count for adaptive scheduling
func runOSVSync(ctx context.Context, req types.OperationRequest, cfg OSVSync) (json.RawMessage, error) {
	syncer, err := newOSVSyncer(osvMirror{store: objectstore.NewRuntimeBucket(req.Services)}, cfg.MaxRecords)
	if err != nil {
		return nil, err
	}

	written, err := syncer.run(ctx)
	if err != nil {
		return nil, err
	}

	return providerkit.EncodeResult(types.ScheduledCycleResult{Processed: written}, ErrResultEncode)
}
