package hooks_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/theopenlane/iam/auth"
	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessevent"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
)

// TestRecordAccessEvent covers who a queued access event is recorded for, by the credential it was served under
func TestRecordAccessEvent(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()
	other := s.seedAccessGrantFixture()

	readCtx := auth.WithInternalReadCrossOrgContext(f.ctx)

	grant, err := s.client.AccessGrant.Create().
		SetOwnerID(f.orgID).
		SetTrustCenterID(f.trustCenterID).
		SetEmail(gofakeit.Email()).
		SetName(gofakeit.Name()).
		Save(f.ctx)
	assert.NilError(t, err)

	apiToken, err := s.client.OauthToken.Create().
		SetKind(iamoauth.KindAccess).
		SetTokenHash(ulids.New().String()).
		SetKeyVersion("v1").
		SetExpiresAt(time.Now().Add(time.Hour)).
		SetClientID(f.trustCenterID).
		SetAccessGrantID(grant.ID).
		Save(auth.WithInternalOperationContext(f.ctx))
	assert.NilError(t, err)

	// record sends one event and returns its id
	record := func(t *testing.T, trustCenterID string, fields map[string]any) (string, error) {
		t.Helper()

		event := map[string]any{
			"v":               1,
			"event_id":        ulids.New().String(),
			"occurred_at":     time.Now().UTC().Format(time.RFC3339Nano),
			"action":          enums.AccessEventActionDownload.String(),
			"trust_center_id": trustCenterID,
			"resource_type":   "document",
			"resource_id":     f.autoDocID,
			"resource_path":   "/api/documents/" + f.autoDocID,
			"host":            "trust.example.com",
			"ip_address":      "203.0.113.7",
			"user_agent":      "curl/8",
		}

		for key, value := range fields {
			event[key] = value
		}

		body, err := json.Marshal(event)
		assert.NilError(t, err)

		return event["event_id"].(string), hooks.RecordAccessEvent(f.ctx, s.client, body)
	}

	recorded := func(t *testing.T, eventID string) []*generated.AccessEvent {
		t.Helper()

		events, err := s.client.AccessEvent.Query().Where(accessevent.EventID(eventID)).All(readCtx)
		assert.NilError(t, err)

		return events
	}

	only := func(t *testing.T, eventID string) *generated.AccessEvent {
		t.Helper()

		events := recorded(t, eventID)
		assert.Assert(t, is.Len(events, 1))

		return events[0]
	}

	t.Run("an API token is recorded against the grant it was issued for", func(t *testing.T) {
		eventID, err := record(t, f.trustCenterID, map[string]any{"token_id": apiToken.ID})
		assert.NilError(t, err)

		event := only(t, eventID)
		assert.Check(t, is.Equal(f.orgID, event.OwnerID))
		assert.Check(t, is.Equal(f.trustCenterID, event.TrustCenterID))
		assert.Check(t, is.Equal(enums.AccessEventActionDownload, event.Action))
		assert.Check(t, is.Equal(apiToken.ID, event.TokenID))
		assert.Check(t, is.Equal(grant.ID, event.AccessGrantID))
		assert.Check(t, is.Equal(hooks.AccessGrantSubject(grant.ID), event.SubjectID))
		assert.Check(t, is.Equal(grant.Name, event.SubjectName))
		assert.Check(t, is.Equal(grant.Email, event.SubjectEmail))
	})

	t.Run("a link is recorded against the grant it names, keeping the id of the link", func(t *testing.T) {
		linkID := ulids.New().String()

		eventID, err := record(t, f.trustCenterID, map[string]any{"grant_id": grant.ID, "token_id": linkID})
		assert.NilError(t, err)

		event := only(t, eventID)
		assert.Check(t, is.Equal(linkID, event.TokenID))
		assert.Check(t, is.Equal(grant.ID, event.AccessGrantID))
		assert.Check(t, is.Equal(grant.Email, event.SubjectEmail))
	})

	t.Run("an access without a credential is recorded with no subject", func(t *testing.T) {
		eventID, err := record(t, f.trustCenterID, nil)
		assert.NilError(t, err)

		event := only(t, eventID)
		assert.Check(t, is.Equal("", event.TokenID))
		assert.Check(t, is.Equal("", event.AccessGrantID))
		assert.Check(t, is.Equal("", event.SubjectID))
		assert.Check(t, is.Equal("", event.SubjectEmail))
	})

	t.Run("a credential that is not an API token of a grant is recorded with no subject", func(t *testing.T) {
		unknown := ulids.New().String()

		eventID, err := record(t, f.trustCenterID, map[string]any{"token_id": unknown})
		assert.NilError(t, err)

		event := only(t, eventID)
		assert.Check(t, is.Equal(unknown, event.TokenID))
		assert.Check(t, is.Equal("", event.AccessGrantID))
		assert.Check(t, is.Equal("", event.SubjectEmail))
	})

	t.Run("a grant of another trust center is not attached", func(t *testing.T) {
		for _, fields := range []map[string]any{{"grant_id": grant.ID}, {"token_id": apiToken.ID}} {
			eventID, err := record(t, other.trustCenterID, fields)
			assert.NilError(t, err)

			events, err := s.client.AccessEvent.Query().Where(accessevent.EventID(eventID)).All(auth.WithInternalReadCrossOrgContext(other.ctx))
			assert.NilError(t, err)
			assert.Assert(t, is.Len(events, 1))
			assert.Check(t, is.Equal(other.orgID, events[0].OwnerID))
			assert.Check(t, is.Equal("", events[0].AccessGrantID))
			assert.Check(t, is.Equal("", events[0].SubjectEmail))
		}
	})

	t.Run("an event delivered twice is recorded once", func(t *testing.T) {
		eventID, err := record(t, f.trustCenterID, map[string]any{"token_id": apiToken.ID})
		assert.NilError(t, err)

		_, err = record(t, f.trustCenterID, map[string]any{"event_id": eventID, "token_id": apiToken.ID})
		assert.NilError(t, err)

		assert.Check(t, is.Len(recorded(t, eventID), 1))
	})

	t.Run("an event of a trust center that does not exist is dropped", func(t *testing.T) {
		eventID, err := record(t, ulids.New().String(), nil)
		assert.NilError(t, err)
		assert.Check(t, is.Len(recorded(t, eventID), 0))
	})

	t.Run("an event this build cannot read is rejected and not recorded", func(t *testing.T) {
		eventID, err := record(t, f.trustCenterID, map[string]any{"v": 2})
		assert.ErrorIs(t, err, hooks.ErrAccessEventVersionUnsupported)
		assert.Check(t, is.Len(recorded(t, eventID), 0))

		eventID, err = record(t, f.trustCenterID, map[string]any{"action": "DELETE"})
		assert.ErrorIs(t, err, hooks.ErrAccessEventInvalid)
		assert.Check(t, is.Len(recorded(t, eventID), 0))
	})
}
