package cloudflare

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	cf "github.com/cloudflare/cloudflare-go/v7"
	"github.com/cloudflare/cloudflare-go/v7/queues"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/jsonx"

	"github.com/theopenlane/core/v2/internal/integrations/providerkit"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/gala"
)

const (
	// queueListenMinInterval is the shortest wait between cycles
	queueListenMinInterval = time.Minute
	// queueListenMaxInterval is the longest wait between cycles
	queueListenMaxInterval = 10 * time.Minute
	// queueContentTypeMetadataKey is the metadata key holding the content type
	queueContentTypeMetadataKey = "CF-Content-Type"
	// queueContentTypeText is the content type delivered undecoded
	queueContentTypeText = "text"
)

// QueueListen configures one listen cycle over the Cloudflare Queues that have a listener
type QueueListen struct {
	// BatchSize is the messages requested per pull
	BatchSize int `json:"batchsize" koanf:"batchsize" default:"100" jsonschema:"default=100,description=Messages requested per pull; the Queues API returns at most 100"`
	// MaxBatches is the batches pulled per queue per cycle
	MaxBatches int `json:"maxbatches" koanf:"maxbatches" default:"10" jsonschema:"default=10,description=Maximum batches pulled from one queue per cycle"`
	// VisibilityTimeout is the seconds a pulled batch stays leased
	VisibilityTimeout int `json:"visibilitytimeout" koanf:"visibilitytimeout" default:"120" jsonschema:"default=120,description=Seconds a pulled batch stays leased before the queue delivers it again"`
	// RetryDelay is the seconds a failed message is held back
	RetryDelay int `json:"retrydelay" koanf:"retrydelay" default:"300" jsonschema:"default=300,description=Seconds the queue holds back a message that could not be handed to its listeners"`
}

// QueueMessage is one message pulled from a Cloudflare Queue
type QueueMessage struct {
	// QueueID is the queue the message came from
	QueueID string `json:"queue_id" jsonschema:"required,description=ID of the queue the message was pulled from"`
	// ID is the message identifier
	ID string `json:"id" jsonschema:"required,description=Identifier Cloudflare assigned the message"`
	// Attempts is the delivery count
	Attempts int `json:"attempts" jsonschema:"description=Number of times Cloudflare had delivered the message when it was pulled"`
	// Body is the JSON document the producer sent
	Body json.RawMessage `json:"body" jsonschema:"required,description=JSON document the producer sent"`
}

// queueTopics returns the namespace of the per-queue topics
func queueTopics() gala.Namespace {
	return DefinitionID.OperationTopics().Child(QueueListenOp.Name())
}

// QueueTopic returns the topic carrying the messages of one queue
func QueueTopic(queueID string) gala.Topic[QueueMessage] {
	topics := queueTopics()

	return gala.Topic[QueueMessage]{
		Name: topics.Name(queueID),
		Kind: topics.Kind(),
		UniqueKey: func(message QueueMessage) string {
			return topics.Key(message.QueueID, message.ID)
		},
	}
}

// QueueListener registers a handler for the messages of one Cloudflare Queue decoded as T
type QueueListener[T any] struct {
	// QueueID is the queue to listen to
	QueueID string
	// Cancel classifies a handler error as terminal
	Cancel func(error) bool
	// Handle is invoked with each message
	Handle gala.Handler[T]
}

// Attach implements gala.Registration
func (l QueueListener[T]) Attach(g *gala.Gala) (gala.ListenerID, error) {
	return l.definition().Attach(g)
}

// definition returns the listener definition decoding each message as T
func (l QueueListener[T]) definition() gala.Definition[QueueMessage] {
	return gala.Definition[QueueMessage]{
		Topic: QueueTopic(l.QueueID),
		Name:  jsonx.SchemaID(jsonx.SchemaFrom[T]()),
		Cancel: func(_ context.Context, _ QueueMessage, err error) bool {
			return errors.Is(err, ErrQueueMessageDecode) || (l.Cancel != nil && l.Cancel(err))
		},
		Handle: func(hctx gala.HandlerContext, message QueueMessage) error {
			body, err := jsonx.Decode[T](message.Body)
			if err != nil {
				return fmt.Errorf("%w: %w", ErrQueueMessageDecode, err)
			}

			return l.Handle(hctx, body)
		},
	}
}

