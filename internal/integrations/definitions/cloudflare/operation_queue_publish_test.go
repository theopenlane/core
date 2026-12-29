//go:build test

package cloudflare

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/theopenlane/core/v2/internal/integrations/types"
)

// testQueuePush is the push request body
type testQueuePush struct {
	// Body is the pushed message
	Body json.RawMessage `json:"body"`
	// ContentType is the pushed content type
	ContentType string `json:"content_type"`
}

// testPushQueue mocks the Queues push endpoint
type testPushQueue struct {
	// status is the push endpoint status
	status int
	// pushes holds the push requests
	pushes []testQueuePush
}

// ServeHTTP answers the push endpoint
func (q *testPushQueue) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	switch {
	case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/queues/"+testQueueID+"/messages"):
		var push testQueuePush

		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &push)
		q.pushes = append(q.pushes, push)

		if q.status != http.StatusOK {
			w.WriteHeader(q.status)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "errors": []map[string]any{{"code": q.status, "message": http.StatusText(q.status)}}})

			return
		}

		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "errors": []any{}, "messages": []any{}, "result": map[string]any{"metadata": map[string]any{}}})
	default:
		http.NotFound(w, req)
	}
}

// TestQueuePublishOp covers the publish operation against a mock queue
func TestQueuePublishOp(t *testing.T) {
	message := json.RawMessage(`{"n":1,"type":"example"}`)

	tests := []struct {
		name       string
		status     int
		wantErr    error
		wantPushes int
	}{
		{name: "message is pushed to the queue", status: http.StatusOK, wantPushes: 1},
		{name: "push failure is reported", status: http.StatusInternalServerError, wantErr: ErrQueuePushFailed, wantPushes: 1},
	}

	registration := QueuePublishOp.Handles(publishQueueMessage).Registration()

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			queue := &testPushQueue{status: tc.status}

			server := httptest.NewServer(queue)
			defer server.Close()

			config, err := json.Marshal(QueuePublish{QueueID: testQueueID, Message: message})
			assert.NilError(t, err)

			_, err = registration.Handle(context.Background(), types.OperationRequest{Client: mockCloudflareClient(server.URL + "/"), Config: config})

			switch {
			case tc.wantErr != nil:
				assert.ErrorIs(t, err, tc.wantErr)
			default:
				assert.NilError(t, err)
			}

			assert.Equal(t, len(queue.pushes), tc.wantPushes)

			for _, push := range queue.pushes {
				assert.Equal(t, push.ContentType, "json")
				assert.Equal(t, string(push.Body), string(message))
			}
		})
	}
}
