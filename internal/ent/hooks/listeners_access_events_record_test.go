package hooks_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"entgo.io/contrib/entgql"
	"github.com/brianvoe/gofakeit/v7"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessevent"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/cloudflare"
	"github.com/theopenlane/core/v2/pkg/gala"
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

// TestAccessEventQueueListener covers a message pulled from the access events queue being stored as an access event
func TestAccessEventQueueListener(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	t.Run("no listener is registered without a queue", func(t *testing.T) {
		assert.Check(t, is.Len(hooks.AccessEventListenersFor(""), 0))
	})

	queueID := ulids.New().String()

	_, err := gala.Register(s.galaRuntime, hooks.AccessEventListenersFor(queueID)...)
	assert.NilError(t, err)

	// emit hands the listener a message the way the queue listen cycle does
	emit := func(t *testing.T, messageID string, body map[string]any) {
		t.Helper()

		encoded, err := json.Marshal(body)
		assert.NilError(t, err)

		_, err = s.galaRuntime.EmitWithHeaders(context.Background(), cloudflare.QueueTopic(queueID).Name, cloudflare.QueueMessage{
			QueueID: queueID,
			ID:      messageID,
			Body:    encoded,
		}, gala.Headers{UniqueOnce: true})
		assert.NilError(t, err)

		s.waitForEvents()
	}

	stored := func(t *testing.T, eventID string) []*generated.AccessEvent {
		t.Helper()

		events, err := s.client.AccessEvent.Query().
			Where(accessevent.EventID(eventID)).
			All(auth.WithInternalReadCrossOrgContext(f.ctx))
		assert.NilError(t, err)

		return events
	}

	event := func() map[string]any {
		return map[string]any{
			"v":               1,
			"event_id":        ulids.New().String(),
			"occurred_at":     time.Now().UTC().Format(time.RFC3339Nano),
			"action":          enums.AccessEventActionDownload.String(),
			"trust_center_id": f.trustCenterID,
			"resource_type":   "document",
			"resource_id":     f.autoDocID,
			"resource_path":   "/api/documents/" + f.autoDocID,
			"host":            "trust.example.com",
			"ip_address":      "203.0.113.7",
			"user_agent":      "curl/8",
		}
	}

	t.Run("a queued message is stored as an access event of the trust center", func(t *testing.T) {
		body := event()

		emit(t, ulids.New().String(), body)

		events := stored(t, body["event_id"].(string))
		assert.Assert(t, is.Len(events, 1))
		assert.Check(t, is.Equal(f.orgID, events[0].OwnerID))
		assert.Check(t, is.Equal(f.trustCenterID, events[0].TrustCenterID))
		assert.Check(t, is.Equal(enums.AccessEventActionDownload, events[0].Action))
		assert.Check(t, is.Equal(f.autoDocID, events[0].ResourceID))
		assert.Check(t, is.Equal("203.0.113.7", events[0].IPAddress))
	})

	t.Run("a message the queue delivers again is stored once", func(t *testing.T) {
		body := event()

		emit(t, ulids.New().String(), body)
		emit(t, ulids.New().String(), body)

		assert.Check(t, is.Len(stored(t, body["event_id"].(string)), 1))
	})

	t.Run("a message this build cannot read is not stored", func(t *testing.T) {
		body := event()
		body["v"] = 2

		emit(t, ulids.New().String(), body)

		assert.Check(t, is.Len(stored(t, body["event_id"].(string)), 0))
	})
}

// TestAccessEventSortPagination covers paging access events sorted by a field anonymous events leave empty
func TestAccessEventSortPagination(t *testing.T) {
	s := suite.setupTest(t)
	f := s.seedAccessGrantFixture()

	readCtx := auth.WithInternalReadCrossOrgContext(f.ctx)

	grant, err := s.client.AccessGrant.Create().
		SetOwnerID(f.orgID).
		SetTrustCenterID(f.trustCenterID).
		SetEmail(gofakeit.Email()).
		SetName(gofakeit.Name()).
		Save(f.ctx)
	assert.NilError(t, err)

	const (
		anonymous = 3
		granted   = 2
		pageSize  = 2
	)

	for i := range anonymous + granted {
		event := map[string]any{
			"v":               1,
			"event_id":        ulids.New().String(),
			"occurred_at":     time.Now().UTC().Format(time.RFC3339Nano),
			"action":          enums.AccessEventActionList.String(),
			"trust_center_id": f.trustCenterID,
		}

		if i >= anonymous {
			event["grant_id"] = grant.ID
			event["resource_type"] = "document"
		}

		body, err := json.Marshal(event)
		assert.NilError(t, err)
		assert.NilError(t, hooks.RecordAccessEvent(f.ctx, s.client, body))
	}

	fields := []*generated.AccessEventOrderField{
		generated.AccessEventOrderFieldSubjectEmail,
		generated.AccessEventOrderFieldResourceType,
	}

	for _, field := range fields {
		for _, direction := range []entgql.OrderDirection{entgql.OrderDirectionAsc, entgql.OrderDirectionDesc} {
			t.Run(field.String()+" "+direction.String(), func(t *testing.T) {
				var (
					after *entgql.Cursor[string]
					seen  []string
				)

				for range anonymous + granted {
					page, err := s.client.AccessEvent.Query().
						Where(accessevent.TrustCenterID(f.trustCenterID)).
						Paginate(readCtx, after, new(pageSize), nil, nil, generated.WithAccessEventOrder([]*generated.AccessEventOrder{{Field: field, Direction: direction}}))
					assert.NilError(t, err)

					for _, edge := range page.Edges {
						seen = append(seen, edge.Node.ID)
					}

					if !page.PageInfo.HasNextPage {
						break
					}

					after = page.PageInfo.EndCursor
				}

				assert.Check(t, is.Len(seen, anonymous+granted))
				assert.Check(t, is.Len(lo.Uniq(seen), anonymous+granted))
			})
		}
	}
}
