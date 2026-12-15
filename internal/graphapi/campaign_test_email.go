package graphapi

import (
	"context"
	"strings"
	"time"

	"github.com/samber/lo"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/campaign"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/graphapi/common"
	"github.com/theopenlane/core/v2/internal/graphapi/model"
	emaildef "github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	intruntime "github.com/theopenlane/core/v2/internal/integrations/runtime"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/rout"
)

const (
	// maxTestEmailRecipients caps how many recipients a single test email request may target
	maxTestEmailRecipients = 5
	// maxTestEmailsPerWindow caps how many test emails a campaign may send per rate limit window
	maxTestEmailsPerWindow = 10
	// testEmailRateLimitWindow is the rolling window for the per-campaign test email cap
	testEmailRateLimitWindow = time.Hour
	// testEmailRateLimitKeyPrefix scopes per-campaign test email allowances in redis
	testEmailRateLimitKeyPrefix = "campaign-test-email:"
)

// testEmailState holds state for processing test email requests
type testEmailState struct {
	client      *generated.Client
	rt          *intruntime.Runtime
	campaignObj *generated.Campaign
	recipients  []emaildef.CampaignTestRecipient
	queued      int
	skipped     int
}

// initTestEmailState validates input, dedupes recipients, and enforces the test email rate limits
func (r *mutationResolver) initTestEmailState(ctx context.Context, input model.SendCampaignTestEmailInput) (*testEmailState, error) {
	if input.CampaignID == "" {
		return nil, rout.NewMissingRequiredFieldError("campaignID")
	}

	if len(input.Emails) == 0 && len(input.Recipients) == 0 {
		return nil, rout.NewMissingRequiredFieldError("recipients")
	}

	recipients, skipped := dedupeTestRecipients(input)
	if skipped > 0 {
		logx.FromContext(ctx).Debug().Str("campaign_id", input.CampaignID).Int("skipped", skipped).Msg("dropped blank or duplicate test email recipients")
	}

	if len(recipients) > maxTestEmailRecipients {
		logx.FromContext(ctx).Info().Str("campaign_id", input.CampaignID).Int("requested", len(recipients)).Int("limit", maxTestEmailRecipients).Msg("test email request exceeds recipient cap, rejecting")

		return nil, ErrCampaignTestEmailTooManyRecipients
	}

	client := withTransactionalMutation(ctx)

	campaignObj, err := client.Campaign.Query().Where(campaign.ID(input.CampaignID)).WithEmailTemplate(selectEmailTemplateKey).Only(ctx)
	if err != nil {
		return nil, parseRequestError(ctx, err, common.Action{Action: common.ActionGet, Object: "campaign"})
	}

	if err := r.validateTestEmailCampaign(ctx, campaignObj); err != nil {
		return nil, err
	}

	rt := intruntime.Default()
	if rt == nil {
		return nil, ErrCampaignDispatchRuntimeRequired
	}

	allowed, err := rt.AllowN(ctx, testEmailRateLimitKeyPrefix+campaignObj.ID, len(recipients), maxTestEmailsPerWindow, testEmailRateLimitWindow)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("campaign_id", campaignObj.ID).Msg("failed checking test email rate limit")

		return nil, err
	}

	if !allowed {
		logx.FromContext(ctx).Info().Str("campaign_id", campaignObj.ID).Int("requested", len(recipients)).Int("limit", maxTestEmailsPerWindow).Msg("campaign test email hourly limit reached, rejecting")

		return nil, ErrCampaignTestEmailRateLimited
	}

	if err := fillTestRecipientNames(ctx, client, campaignObj.OwnerID, recipients); err != nil {
		return nil, err
	}

	return &testEmailState{
		client:      client,
		rt:          rt,
		campaignObj: campaignObj,
		recipients:  recipients,
		skipped:     skipped,
	}, nil
}

