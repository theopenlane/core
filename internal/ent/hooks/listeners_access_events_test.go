package hooks

import (
	"context"
	"encoding/json"
	"testing"

	"gotest.tools/v3/assert"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// RecordAccessEvent records the queued access event encoded in body, for the tests outside the package
func RecordAccessEvent(ctx context.Context, client *generated.Client, body []byte) error {
	var event accessEventMessage

	if err := json.Unmarshal(body, &event); err != nil {
		return err
	}

	return recordAccessEvent(ctx, client, event)
}

// AccessEventListenersFor returns the access event listeners configured with the queue, for the tests outside the package
func AccessEventListenersFor(queueID string) []gala.Registration {
	previous := trustCenterConfig

	defer func() { trustCenterConfig = previous }()

	trustCenterConfig.AccessEventsQueueID = queueID

	return AccessEventListeners()
}

// TestAccessEventMessageValidate covers accepted access events
func TestAccessEventMessageValidate(t *testing.T) {
	valid := map[string]any{
		"v":               accessEventMessageVersion,
		"event_id":        "5f0c1c1e-6a51-4c6b-9a55-0d6a3c1f8e21",
		"occurred_at":     "2026-01-02T03:04:05.678Z",
		"action":          "DOWNLOAD",
		"trust_center_id": "tc-1",
		"grant_id":        "",
		"token_id":        "",
		"resource_type":   "document",
		"resource_id":     "doc-1",
		"resource_path":   "/api/documents/doc-1",
		"file_id":         "file-1",
		"host":            "trust.example.com",
		"ip_address":      "203.0.113.7",
		"user_agent":      "curl/8",
	}

	with := func(key string, value any) map[string]any {
		event := make(map[string]any, len(valid))
		for k, v := range valid {
			event[k] = v
		}

		event[key] = value

		return event
	}

	tests := []struct {
		name    string
		body    any
		wantErr error
	}{
		{name: "anonymous event", body: valid},
		{name: "event under a grant", body: with("grant_id", "grant-1")},
		{name: "unsupported version", body: with("v", accessEventMessageVersion+1), wantErr: ErrAccessEventVersionUnsupported},
		{name: "missing event id", body: with("event_id", ""), wantErr: ErrAccessEventInvalid},
		{name: "missing trust center", body: with("trust_center_id", ""), wantErr: ErrAccessEventInvalid},
		{name: "unknown action", body: with("action", "DELETE"), wantErr: ErrAccessEventInvalid},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			body, err := json.Marshal(tc.body)
			assert.NilError(t, err)

			var event accessEventMessage

			assert.NilError(t, json.Unmarshal(body, &event))

			err = event.validate()
			if tc.wantErr != nil {
				assert.ErrorIs(t, err, tc.wantErr)

				return
			}

			assert.NilError(t, err)
			assert.Equal(t, event.EventID, valid["event_id"])
			assert.Equal(t, event.TrustCenterID, valid["trust_center_id"])
			assert.Equal(t, string(event.Action), valid["action"])
			assert.Equal(t, event.OccurredAt.UTC().Format("2006-01-02T15:04:05.000Z"), valid["occurred_at"])
		})
	}
}
