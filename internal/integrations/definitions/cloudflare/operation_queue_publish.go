package cloudflare

import (
	"context"
	"encoding/json"
	"fmt"

	cf "github.com/cloudflare/cloudflare-go/v7"
	"github.com/cloudflare/cloudflare-go/v7/queues"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/v2/internal/integrations/types"
)

// QueuePublish is one message published to a Cloudflare Queue
type QueuePublish struct {
	// QueueID is the target queue
	QueueID string `json:"queue_id" jsonschema:"required,description=ID of the queue the message is published to"`
	// Message is the JSON document published
	Message json.RawMessage `json:"message" jsonschema:"required,description=JSON document the queue's consumers receive"`
}

// publishQueueMessage pushes the message to the queue as json
func publishQueueMessage(ctx context.Context, _ types.OperationRequest, client *Client, publish QueuePublish) (json.RawMessage, error) {
	if _, err := client.Queues.Messages.Push(ctx, publish.QueueID, queues.MessagePushParams{
		AccountID: cf.F(client.Config.AccountID),
		Body: queues.MessagePushParamsBodyMqQueueMessageJson{
			Body:        cf.F[any](publish.Message),
			ContentType: cf.F(queues.MessagePushParamsBodyMqQueueMessageJsonContentTypeJson),
		},
	}); err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("queue_id", publish.QueueID).Str("account_id", client.Config.AccountID).Msg("cloudflare: error pushing queue message")

		return nil, fmt.Errorf("%w: %w", ErrQueuePushFailed, err)
	}

	return nil, nil
}
