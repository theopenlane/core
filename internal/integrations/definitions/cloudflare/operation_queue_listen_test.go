//go:build test

package cloudflare

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/theopenlane/core/v2/pkg/gala"
)

// testQueueID is the queue the listen tests pull from
const testQueueID = "queue-1"

// testListen is the settings the listen tests use
var testListen = QueueListen{BatchSize: 100, MaxBatches: 10, VisibilityTimeout: 120, RetryDelay: 300}

// errTestEmitFailed is the failure the test emitter reports
var errTestEmitFailed = errors.New("emit failed")

// testQueueBody is the body the listener tests decode
type testQueueBody struct {
	// N is the decoded value
	N int `json:"n"`
}

// testQueueMessage is one message the mock queue delivers
type testQueueMessage struct {
	// ID is the message id
	ID string `json:"id"`
	// LeaseID is the message lease
	LeaseID string `json:"lease_id"`
	// Body is the delivered body
	Body string `json:"body"`
	// Attempts is the delivery count
	Attempts int `json:"attempts"`
	// Metadata carries the content type
	Metadata map[string]string `json:"metadata"`
}

// testQueueAck is the acknowledge request body
type testQueueAck struct {
	// Acks are the acknowledged leases
	Acks []struct {
		// LeaseID is the acknowledged lease
		LeaseID string `json:"lease_id"`
	} `json:"acks"`
	// Retries are the retried leases
	Retries []struct {
		// LeaseID is the retried lease
		LeaseID string `json:"lease_id"`
		// DelaySeconds is the retry delay
		DelaySeconds float64 `json:"delay_seconds"`
	} `json:"retries"`
}

// testQueue mocks the Queues pull and acknowledge endpoints
type testQueue struct {
	// batches are the batches delivered in order
	batches [][]testQueueMessage
	// endless delivers the first batch on every pull
	endless bool
	// pullStatus is the pull endpoint status
	pullStatus int
	// ackStatus is the acknowledge endpoint status
	ackStatus int
	// pulls counts the pull requests
	pulls int
	// acks holds the acknowledge requests
	acks []testQueueAck
}

// ServeHTTP answers the pull and acknowledge endpoints
func (q *testQueue) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch {
	case strings.HasSuffix(req.URL.Path, "/queues/"+testQueueID+"/messages/pull"):
		q.pulls++

		if q.pullStatus != http.StatusOK {
			w.WriteHeader(q.pullStatus)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": q.pullStatus, "message": http.StatusText(q.pullStatus)}}})

			return
		}

		messages := []testQueueMessage{}

		switch {
		case q.endless:
			messages = q.batches[0]
		case q.pulls <= len(q.batches):
			messages = q.batches[q.pulls-1]
		}

		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "errors": []any{}, "messages": []any{}, "result": map[string]any{"messages": messages}})
	case strings.HasSuffix(req.URL.Path, "/queues/"+testQueueID+"/messages/ack"):
		var ack testQueueAck

		_ = json.NewDecoder(req.Body).Decode(&ack)
		q.acks = append(q.acks, ack)

		if q.ackStatus != http.StatusOK {
			w.WriteHeader(q.ackStatus)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": q.ackStatus, "message": http.StatusText(q.ackStatus)}}})

			return
		}

		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "errors": []any{}, "messages": []any{}, "result": map[string]any{"ackCount": len(ack.Acks), "retryCount": len(ack.Retries)}})
	default:
		http.NotFound(w, req)
	}
}

// jsonQueueMessage builds a json message
func jsonQueueMessage(id, body string) testQueueMessage {
	return testQueueMessage{
		ID:       id,
		LeaseID:  "lease-" + id,
		Body:     base64.StdEncoding.EncodeToString([]byte(body)),
		Attempts: 1,
		Metadata: map[string]string{queueContentTypeMetadataKey: "json"},
	}
}

