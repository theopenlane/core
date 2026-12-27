package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	cf "github.com/cloudflare/cloudflare-go/v7"
	"github.com/cloudflare/cloudflare-go/v7/r2"

	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/logx"
)

// R2ObjectWrite writes a JSON document into an R2 bucket under a key
type R2ObjectWrite struct {
	// Bucket is the R2 bucket to write the document into
	Bucket string `json:"bucket" jsonschema:"required,title=Bucket,description=R2 bucket to write the document into"`
	// Key is the object key to write the document under
	Key string `json:"key" jsonschema:"required,title=Key,description=Object key to write the document under"`
	// Content is the JSON document to write
	Content json.RawMessage `json:"content" jsonschema:"required,title=Content,description=JSON document to write"`
}

// runR2ObjectWrite uploads the document to the bucket
func runR2ObjectWrite(ctx context.Context, _ types.OperationRequest, client *Client, cfg R2ObjectWrite) (json.RawMessage, error) {
	uploaded, err := client.R2.Buckets.Objects.Upload(ctx, cfg.Bucket, cfg.Key, bytes.NewReader(cfg.Content), r2.BucketObjectUploadParams{
		AccountID: cf.F(client.Config.AccountID),
	})
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("bucket", cfg.Bucket).Str("key", cfg.Key).Msg("cloudflare: r2 object upload failed")

		return nil, fmt.Errorf("%w: %w", ErrR2ObjectUploadFailed, err)
	}

	logx.FromContext(ctx).Info().Str("bucket", cfg.Bucket).Str("key", cfg.Key).Str("etag", uploaded.Etag).Msg("cloudflare: r2 object written")

	return nil, nil
}
