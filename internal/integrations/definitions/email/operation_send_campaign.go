package email

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/theopenlane/newman"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/file"
	"github.com/theopenlane/core/v2/internal/integrations/templatekit"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/logx"
)

const (
	// batchSize is the maximum number of recipients per bulk send API call
	batchSize = 100
	// sendRateInterval is the minimum interval between individual sends to stay within the provider rate limit of 20 messages per second
	sendRateInterval = 50 * time.Millisecond
	// MetadataUnsubscribeTokenKey is the campaign target metadata key under which the trust center subscriber snapshot stores the per-recipient unsubscribe token consumed at render time
	MetadataUnsubscribeTokenKey = "unsubscribeToken"
)

// CampaignDispatchInput holds the shared dispatch parameters for campaign operations
type CampaignDispatchInput struct {
	// CampaignID is the identifier of the campaign to dispatch
	CampaignID string `json:"campaignId" jsonschema:"required,description=Campaign identifier"`
	// Resend allows previously sent, incomplete targets to receive another message
	Resend bool `json:"resend,omitempty" jsonschema:"description=Whether to include previously sent targets"`
	// IncludeOverdue includes overdue targets when dispatching incomplete recipients
	IncludeOverdue bool `json:"includeOverdue,omitempty" jsonschema:"description=Whether overdue targets should be included"`
}

// CampaignTestRecipient identifies the recipient of a single test campaign send
type CampaignTestRecipient struct {
	// TestEmail dispatches a single test message without creating or updating campaign targets
	TestEmail string `json:"testEmail,omitempty" jsonschema:"description=Recipient email for a test campaign send"`
	// TestFirstName is the first name rendered for the test recipient
	TestFirstName string `json:"testFirstName,omitempty" jsonschema:"description=Recipient first name for a test campaign send"`
	// TestLastName is the last name rendered for the test recipient
	TestLastName string `json:"testLastName,omitempty" jsonschema:"description=Recipient last name for a test campaign send"`
}

// testTarget returns a stand-in campaign target for the test recipient, never persisted
func (r CampaignTestRecipient) testTarget() *generated.CampaignTarget {
	return &generated.CampaignTarget{
		Email:    r.TestEmail,
		FullName: strings.TrimSpace(r.TestFirstName + " " + r.TestLastName),
	}
}

// SendBrandedCampaignRequest is the operation config for dispatching a branded email campaign
type SendBrandedCampaignRequest struct {
	CampaignDispatchInput
	CampaignTestRecipient
}

// SendBrandedCampaign dispatches templated branded emails to all pending campaign targets
type SendBrandedCampaign struct{}

// SendCampaignOp is the operation ref for the branded campaign dispatch operation
var SendCampaignOp = types.OperationPayloadOf[SendBrandedCampaignRequest]().Handles(SendBrandedCampaign{}.Run).Policy(types.ExecutionPolicy{SkipRunRecord: true})

// brandedCampaignEdges eager-loads the email template and its inline files
func brandedCampaignEdges(q *generated.CampaignQuery) {
	q.WithEmailTemplate(func(tq *generated.EmailTemplateQuery) {
		tq.WithFiles(func(fq *generated.FileQuery) {
			fq.Select(
				file.FieldProvidedFileName,
				file.FieldProvidedFileExtension,
				file.FieldDetectedMimeType,
				file.FieldFileContents)
		})
	})
}

// campaignOverlay builds the campaign template context shared by all recipients
func campaignOverlay(camp *generated.Campaign) CampaignContext {
	return CampaignContext{
		CampaignID:          camp.ID,
		CampaignName:        camp.Name,
		CampaignDescription: camp.Description,
		CampaignDueDate:     formatCampaignDueDate(camp.DueDate),
	}
}

// Run loads the campaign and pending targets, renders all messages, then sends via batch API or rate-limited individual sends depending on whether attachments are present
func (SendBrandedCampaign) Run(ctx context.Context, req types.OperationRequest, client *Client, cfg SendBrandedCampaignRequest) (json.RawMessage, error) {
	if cfg.TestEmail != "" {
		return sendBrandedCampaignTestEmail(ctx, req.DB, client, cfg)
	}

	camp, dispatchable, skipped, err := loadCampaignWithTargets(ctx, req.DB, cfg.CampaignDispatchInput, brandedCampaignEdges)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("campaign_id", cfg.CampaignID).Msg("failed loading campaign with targets")

		return nil, err
	}

	if err := loadCampaignTrustCenter(ctx, req.DB, camp); err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("campaign_id", camp.ID).Msg("failed loading trust center")

		return nil, err
	}

	template := camp.Edges.EmailTemplate

	dispatcher, err := campaignDispatcher(camp)
	if err != nil {
		return nil, err
	}

	messages, targetIDs, renderFailed := renderMessagesForCampaign(ctx, client, dispatcher, camp, template, campaignOverlay(camp), dispatchable)

	var attachments []*newman.Attachment
	if template != nil {
		attachments = staticAttachmentsFromFiles(ctx, template.Edges.Files)
	}

	sentCount, sendFailed := sendCampaignMessages(ctx, req.DB, client, messages, targetIDs, attachments)

	if err := completeCampaignWhenAllSent(ctx, req.DB, camp); err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("campaign_id", camp.ID).Msg("failed updating campaign completion status")
	}

	result := CampaignDispatchResult{
		SentCount:    sentCount,
		SkippedCount: skipped,
		FailedCount:  renderFailed + sendFailed,
	}

	return json.Marshal(result)
}