// queueListenHandler builds the listen handler
func queueListenHandler(defaults QueueListen) func(context.Context, types.OperationRequest, *Client, QueueListen) (json.RawMessage, error) {
	return func(ctx context.Context, request types.OperationRequest, client *Client, _ QueueListen) (json.RawMessage, error) {
		listen := defaults

		if err := jsonx.UnmarshalIfPresent(request.Config, &listen); err != nil {
			return nil, fmt.Errorf("%w: %w", types.ErrOperationConfigInvalid, err)
		}

		processed, err := listen.run(ctx, client, request.Services.Gala())
		if err != nil {
			return nil, err
		}

		return providerkit.EncodeResult(types.ScheduledCycleResult{Processed: processed}, ErrResultEncode)
	}
}

// run pulls every queue that has a listener and emits its messages
func (l QueueListen) run(ctx context.Context, client *Client, g *gala.Gala) (int, error) {
	var (
		processed int
		errs      error
	)

	for _, queueID := range g.ListenedSuffixes(queueTopics()) {
		topic := QueueTopic(queueID)

		count, err := l.pull(ctx, client, queueID, func(ctx context.Context, message QueueMessage) error {
			_, err := g.EmitWithHeaders(ctx, topic.Name, message, gala.Headers{UniqueOnce: true})

			return err
		})

		processed += count
		errs = errors.Join(errs, err)
	}

	return processed, errs
}

// pull emits batches from the queue and returns the number of messages acknowledged
func (l QueueListen) pull(ctx context.Context, client *Client, queueID string, emit func(context.Context, QueueMessage) error) (int, error) {
	processed := 0

	for range l.MaxBatches {
		batch, err := client.Queues.Messages.Pull(ctx, queueID, queues.MessagePullParams{
			AccountID:           cf.F(client.Config.AccountID),
			BatchSize:           cf.F(float64(l.BatchSize)),
			VisibilityTimeoutMs: cf.F(float64((time.Duration(l.VisibilityTimeout) * time.Second).Milliseconds())),
		})
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Str("queue_id", queueID).Str("account_id", client.Config.AccountID).Msg("cloudflare: error pulling queue messages")

			return processed, fmt.Errorf("%w: %w", ErrQueuePullFailed, err)
		}

		if len(batch.Messages) == 0 {
			break
		}

		acks := make([]queues.MessageAckParamsAck, 0, len(batch.Messages))
		retries := make([]queues.MessageAckParamsRetry, 0, len(batch.Messages))

		for _, message := range batch.Messages {
			body, err := queueMessageBody(message)
			if err == nil {
				err = emit(ctx, QueueMessage{QueueID: queueID, ID: message.ID, Attempts: int(message.Attempts), Body: body})
			}

			if err != nil {
				logx.FromContext(ctx).Warn().Err(err).Str("queue_id", queueID).Str("message_id", message.ID).Float64("attempts", message.Attempts).Msg("cloudflare: queue message not emitted, handing it back to the queue")

				retries = append(retries, queues.MessageAckParamsRetry{LeaseID: cf.F(message.LeaseID), DelaySeconds: cf.F(float64(l.RetryDelay))})

				continue
			}

			acks = append(acks, queues.MessageAckParamsAck{LeaseID: cf.F(message.LeaseID)})
		}

		if _, err := client.Queues.Messages.Ack(ctx, queueID, queues.MessageAckParams{
			AccountID: cf.F(client.Config.AccountID),
			Acks:      cf.F(acks),
			Retries:   cf.F(retries),
		}); err != nil {
			logx.FromContext(ctx).Error().Err(err).Str("queue_id", queueID).Str("account_id", client.Config.AccountID).Msg("cloudflare: error acknowledging queue messages")

			return processed, fmt.Errorf("%w: %w", ErrQueueAckFailed, err)
		}

		processed += len(acks)

		// stop while messages fail so an outage does not spend a delivery attempt on the whole backlog
		if len(retries) > 0 {
			break
		}
	}

	return processed, nil
}

// queueMessageBody returns the JSON document the producer sent
func queueMessageBody(message queues.MessagePullResponseMessage) (json.RawMessage, error) {
	metadata, _ := message.Metadata.(map[string]any)

	body := []byte(message.Body)

	if metadata[queueContentTypeMetadataKey] != queueContentTypeText {
		decoded, err := base64.StdEncoding.DecodeString(message.Body)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", ErrQueueMessageDecode, err)
		}

		body = decoded
	}

	if !json.Valid(body) {
		return nil, ErrQueueMessageDecode
	}

	return body, nil
}
