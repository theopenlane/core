package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/samber/lo"
	"github.com/theopenlane/entx"
	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessevent"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/oauthtoken"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/cloudflare"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// init registers the access event listeners so gala setup picks them up automatically
func init() { registerListeners(AccessEventListeners) }

const (
	// accessEventMessageVersion is the access event message version this build reads
	accessEventMessageVersion = 1
)

// accessEventMessage is the access event the trust center queues when it serves content, field for field
type accessEventMessage struct {
	// Version is the message version the trust center wrote
	Version int `json:"v"`
	// EventID is the identifier the trust center assigned the access, unique per event
	EventID string `json:"event_id"`
	// OccurredAt is when the access was served
	OccurredAt time.Time `json:"occurred_at"`
	// Action is the action taken on the content
	Action enums.AccessEventAction `json:"action"`
	// TrustCenterID is the trust center the content was served from
	TrustCenterID string `json:"trust_center_id"`
	// GrantID is the access grant the content was served under, empty for anonymous access and for an API token caller
	GrantID string `json:"grant_id"`
	// TokenID is the id of the credential presented: the stored OauthToken id for an API token, the jti for a link JWT, empty for anonymous access
	TokenID string `json:"token_id"`
	// ResourceType is the type of content served
	ResourceType string `json:"resource_type"`
	// ResourceID is the id of the content served, empty when a collection was listed
	ResourceID string `json:"resource_id"`
	// ResourcePath is the request path
	ResourcePath string `json:"resource_path"`
	// FileID is the file downloaded, empty when no file was served
	FileID string `json:"file_id"`
	// Host is the host the request arrived on
	Host string `json:"host"`
	// IPAddress is the client address, empty when no proxy header named it
	IPAddress string `json:"ip_address"`
	// UserAgent is the client user agent
	UserAgent string `json:"user_agent"`
}

// AccessEventListeners records the access events the trust center queues as it serves content; without a
// configured queue there is nothing to listen to
func AccessEventListeners() []gala.Registration {
	if trustCenterConfig.AccessEventsQueueID == "" {
		return nil
	}

	return []gala.Registration{
		cloudflare.QueueListener[accessEventMessage]{
			QueueID: trustCenterConfig.AccessEventsQueueID,
			// an event this build cannot read stays unreadable however often it is retried
			Cancel: func(err error) bool {
				return errors.Is(err, ErrAccessEventInvalid) || errors.Is(err, ErrAccessEventVersionUnsupported)
			},
			Handle: handleAccessEventMessage,
		},
	}
}

// handleAccessEventMessage records the access event carried by one message of the access events queue
func handleAccessEventMessage(hctx gala.HandlerContext, event accessEventMessage) error {
	client := generated.FromContext(hctx.Context)
	if client == nil {
		return fmt.Errorf("%w: unable to record access event", ErrClientResolveFailed)
	}

	return recordAccessEvent(hctx.Context, client, event)
}

// validate rejects an access event this build cannot record
func (e accessEventMessage) validate() error {
	switch {
	case e.Version != accessEventMessageVersion:
		return fmt.Errorf("%w: %d", ErrAccessEventVersionUnsupported, e.Version)
	case e.EventID == "" || e.TrustCenterID == "" || e.OccurredAt.IsZero():
		return ErrAccessEventInvalid
	}

	if err := accessevent.ActionValidator(e.Action); err != nil {
		return fmt.Errorf("%w: %w", ErrAccessEventInvalid, err)
	}

	return nil
}

// recordAccessEvent stores one queued access event as an AccessEvent owned by the organization of the trust center
// it was served from, through the generated ingest. The event id is the ingest lookup key, so a redelivered message
// lands on the row already stored instead of a second one
func recordAccessEvent(ctx context.Context, client *generated.Client, event accessEventMessage) error {
	if err := event.validate(); err != nil {
		return err
	}

	// the event names no organization, the trust center it was served from is the only way to the owner;
	// a trust center deleted since the access still owns the record of it, one that never existed has no record to keep
	tc, found, err := entityops.LoadEntity(entx.SkipSoftDelete(auth.WithInternalReadCrossOrgContext(ctx)), event.TrustCenterID, client.TrustCenter.Get)
	if err != nil || !found {
		return err
	}

	ownerCtx := auth.WithOrgInternalCaller(ctx, tc.OwnerID)

	input := generated.CreateAccessEventInput{
		OwnerID:       &tc.OwnerID,
		EventID:       &event.EventID,
		OccurredAt:    &event.OccurredAt,
		Action:        event.Action,
		TrustCenterID: &event.TrustCenterID,
		TokenID:       lo.EmptyableToPtr(event.TokenID),
		ResourceType:  lo.EmptyableToPtr(event.ResourceType),
		ResourceID:    lo.EmptyableToPtr(event.ResourceID),
		ResourcePath:  lo.EmptyableToPtr(event.ResourcePath),
		FileID:        lo.EmptyableToPtr(event.FileID),
		Host:          lo.EmptyableToPtr(event.Host),
		IPAddress:     lo.EmptyableToPtr(event.IPAddress),
		UserAgent:     lo.EmptyableToPtr(event.UserAgent),
	}

	grantID := event.GrantID

	if grantID == "" && event.TokenID != "" {
		// an API token caller is named by its stored token alone; a token no longer stored leaves the event without a grant
		grantID, err = client.OauthToken.Query().
			Where(oauthtoken.ID(event.TokenID), oauthtoken.AccessGrantIDNEQ("")).
			Select(oauthtoken.FieldAccessGrantID).
			String(ownerCtx)
		if err != nil && !generated.IsNotFound(err) {
			return err
		}
	}

	if grantID != "" {
		// a grant revoked or deleted since the access still names who was served, a grant this trust center
		// never had leaves the event recorded without one
		grant, held, err := entityops.LoadEntity(entx.SkipSoftDelete(ownerCtx), grantID, func(ctx context.Context, id string) (*generated.AccessGrant, error) {
			return client.AccessGrant.Query().Where(accessgrant.ID(id), accessgrant.TrustCenterID(event.TrustCenterID)).Only(ctx)
		})
		if err != nil {
			return err
		}

		if held {
			input.AccessGrantID = &grant.ID
			input.SubjectID = lo.ToPtr(AccessGrantSubject(grant.ID))
			input.SubjectName = lo.EmptyableToPtr(grant.Name)
			input.SubjectEmail = &grant.Email
		}
	}

	payload, err := json.Marshal(input)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAccessEventInvalid, err)
	}

	_, _, _, err = entityops.SchemaAccessEvent.PersistIngest(ownerCtx, client, nil, payload)

	return err
}