// sendBrandedCampaignTestEmail renders and sends a single test message for the campaign without snapshotting trust center subscribers or creating and updating campaign targets
func sendBrandedCampaignTestEmail(ctx context.Context, db *generated.Client, client *Client, cfg SendBrandedCampaignRequest) (json.RawMessage, error) {
	camp, err := loadCampaign(ctx, db, cfg.CampaignID, brandedCampaignEdges)
	if err != nil {
		return nil, err
	}

	if err := loadCampaignTrustCenter(ctx, db, camp); err != nil {
		return nil, err
	}

	dispatcher, err := campaignDispatcher(camp)
	if err != nil {
		return nil, err
	}

	template := camp.Edges.EmailTemplate

	messages, _, renderFailed := renderMessagesForCampaign(ctx, client, dispatcher, camp, template, campaignOverlay(camp), []*generated.CampaignTarget{cfg.testTarget()})
	if renderFailed > 0 || len(messages) == 0 {
		logx.FromContext(ctx).Error().Str("campaign_id", camp.ID).Msg("failed rendering campaign test email")

		return nil, fmt.Errorf("%w: %s", ErrTemplateRenderFailed, cfg.TestEmail)
	}

	msg := messages[0]
	msg.Tags = []newman.Tag{{Name: TagIsTest, Value: TagTrueValue}}

	if template != nil {
		msg.Attachments = append(msg.Attachments, staticAttachmentsFromFiles(ctx, template.Edges.Files)...)
	}

	if err := client.Sender.SendEmailWithContext(ctx, msg); err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("campaign_id", camp.ID).Msg("failed sending campaign test email")

		return nil, fmt.Errorf("%w: %s", ErrSendFailed, cfg.TestEmail)
	}

	return json.Marshal(CampaignDispatchResult{SentCount: 1})
}

// campaignDispatcher resolves the message renderer for a campaign: trust center update campaigns render through the system-registered trust center update operation and need no linked email template, while every other campaign type resolves through its linked template's key
func campaignDispatcher(camp *generated.Campaign) (Dispatcher, error) {
	key := TrustCenterUpdateTemplate

	if camp.CampaignType != enums.CampaignTypeTrustCenterUpdate {
		template := camp.Edges.EmailTemplate
		if template == nil {
			return nil, fmt.Errorf("%w: no email template linked to campaign", ErrDispatcherNotFound)
		}

		if err := ValidateCampaignTemplateKey(camp.CampaignType, template.Key); err != nil {
			return nil, err
		}

		key = template.Key
	}

	dispatcher, ok := DispatcherByKey(key)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrDispatcherNotFound, key)
	}

	return dispatcher, nil
}

// filterCampaignTargets returns the subset of targets that are dispatchable based on status, sent history, and resend/overdue flags
func filterCampaignTargets(targets []*generated.CampaignTarget, resend bool, includeOverdue bool) ([]*generated.CampaignTarget, int) {
	filtered := make([]*generated.CampaignTarget, 0, len(targets))

	for _, target := range targets {
		if TargetDispatchable(target.Status, target.SentAt, resend, includeOverdue) {
			filtered = append(filtered, target)
		}
	}

	return filtered, len(targets) - len(filtered)
}