// TestListenQueue covers one listen cycle against a mock queue
func TestListenQueue(t *testing.T) {
	rejected := `{"reject":true}`

	tests := []struct {
		name          string
		queue         *testQueue
		wantProcessed int
		wantErr       error
		wantPulls     int
		wantEmitted   []QueueMessage
		wantAcks      [][]string
		wantRetries   [][]string
	}{
		{
			name:      "empty queue pulls once and acknowledges nothing",
			queue:     &testQueue{pullStatus: http.StatusOK, ackStatus: http.StatusOK},
			wantPulls: 1,
		},
		{
			name: "emitted messages are acknowledged, the rest handed back and the cycle ends",
			queue: &testQueue{
				pullStatus: http.StatusOK,
				ackStatus:  http.StatusOK,
				batches: [][]testQueueMessage{{
					jsonQueueMessage("ok", `{"n":1}`),
					jsonQueueMessage("rejected", rejected),
					{ID: "malformed", LeaseID: "lease-malformed", Body: "%not-base64%", Attempts: 2, Metadata: map[string]string{queueContentTypeMetadataKey: "json"}},
					{ID: "text", LeaseID: "lease-text", Body: `{"n":2}`, Attempts: 3, Metadata: map[string]string{queueContentTypeMetadataKey: queueContentTypeText}},
					{ID: "plain", LeaseID: "lease-plain", Body: "plain", Attempts: 1, Metadata: map[string]string{queueContentTypeMetadataKey: queueContentTypeText}},
				}},
			},
			wantProcessed: 2,
			wantPulls:     1,
			wantEmitted: []QueueMessage{
				{QueueID: testQueueID, ID: "ok", Attempts: 1, Body: json.RawMessage(`{"n":1}`)},
				{QueueID: testQueueID, ID: "rejected", Attempts: 1, Body: json.RawMessage(rejected)},
				{QueueID: testQueueID, ID: "text", Attempts: 3, Body: json.RawMessage(`{"n":2}`)},
			},
			wantAcks:    [][]string{{"lease-ok", "lease-text"}},
			wantRetries: [][]string{{"lease-rejected", "lease-malformed", "lease-plain"}},
		},
		{
			name: "later batches are pulled until the queue is empty",
			queue: &testQueue{
				pullStatus: http.StatusOK,
				ackStatus:  http.StatusOK,
				batches: [][]testQueueMessage{
					{jsonQueueMessage("a", `{"n":1}`)},
					{jsonQueueMessage("b", `{"n":2}`)},
				},
			},
			wantProcessed: 2,
			wantPulls:     3,
			wantEmitted: []QueueMessage{
				{QueueID: testQueueID, ID: "a", Attempts: 1, Body: json.RawMessage(`{"n":1}`)},
				{QueueID: testQueueID, ID: "b", Attempts: 1, Body: json.RawMessage(`{"n":2}`)},
			},
			wantAcks:    [][]string{{"lease-a"}, {"lease-b"}},
			wantRetries: [][]string{{}, {}},
		},
		{
			name: "a backlog is left to the next cycle once the batch budget is spent",
			queue: &testQueue{
				pullStatus: http.StatusOK,
				ackStatus:  http.StatusOK,
				endless:    true,
				batches:    [][]testQueueMessage{{jsonQueueMessage("ok", `{"n":1}`)}},
			},
			wantProcessed: testListen.MaxBatches,
			wantPulls:     testListen.MaxBatches,
			wantEmitted:   slices.Repeat([]QueueMessage{{QueueID: testQueueID, ID: "ok", Attempts: 1, Body: json.RawMessage(`{"n":1}`)}}, testListen.MaxBatches),
		},
		{
			name:      "pull failure fails the cycle",
			queue:     &testQueue{pullStatus: http.StatusInternalServerError, ackStatus: http.StatusOK},
			wantErr:   ErrQueuePullFailed,
			wantPulls: 1,
		},
		{
			name: "acknowledge failure fails the cycle and counts nothing",
			queue: &testQueue{
				pullStatus: http.StatusOK,
				ackStatus:  http.StatusInternalServerError,
				batches:    [][]testQueueMessage{{jsonQueueMessage("ok", `{"n":1}`)}},
			},
			wantErr:     ErrQueueAckFailed,
			wantPulls:   1,
			wantEmitted: []QueueMessage{{QueueID: testQueueID, ID: "ok", Attempts: 1, Body: json.RawMessage(`{"n":1}`)}},
			wantAcks:    [][]string{{"lease-ok"}},
			wantRetries: [][]string{{}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.queue)
			defer server.Close()

			var emitted []QueueMessage

			emit := func(_ context.Context, message QueueMessage) error {
				emitted = append(emitted, message)

				if string(message.Body) == rejected {
					return errTestEmitFailed
				}

				return nil
			}

			processed, err := testListen.pull(context.Background(), mockCloudflareClient(server.URL+"/"), testQueueID, emit)

			switch {
			case tc.wantErr != nil:
				assert.ErrorIs(t, err, tc.wantErr)
			default:
				assert.NilError(t, err)
			}

			assert.Equal(t, processed, tc.wantProcessed)
			assert.Equal(t, tc.queue.pulls, tc.wantPulls)
			assert.DeepEqual(t, emitted, tc.wantEmitted)

			if tc.queue.endless {
				assert.Equal(t, len(tc.queue.acks), testListen.MaxBatches)

				return
			}

			assert.Equal(t, len(tc.queue.acks), len(tc.wantAcks))

			for i, ack := range tc.queue.acks {
				acked := make([]string, 0, len(ack.Acks))
				for _, entry := range ack.Acks {
					acked = append(acked, entry.LeaseID)
				}

				retried := make([]string, 0, len(ack.Retries))
				for _, entry := range ack.Retries {
					retried = append(retried, entry.LeaseID)

					assert.Equal(t, entry.DelaySeconds, float64(testListen.RetryDelay))
				}

				assert.DeepEqual(t, acked, tc.wantAcks[i])
				assert.DeepEqual(t, retried, tc.wantRetries[i])
			}
		})
	}
}

