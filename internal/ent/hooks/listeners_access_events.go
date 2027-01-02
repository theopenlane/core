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
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessevent"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/oauthtoken"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/cloudflare"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// init registers the access event listeners
func init() { registerListeners(AccessEventListeners) }

const (
	// accessEventMessageVersion is the message version this build reads
	accessEventMessageVersion = 1
)

// accessEventMessage is a queued access event
type accessEventMessage struct {
	// Version is the message version
	Version int `json:"v"`
	// EventID is the unique event id
	EventID string `json:"event_id"`
	// OccurredAt is when the access was served
	OccurredAt time.Time `json:"occurred_at"`
	// Action is the action taken
	Action enums.AccessEventAction `json:"action"`
	// TrustCenterID is the serving trust center
	TrustCenterID string `json:"trust_center_id"`
	// GrantID is the access grant served under
	GrantID string `json:"grant_id"`
	// TokenID is the presented credential id
	TokenID string `json:"token_id"`
	// ResourceType is the content type
	ResourceType string `json:"resource_type"`
	// ResourceID is the content id
	ResourceID string `json:"resource_id"`
	// ResourcePath is the request path
	ResourcePath string `json:"resource_path"`
	// FileID is the downloaded file
	FileID string `json:"file_id"`
	// Host is the request host
	Host string `json:"host"`
	// IPAddress is the client address
	IPAddress string `json:"ip_address"`
	// UserAgent is the client user agent
	UserAgent string `json:"user_agent"`
}

// AccessEventListeners records queued access events
func AccessEventListeners() []gala.Registration {
	if trustCenterConfig.AccessEventsQueueID == "" {
		return nil
	}

	return []gala.Registration{
		cloudflare.QueueListener[accessEventMessage]{
			QueueID: trustCenterConfig.AccessEventsQueueID,
			// unreadable events are not retried
			Cancel: func(err error) bool {
				return errors.Is(err, ErrAccessEventInvalid) || errors.Is(err, ErrAccessEventVersionUnsupported)
			},
			Handle: handleAccessEventMessage,
		},
	}
}

// handleAccessEventMessage records one queued access event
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

// recordAccessEvent stores a queued access event idempotently by event id
func recordAccessEvent(ctx context.Context, client *generated.Client, event accessEventMessage) error {
	if err := event.validate(); err != nil {
		return err
	}

	// the owning organization comes from the trust center
	tc, found, err := entityops.LoadEntity(entx.SkipSoftDelete(auth.WithInternalReadCrossOrgContext(ctx)), event.TrustCenterID, client.TrustCenter.Get)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to load trust center of access event")

		return err
	}

	if !found {
		return nil
	}

	ownerCtx := auth.WithOrgInternalCaller(ctx, tc.OwnerID)

	// fields a list is sorted by are stored empty, a null breaks cursor pagination
	input := generated.CreateAccessEventInput{
		OwnerID:       &tc.OwnerID,
		EventID:       &event.EventID,
		OccurredAt:    &event.OccurredAt,
		Action:        event.Action,
		TrustCenterID: &event.TrustCenterID,
		TokenID:       lo.EmptyableToPtr(event.TokenID),
		ResourceType:  &event.ResourceType,
		SubjectEmail:  lo.ToPtr(""),
		ResourceID:    lo.EmptyableToPtr(event.ResourceID),
		ResourcePath:  lo.EmptyableToPtr(event.ResourcePath),
		FileID:        lo.EmptyableToPtr(event.FileID),
		Host:          lo.EmptyableToPtr(event.Host),
		IPAddress:     lo.EmptyableToPtr(event.IPAddress),
		UserAgent:     lo.EmptyableToPtr(event.UserAgent),
	}

	grantID := event.GrantID

	if grantID == "" && event.TokenID != "" {
		grantID, err = client.OauthToken.Query().
			Where(oauthtoken.ID(event.TokenID), oauthtoken.AccessGrantIDNEQ("")).
			Select(oauthtoken.FieldAccessGrantID).
			String(ownerCtx)
		if err != nil && !generated.IsNotFound(err) {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grant of access event token")

			return err
		}
	}

	if grantID != "" {
		grant, held, err := entityops.LoadEntity(entx.SkipSoftDelete(ownerCtx), grantID, func(ctx context.Context, id string) (*generated.AccessGrant, error) {
			return client.AccessGrant.Query().Where(accessgrant.ID(id), accessgrant.TrustCenterID(event.TrustCenterID)).Only(ctx)
		})
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to load access grant of access event")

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

	if _, _, _, err = entityops.SchemaAccessEvent.PersistIngest(ownerCtx, client, nil, payload); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to store access event")

		return err
	}

	return nil
}