// renderCampaignMessages renders all pending targets into newman messages
func renderCampaignMessages(ctx context.Context, client *Client, dispatcher Dispatcher, defaults map[string]any, campaignData map[string]any, overlay CampaignContext, targets []*generated.CampaignTarget) ([]*newman.EmailMessage, []string, int) {
	messages := make([]*newman.EmailMessage, 0, len(targets))
	targetIDs := make([]string, 0, len(targets))
	failed := 0
	defaults = AuthoredDefaults(defaults)

	for _, target := range targets {
		first, last := splitFullName(target.FullName)

		payload, err := templatekit.BuildDispatchPayload(defaults,
			campaignData,
			RecipientInfo{
				Email:            target.Email,
				FirstName:        first,
				LastName:         last,
				UnsubscribeToken: unsubscribeTokenFromMetadata(target.Metadata),
			},
			overlay,
		)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Str("target_id", target.ID).Msg("failed building campaign payload")
			failed++

			continue
		}

		msg, err := dispatcher.RenderMessage(ctx, client, payload,
			newman.WithTag(newman.Tag{Name: TagCampaignTargetID, Value: target.ID}),
		)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Str("target_id", target.ID).Msg("failed rendering campaign message")
			failed++

			continue
		}

		messages = append(messages, msg)
		targetIDs = append(targetIDs, target.ID)
	}

	return messages, targetIDs, failed
}

// sendCampaignMessages sends rendered messages via batch API when no attachments are present, falling back to rate-limited individual sends otherwise
func sendCampaignMessages(ctx context.Context, db *generated.Client, client *Client, messages []*newman.EmailMessage, targetIDs []string, attachments []*newman.Attachment) (int, int) {
	if len(attachments) > 0 {
		return sendCampaignIndividual(ctx, db, client, messages, targetIDs, attachments)
	}

	sent := 0

	for start := 0; start < len(messages); start += batchSize {
		end := min(start+batchSize, len(messages))
		batchMsgs := messages[start:end]
		batchIDs := targetIDs[start:end]

		if err := client.Sender.SendBatchEmailWithContext(ctx, batchMsgs); err != nil {
			if errors.Is(err, newman.ErrBatchNotImplemented) {
				logx.FromContext(ctx).Info().Msg("batch send not supported, falling back to individual sends")

				return sendCampaignIndividual(ctx, db, client, messages, targetIDs, nil)
			}

			logx.FromContext(ctx).Error().Err(err).Msg("batch send failed")

			return sent, len(messages) - sent
		}

		for _, id := range batchIDs {
			if err := markCampaignTargetSent(ctx, db, id); err != nil {
				logx.FromContext(ctx).Error().Err(err).Str("target_id", id).Msg("failed marking target sent")
			}
		}

		sent += len(batchMsgs)
	}

	return sent, 0
}

// sendCampaignIndividual sends messages one at a time with rate limiting
func sendCampaignIndividual(ctx context.Context, db *generated.Client, client *Client, messages []*newman.EmailMessage, targetIDs []string, attachments []*newman.Attachment) (int, int) {
	ticker := time.NewTicker(sendRateInterval)
	defer ticker.Stop()

	sent, failed := 0, 0

	for i, msg := range messages {
		if i > 0 {
			select {
			case <-ticker.C:
			case <-ctx.Done():
				// unsent targets are picked up when the job is retried
				return sent, failed + len(messages) - i
			}
		}

		msg.Attachments = append(msg.Attachments, attachments...)

		if err := client.Sender.SendEmailWithContext(ctx, msg); err != nil {
			logx.FromContext(ctx).Error().Err(err).Str("target_id", targetIDs[i]).Msg("failed sending campaign email")
			failed++

			continue
		}

		sent++

		if err := markCampaignTargetSent(ctx, db, targetIDs[i]); err != nil {
			logx.FromContext(ctx).Error().Err(err).Str("target_id", targetIDs[i]).Msg("failed marking target sent")
		}
	}

	return sent, failed
}

// unsubscribeTokenFromMetadata extracts the per-recipient unsubscribe token stashed on a campaign target's metadata by the trust center subscriber snapshot, returning empty when absent
func unsubscribeTokenFromMetadata(metadata map[string]any) string {
	token, _ := metadata[MetadataUnsubscribeTokenKey].(string)

	return token
}

// formatCampaignDueDate formats a campaign due date for display in email templates
func formatCampaignDueDate(d *models.DateTime) string {
	if d == nil || d.IsZero() {
		return ""
	}

	return time.Time(*d).Format("January 2, 2006")
}

// ValidateCampaignTemplateKey reports whether an email template key may be linked to a campaign of the given type
// questionnaire campaigns only accept the questionnaire access template, other campaigns never accept it, and no
// campaign accepts a share link template because its link and code are only known when a share link is sent
func ValidateCampaignTemplateKey(campaignType enums.CampaignType, key string) error {
	isQuestionnaireKey := key == QuestionnaireAccessOp.Name()

	if slices.Contains(shareLinkTemplateKeys, key) || (campaignType == enums.CampaignTypeQuestionnaire) != isQuestionnaireKey {
		return fmt.Errorf("%w: %s template cannot be used for a %s campaign", ErrCampaignTemplateKeyMismatch, key, campaignType)
	}

	return nil
}
