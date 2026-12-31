package graphapi_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/gorilla/websocket"
	"github.com/theopenlane/iam/tokens"
	"gotest.tools/v3/assert"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
	"github.com/theopenlane/core/v2/internal/graphsubscriptions"
)

// TestNotificationCreated tests the notificationCreated subscription
// to ensure that we handle the websocket connection correctly
// this does not test the actual notification sending logic
// as that is covered in unit tests for the notification service
func TestNotificationCreated(t *testing.T) {
	testCases := []struct {
		name        string
		testUser    th.TestUserDetails
		expectError bool
	}{
		{
			name:        "happy path",
			testUser:    th.SharedTestUser1,
			expectError: false,
		},
		{
			name: "invalid auth",
			testUser: th.TestUserDetails{
				ID: "nonexistent-user-id",
			},
			expectError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(th.NewTestGraphServer(t))
			defer srv.Close()

			ws := subscribeToNotifications(t, srv.URL, tc.testUser)

			// Read messages until we get a non-keep-alive message or an error
			for {
				msgType, msg, err := ws.ReadMessage()
				// we close early for error cases
				// so we expect an error here if expectError is true
				if tc.expectError {
					assert.ErrorContains(t, err, "close")
					return
				}

				assert.NilError(t, err)
				if string(msg) == "" {
					continue
				}

				// check if it's a keep-alive message
				// so we can continue reading
				if msgType == websocket.PingMessage {
					continue // skip keep-alive
				}

				// We received a non-keep-alive message, exit the loop
				break
			}

			// initiate close handshake
			err := ws.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, "test complete"))
			assert.NilError(t, err)

			// Wait for server to close the connection or context to expire
			done := make(chan struct{})
			var readErr error
			go func() {
				defer close(done)
				_, _, readErr = ws.ReadMessage() // expecting a close error
			}()

			select {
			case <-th.TestAfterCancel:
				t.Fatalf("Non nil-response after context cancelled, this will cause an infinite loop if not fixed")
			case <-done:
				assert.ErrorContains(t, readErr, "close")

				// ensure no late messages are received after close
				// from test extension to signal bad behavior
				select {
				case <-th.TestAfterCancel:
					t.Fatalf("Non nil-response after context cancelled (late), this will cause an infinite loop if not fixed")
				case <-time.After(1 * time.Second):
					// no late messages, test passes
				}
			}
		})
	}
}

func subscribeToNotifications(t *testing.T, serverURL string, user th.TestUserDetails) *websocket.Conn {
	t.Helper()

	u, _ := url.Parse(serverURL)
	u.Scheme = "ws"
	u.Path = "/query"

	ws, _, err := websocket.DefaultDialer.Dial(u.String(), nil)
	assert.NilError(t, err)
	t.Cleanup(func() { _ = ws.Close() })

	claims := &tokens.Claims{
		Subject: user.ID,
		UserID:  user.ID,
		OrgID:   user.OrganizationID,
	}

	access, _, err := suite.Client.DB.TokenManager.CreateTokenPair(claims)
	assert.NilError(t, err)

	// Send connection_init
	initMsg := map[string]any{
		"type": "connection_init",
		"payload": map[string]any{
			"Authorization": fmt.Sprintf("Bearer %s", access),
		},
	}
	err = ws.WriteJSON(initMsg)
	assert.NilError(t, err)

	_, ackMsg, err := ws.ReadMessage()
	assert.NilError(t, err)
	assert.Assert(t, string(ackMsg) != "", "Expected connection_ack message")

	// Send the subscription start message
	startMsg := map[string]any{
		"id":   "1",
		"type": "start",
		"payload": map[string]any{
			"query": "subscription { notificationCreated { id } }",
		},
	}
	err = ws.WriteJSON(startMsg)
	assert.NilError(t, err)

	return ws
}

func TestNotificationCreatedMemberRemoval(t *testing.T) {
	owner := suite.SeedOrgOwner(t).Owner
	member := (&th.OrgMemberBuilder{
		Client: suite.Client,
	}).MustNew(owner.UserCtx, t)

	server := th.NewTestGraphServer(t)
	manager := graphsubscriptions.GetGlobalManager()

	ready := make(chan struct{}, 2)
	server.AroundOperations(func(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
		responses := next(ctx)
		ready <- struct{}{}

		return responses
	})

	srv := httptest.NewServer(server)
	defer srv.Close()

	ownerSocket := subscribeToNotifications(t, srv.URL, *owner)
	memberSocket := subscribeToNotifications(t, srv.URL, th.TestUserDetails{
		ID:             member.UserID,
		OrganizationID: owner.OrganizationID,
	})

	const timeout = 5 * time.Second
	for range 2 {
		select {
		case <-ready:
		case <-time.After(timeout):
			t.Fatal("timed out waiting for subscriptions")
		}
	}

	type notificationMessage struct {
		Type    string
		Payload struct {
			Data struct {
				NotificationCreated struct {
					ID string
				}
			}
		}
	}

	readNotification := func(ws *websocket.Conn, id string) {
		t.Helper()

		assert.NilError(t, ws.SetReadDeadline(time.Now().Add(timeout)))

		for {
			var msg notificationMessage

			assert.NilError(t, ws.ReadJSON(&msg))
			if msg.Type == "ka" {
				continue
			}

			assert.Equal(t, msg.Type, "data")
			if msg.Payload.Data.NotificationCreated.ID == id {
				return
			}
		}
	}

	assert.NilError(t, manager.Publish("", owner.OrganizationID, &generated.Notification{
		ID: "before-member-removal",
	}))
	readNotification(ownerSocket, "before-member-removal")
	readNotification(memberSocket, "before-member-removal")

	_, err := suite.Client.API.RemoveUserFromOrg(owner.UserCtx, member.ID)
	assert.NilError(t, err)

	assert.NilError(t, manager.Publish("", owner.OrganizationID, &generated.Notification{
		ID: "after-member-removal",
	}))

	assert.NilError(t, memberSocket.SetReadDeadline(time.Now().Add(timeout)))
	for {
		var msg notificationMessage

		err := memberSocket.ReadJSON(&msg)
		if err != nil {
			assert.Assert(t, websocket.IsCloseError(err, websocket.CloseNormalClosure), "expected member socket to close, got %v", err)
			break
		}

		assert.Assert(t, msg.Type == "ka" || msg.Type == "complete", "unexpected message for removed member: %s", msg.Type)
	}

	readNotification(ownerSocket, "after-member-removal")
}