// dedupeTestRecipients merges the deprecated emails list with recipients, trims whitespace, drops blanks,
// and case-insensitively dedupes by email, returning the send list and the count removed
func dedupeTestRecipients(input model.SendCampaignTestEmailInput) ([]emaildef.CampaignTestRecipient, int) {
	requested := lo.Map(input.Emails, func(email string, _ int) emaildef.CampaignTestRecipient {
		return emaildef.CampaignTestRecipient{TestEmail: email}
	})

	requested = append(requested, lo.Map(input.Recipients, func(r *model.CampaignTestRecipientInput, _ int) emaildef.CampaignTestRecipient {
		return emaildef.CampaignTestRecipient{TestEmail: r.Email, TestFirstName: lo.FromPtr(r.FirstName), TestLastName: lo.FromPtr(r.LastName)}
	})...)

	trimmed := lo.FilterMap(requested, func(r emaildef.CampaignTestRecipient, _ int) (emaildef.CampaignTestRecipient, bool) {
		r.TestEmail = strings.TrimSpace(r.TestEmail)
		r.TestFirstName = strings.TrimSpace(r.TestFirstName)
		r.TestLastName = strings.TrimSpace(r.TestLastName)

		return r, r.TestEmail != ""
	})

	unique := lo.UniqBy(trimmed, func(r emaildef.CampaignTestRecipient) string {
		return strings.ToLower(r.TestEmail)
	})

	return unique, len(requested) - len(unique)
}

// fillTestRecipientNames sets the first and last name from the matching organization member on recipients that supplied no name
func fillTestRecipientNames(ctx context.Context, client *generated.Client, orgID string, recipients []emaildef.CampaignTestRecipient) error {
	unnamed := lo.FilterMap(recipients, func(r emaildef.CampaignTestRecipient, _ int) (string, bool) {
		return strings.ToLower(r.TestEmail), r.TestFirstName == "" && r.TestLastName == ""
	})

	if len(unnamed) == 0 {
		return nil
	}

	members, err := client.User.Query().Where(user.EmailIn(unnamed...), user.HasOrgMembershipsWith(orgmembership.OrganizationID(orgID))).All(ctx)
	if err != nil {
		return parseRequestError(ctx, err, common.Action{Action: common.ActionGet, Object: "user"})
	}

	membersByEmail := lo.KeyBy(members, func(u *generated.User) string {
		return u.Email
	})

	for i, r := range recipients {
		if r.TestFirstName != "" || r.TestLastName != "" {
			continue
		}

		if member, ok := membersByEmail[strings.ToLower(r.TestEmail)]; ok {
			recipients[i].TestFirstName = member.FirstName
			recipients[i].TestLastName = member.LastName
		}
	}

	return nil
}

// validateTestEmailCampaign checks permissions and campaign eligibility for test emails
func (r *mutationResolver) validateTestEmailCampaign(ctx context.Context, campaignObj *generated.Campaign) error {
	ctx, err := common.SetOrganizationInAuthContext(ctx, &campaignObj.OwnerID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to set organization in auth context")
		return rout.ErrPermissionDenied
	}

	if err := r.ensureCampaignEditAccess(ctx, campaignObj.ID); err != nil {
		return err
	}

	if err := ensureCampaignAssessment(ctx, campaignObj); err != nil {
		return err
	}

	return validateCampaignContentSource(campaignObj)
}

// processTestEmails dispatches a test email for each deduped recipient
func (r *mutationResolver) processTestEmails(ctx context.Context, state *testEmailState) error {
	for _, recipient := range state.recipients {
		req, err := r.buildCampaignEmailDispatchRequest(ctx, state.rt, state.campaignObj, false, false, recipient, nil)
		if err != nil {
			return err
		}

		if _, err := state.rt.Dispatch(ctx, req); err != nil {
			logx.FromContext(ctx).Error().Err(err).Str("campaign_id", state.campaignObj.ID).Msg("failed dispatching campaign test email")

			return err
		}

		state.queued++
	}

	return nil
}

// buildTestEmailPayload fetches the final campaign state and constructs the response
func (r *mutationResolver) buildTestEmailPayload(ctx context.Context, state *testEmailState) (*model.CampaignTestEmailPayload, error) {
	query, err := state.client.Campaign.Query().
		Where(campaign.ID(state.campaignObj.ID)).
		CollectFields(ctx)
	if err != nil {
		return nil, parseRequestError(ctx, err, common.Action{Action: common.ActionGet, Object: "campaign"})
	}

	finalResult, err := query.Only(ctx)
	if err != nil {
		return nil, parseRequestError(ctx, err, common.Action{Action: common.ActionGet, Object: "campaign"})
	}

	return &model.CampaignTestEmailPayload{
		Campaign:     finalResult,
		QueuedCount:  state.queued,
		SkippedCount: state.skipped,
	}, nil
}
