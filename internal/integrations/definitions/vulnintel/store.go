package vulnintel

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/theopenlane/utils/jsonx"

	"github.com/theopenlane/core/v2/internal/integrations/definitions/objectstore"
	"github.com/theopenlane/core/v2/internal/integrations/types"
)

// bucketStore reads and writes documents by object key
type bucketStore interface {
	// Read returns the document under the key, found is false when there is none
	Read(ctx context.Context, key string) (document json.RawMessage, found bool, err error)
	// Write stores the document under the key
	Write(ctx context.Context, key string, document any) error
}

// runtimeBucket returns the store keeping documents in the objectstore runtime bucket, shared by every replica and
// organization, so only public source data belongs in it
func runtimeBucket(services types.RuntimeServices) bucketStore {
	return objectStore{services: services}
}

// objectStore runs the objectstore runtime read and write operations
type objectStore struct {
	// services runs the objectstore runtime operations
	services types.RuntimeServices
}

// Read implements bucketStore
func (s objectStore) Read(ctx context.Context, key string) (json.RawMessage, bool, error) {
	config, err := json.Marshal(objectstore.ReadObject{Key: key})
	if err != nil {
		return nil, false, fmt.Errorf("%w: %s: %w", ErrMirrorRead, key, err)
	}

	response, err := s.services.ExecuteRuntimeOperation(ctx, objectstore.DefinitionID.ID(), objectstore.ReadObjectOp.Name(), config)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %s: %w", ErrMirrorRead, key, err)
	}

	result, err := jsonx.Decode[objectstore.ReadObjectResult](response)
	if err != nil {
		return nil, false, fmt.Errorf("%w: %s: %w", ErrMirrorRead, key, err)
	}

	return result.Content, result.Found, nil
}

// Write implements bucketStore
func (s objectStore) Write(ctx context.Context, key string, document any) error {
	config, err := json.Marshal(objectstore.WriteObject{Key: key, Content: document})
	if err != nil {
		return fmt.Errorf("%w: %s: %w", ErrMirrorWrite, key, err)
	}

	if _, err := s.services.ExecuteRuntimeOperation(ctx, objectstore.DefinitionID.ID(), objectstore.WriteObjectOp.Name(), config); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrMirrorWrite, key, err)
	}

	return nil
}
