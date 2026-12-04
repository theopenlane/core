package enrichment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/v2/internal/integrations/definitions/objectstore"
	"github.com/theopenlane/core/v2/internal/integrations/types"
)

// Store reads and writes cached documents by object key
type Store interface {
	// Read returns the document under the key, found is false when there is none
	Read(ctx context.Context, key string) (document json.RawMessage, found bool, err error)
	// Write stores the document under the key
	Write(ctx context.Context, key string, document any) error
}

// ObjectStore returns the store keeping documents in the objectstore runtime bucket, shared by every replica and
// organization, so only public source data belongs in it
func ObjectStore(services types.RuntimeServices) Store {
	return objectStore{services: services}
}

// objectStore runs the objectstore runtime read and write operations
type objectStore struct {
	// services runs the objectstore runtime operations
	services types.RuntimeServices
}

// Read implements Store
func (s objectStore) Read(ctx context.Context, key string) (json.RawMessage, bool, error) {
	config, err := json.Marshal(objectstore.ReadObject{Key: key})
	if err != nil {
		return nil, false, err
	}

	response, err := s.services.ExecuteRuntimeOperation(ctx, objectstore.DefinitionID.ID(), objectstore.ReadObjectOp.Name(), config)
	if err != nil {
		return nil, false, err
	}

	var result objectstore.ReadObjectResult
	if err := json.Unmarshal(response, &result); err != nil {
		return nil, false, err
	}

	return result.Content, result.Found, nil
}

// Write implements Store
func (s objectStore) Write(ctx context.Context, key string, document any) error {
	config, err := json.Marshal(objectstore.WriteObject{Key: key, Content: document})
	if err != nil {
		return err
	}

	_, err = s.services.ExecuteRuntimeOperation(ctx, objectstore.DefinitionID.ID(), objectstore.WriteObjectOp.Name(), config)

	return err
}

// cacheEntry is one cached lookup, including lookups the source had no record for
type cacheEntry[Record any] struct {
	// FetchedAt is when the record was looked up
	FetchedAt time.Time `json:"fetched_at"`
	// Found reports whether the source had the record
	Found bool `json:"found"`
	// Record is the record when found
	Record Record `json:"record,omitzero"`
}

// fresh reports whether the entry is still within its TTL
func (e cacheEntry[Record]) fresh(now time.Time, opts Options) bool {
	ttl := opts.FoundTTL
	if !e.Found {
		ttl = opts.MissingTTL
	}

	return now.Sub(e.FetchedAt) < ttl
}

// recordCache keeps lookups in a store and turns itself off for the run once the store fails
type recordCache[Record any] struct {
	// store holds the cached documents
	store Store
	// opts carries the cache prefix and TTLs
	opts Options
	// disabled is set once a store operation fails so the run stops retrying it
	disabled bool
}

// get returns the cached lookup for the key when one is present and fresh
func (c *recordCache[Record]) get(ctx context.Context, key string, now time.Time) (cacheEntry[Record], bool) {
	if c.disabled {
		return cacheEntry[Record]{}, false
	}

	document, found, err := c.store.Read(ctx, c.objectKey(key))
	if err != nil {
		c.disable(ctx, err)

		return cacheEntry[Record]{}, false
	}

	if !found {
		return cacheEntry[Record]{}, false
	}

	var entry cacheEntry[Record]
	if err := json.Unmarshal(document, &entry); err != nil || !entry.fresh(now, c.opts) {
		return cacheEntry[Record]{}, false
	}

	return entry, true
}

// put stores a lookup for the key
func (c *recordCache[Record]) put(ctx context.Context, key string, entry cacheEntry[Record]) {
	if c.disabled {
		return
	}

	if err := c.store.Write(ctx, c.objectKey(key), entry); err != nil {
		c.disable(ctx, err)
	}
}

// objectKey is the object name the key's lookup is cached under, hashing the key so any key is a safe name under the prefix
func (c *recordCache[Record]) objectKey(key string) string {
	sum := sha256.Sum256([]byte(key))

	return c.opts.CachePrefix + hex.EncodeToString(sum[:]) + ".json"
}

// disable turns the cache off for the rest of the run
func (c *recordCache[Record]) disable(ctx context.Context, err error) {
	logx.FromContext(ctx).Warn().Err(err).Str("enricher", c.opts.Name).Msg("enrichment: cache unavailable, looking records up directly")

	c.disabled = true
}
