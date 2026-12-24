package objectstore

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/theopenlane/core/v2/internal/integrations/types"
)

// RuntimeBucket reads and writes documents in the platform-owned runtime bucket through the runtime read and write
// operations, the bucket is shared by every replica and organization so only public source data belongs in it
type RuntimeBucket struct {
	// services runs the runtime operations
	services types.RuntimeServices
}

// NewRuntimeBucket returns the runtime bucket client run through services
func NewRuntimeBucket(services types.RuntimeServices) RuntimeBucket {
	return RuntimeBucket{services: services}
}

// Read returns the document under the key, found is false when there is none
func (b RuntimeBucket) Read(ctx context.Context, key string) (json.RawMessage, bool, error) {
	result, err := types.RunRuntimeOperation[ReadObjectResult](ctx, b.services, DefinitionID, ReadObjectOp, ReadObject{Key: key})
	if err != nil {
		return nil, false, fmt.Errorf("%w: %s: %w", ErrRuntimeReadFailed, key, err)
	}

	return result.Content, result.Found, nil
}

// Write stores the document under the key
func (b RuntimeBucket) Write(ctx context.Context, key string, document any) error {
	if _, err := types.RunRuntimeOperation[WriteObjectResult](ctx, b.services, DefinitionID, WriteObjectOp, WriteObject{Key: key, Content: document}); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrRuntimeWriteFailed, key, err)
	}

	return nil
}