// TestQueueTopic covers topic and key derivation of a message
func TestQueueTopic(t *testing.T) {
	topic := QueueTopic(testQueueID)
	message := QueueMessage{QueueID: testQueueID, ID: "message-1", Attempts: 1, Body: json.RawMessage(`{"n":1}`)}
	redelivered := QueueMessage{QueueID: testQueueID, ID: "message-1", Attempts: 2, Body: json.RawMessage(`{"n":1}`)}

	assert.Assert(t, topic.Name != QueueTopic("other-queue").Name)
	assert.Assert(t, strings.HasPrefix(string(topic.Name), string(DefinitionID.OperationTopic(QueueListenOp.Name()))))
	assert.Equal(t, topic.UniqueKey(message), topic.UniqueKey(redelivered))
	assert.Assert(t, topic.UniqueKey(message) != topic.UniqueKey(QueueMessage{QueueID: testQueueID, ID: "message-2"}))
	assert.Assert(t, topic.UniqueKey(message) != topic.UniqueKey(QueueMessage{QueueID: "other-queue", ID: "message-1"}))
}

// TestListenRun covers which queues one cycle pulls
func TestListenRun(t *testing.T) {
	tests := []struct {
		name          string
		listened      bool
		queue         *testQueue
		wantProcessed int
		wantErr       error
		wantPulls     int
		wantHandled   []testQueueBody
	}{
		{
			name:  "a queue without a listener is not pulled",
			queue: &testQueue{pullStatus: http.StatusOK, ackStatus: http.StatusOK, batches: [][]testQueueMessage{{jsonQueueMessage("a", `{"n":1}`)}}},
		},
		{
			name:          "a listened queue is pulled and its messages reach the listener",
			listened:      true,
			queue:         &testQueue{pullStatus: http.StatusOK, ackStatus: http.StatusOK, batches: [][]testQueueMessage{{jsonQueueMessage("a", `{"n":1}`)}}},
			wantProcessed: 1,
			wantPulls:     2,
			wantHandled:   []testQueueBody{{N: 1}},
		},
		{
			name:      "a pull failure fails the cycle",
			listened:  true,
			queue:     &testQueue{pullStatus: http.StatusInternalServerError, ackStatus: http.StatusOK},
			wantErr:   ErrQueuePullFailed,
			wantPulls: 1,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.queue)
			defer server.Close()

			runtime, err := gala.NewGala(context.Background(), gala.Config{DispatchMode: gala.DispatchModeInMemory, WorkerCount: 1})
			assert.NilError(t, err)

			defer runtime.Close()

			var (
				mu      sync.Mutex
				handled []testQueueBody
			)

			if tc.listened {
				_, err = gala.Register(runtime, QueueListener[testQueueBody]{
					QueueID: testQueueID,
					Handle: func(_ gala.HandlerContext, body testQueueBody) error {
						mu.Lock()
						defer mu.Unlock()

						handled = append(handled, body)

						return nil
					},
				})
				assert.NilError(t, err)
			}

			processed, err := testListen.run(context.Background(), mockCloudflareClient(server.URL+"/"), runtime)

			switch {
			case tc.wantErr != nil:
				assert.ErrorIs(t, err, tc.wantErr)
			default:
				assert.NilError(t, err)
			}

			assert.NilError(t, runtime.WaitIdle(context.Background()))

			mu.Lock()
			defer mu.Unlock()

			assert.Equal(t, processed, tc.wantProcessed)
			assert.Equal(t, tc.queue.pulls, tc.wantPulls)
			assert.DeepEqual(t, handled, tc.wantHandled)
		})
	}
}

// TestQueueListenerDefinition covers decoding and the errors a listener does not retry
func TestQueueListenerDefinition(t *testing.T) {
	var handled []testQueueBody

	listener := QueueListener[testQueueBody]{
		QueueID: testQueueID,
		Handle: func(_ gala.HandlerContext, body testQueueBody) error {
			handled = append(handled, body)

			return nil
		},
	}

	definition := listener.definition()

	assert.Equal(t, definition.Topic.Name, QueueTopic(testQueueID).Name)
	assert.NilError(t, definition.Handle(gala.HandlerContext{}, QueueMessage{Body: json.RawMessage(`{"n":1}`)}))
	assert.DeepEqual(t, handled, []testQueueBody{{N: 1}})

	undecodable := QueueMessage{Body: json.RawMessage(`"text"`)}

	err := definition.Handle(gala.HandlerContext{}, undecodable)
	assert.ErrorIs(t, err, ErrQueueMessageDecode)
	assert.Equal(t, len(handled), 1)
	assert.Assert(t, definition.Cancel(context.Background(), undecodable, err))
	assert.Assert(t, !definition.Cancel(context.Background(), undecodable, errTestEmitFailed))

	listener.Cancel = func(err error) bool { return errors.Is(err, errTestEmitFailed) }

	assert.Assert(t, listener.definition().Cancel(context.Background(), undecodable, errTestEmitFailed))
}
