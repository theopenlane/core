package graphapi

import (
	"context"
	"encoding/json"
	"time"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/jobspec"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/campaign"
	"github.com/theopenlane/core/v2/internal/ent/generated/campaigntarget"
	"github.com/theopenlane/core/v2/internal/ent/generated/emailtemplate"
	"github.com/theopenlane/core/v2/internal/graphapi/common"
	"github.com/theopenlane/core/v2/internal/graphapi/model"
	emaildef "github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	intruntime "github.com/theopenlane/core/v2/internal/integrations/runtime"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/rout"
)

// Campaign dispatch action aliases keep gql layer aligned with jobspec values.
const (
	campaignDispatchActionLaunch           = jobspec.CampaignDispatchActionLaunch
	campaignDispatchActionResend           = jobspec.CampaignDispatchActionResend
	campaignDispatchActionResendIncomplete = jobspec.CampaignDispatchActionResendIncomplete
)

// campaignDispatchOptions captures dispatch intent and scheduling input.
type campaignDispatchOptions struct {
	Action      jobspec.CampaignDispatchAction
	ScheduledAt *models.DateTime
}

// campaignDispatchState holds state accumulated during dispatch processing.
type campaignDispatchState struct {
	campaignObj    *generated.Campaign
	opts           campaignDispatchOptions
	resend         bool
	includeOverdue bool
	scheduleAt     *time.Time
	shouldSchedule bool
	now            time.Time
	queuedCount    int
	skippedCount   int
}

// dispatchCampaign coordinates immediate or scheduled dispatch of a campaign.
func (r *mutationResolver) dispatchCampaign(ctx context.Context, campaignID string, opts campaignDispatchOptions) (*model.CampaignLaunchPayload, error) {
	state, err := r.initCampaignDispatch(ctx, campaignID, opts)
	if err != nil {
		return nil, err
	}

	if err := r.processDispatchTargets(ctx, state); err != nil {
		return nil, err
	}

	if err := r.updateCampaignAfterDispatch(ctx, state); err != nil {
		return nil, err
	}

	return r.buildDispatchPayload(ctx, state)
}

// initCampaignDispatch validates and initializes the dispatch state.
func (r *mutationResolver) initCampaignDispatch(ctx context.Context, campaignID string, opts campaignDispatchOptions) (*campaignDispatchState, error) {
	if campaignID == "" {
		return nil, rout.NewMissingRequiredFieldError("campaignID")
	}

	campaignObj, err := withTransactionalMutation(ctx).Campaign.Query().Where(campaign.ID(campaignID)).WithEmailTemplate(selectEmailTemplateKey).Only(ctx)
	if err != nil {
		return nil, parseRequestError(ctx, err, common.Action{Action: common.ActionGet, Object: "campaign"})
	}

	if err := r.validateCampaignDispatch(ctx, campaignObj); err != nil {
		return nil, err
	}

	resend, includeOverdue, err := campaignDispatchBehavior(opts.Action)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	scheduleAt, err := resolveCampaignScheduleAt(now, campaignObj, opts.Action, opts.ScheduledAt)
	if err != nil {
		return nil, err
	}

	return &campaignDispatchState{
		campaignObj:    campaignObj,
		opts:           opts,
		resend:         resend,
		includeOverdue: includeOverdue,
		scheduleAt:     scheduleAt,
		shouldSchedule: scheduleAt != nil && scheduleAt.After(now),
		now:            now,
	}, nil
}

// validateCampaignDispatch checks permissions and campaign state for dispatch eligibility.
func (r *mutationResolver) validateCampaignDispatch(ctx context.Context, campaignObj *generated.Campaign) error {
	ctx, err := common.SetOrganizationInAuthContext(ctx, &campaignObj.OwnerID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to set organization in auth context")
		return rout.ErrPermissionDenied
	}

	if err := r.ensureCampaignEditAccess(ctx, campaignObj.ID); err != nil {
		return err
	}

	if campaignObj.Status == enums.CampaignStatusCompleted || campaignObj.Status == enums.CampaignStatusCanceled {
		return ErrCampaignDispatchInactive
	}

	if err := ensureCampaignAssessment(ctx, campaignObj); err != nil {
		return err
	}

	return validateCampaignContentSource(campaignObj)
}

// ensureCampaignAssessment backfills the assessment for questionnaire campaigns created with only a
// questionnaire template reference, creating an assessment from the template and linking it to the
// campaign. The assessment create inherits the template jsonconfig and uischema via the assessment hook
func ensureCampaignAssessment(ctx context.Context, campaignObj *generated.Campaign) error {
	if campaignObj.CampaignType != enums.CampaignTypeQuestionnaire || campaignObj.AssessmentID != "" || campaignObj.TemplateID == "" {
		return nil
	}

	client := withTransactionalMutation(ctx)

	templateObj, err := client.Template.Get(ctx, campaignObj.TemplateID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("campaign_id", campaignObj.ID).Str("template_id", campaignObj.TemplateID).Msg("failed loading template for assessment backfill")

		return parseRequestError(ctx, err, common.Action{Action: common.ActionGet, Object: "template"})
	}

	assessmentObj, err := client.Assessment.Create().
		SetName(templateObj.Name).
		SetTemplateID(templateObj.ID).
		SetOwnerID(campaignObj.OwnerID).
		Save(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("campaign_id", campaignObj.ID).Str("template_id", templateObj.ID).Msg("failed creating assessment for questionnaire campaign")

		return parseRequestError(ctx, err, common.Action{Action: common.ActionCreate, Object: "assessment"})
	}

	if err := client.Campaign.UpdateOneID(campaignObj.ID).SetAssessmentID(assessmentObj.ID).Exec(ctx); err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("campaign_id", campaignObj.ID).Str("assessment_id", assessmentObj.ID).Msg("failed linking backfilled assessment to campaign")

		return parseRequestError(ctx, err, common.Action{Action: common.ActionUpdate, Object: "campaign"})
	}

	campaignObj.AssessmentID = assessmentObj.ID

	return nil
}

// validateCampaignContentSource ensures the campaign references the content source its type renders from
func validateCampaignContentSource(campaignObj *generated.Campaign) error {
	switch campaignObj.CampaignType {
	case enums.CampaignTypeQuestionnaire:
		if campaignObj.AssessmentID == "" {
			return ErrCampaignMissingAssessmentID
		}
	case enums.CampaignTypeTrustCenterUpdate:
		// trust center update campaigns render through the system trust center update
		// operation with content from the campaign metadata, so no template is required
		if campaignObj.TrustCenterID == nil {
			return ErrCampaignMissingTrustCenter
		}
	default:
		if campaignObj.EmailTemplateID == "" {
			return ErrCampaignMissingEmailTemplate
		}
	}

	return validateCampaignEmailTemplate(campaignObj)
}

// selectEmailTemplateKey limits an eager-loaded email template to its key
func selectEmailTemplateKey(q *generated.EmailTemplateQuery) {
	q.Select(emailtemplate.FieldKey)
}

// validateCampaignEmailTemplate ensures the eager-loaded email template fits the campaign type
func validateCampaignEmailTemplate(campaignObj *generated.Campaign) error {
	templateObj := campaignObj.Edges.EmailTemplate
	if templateObj == nil || campaignObj.CampaignType == enums.CampaignTypeTrustCenterUpdate {
		return nil
	}

	return emaildef.ValidateCampaignTemplateKey(campaignObj.CampaignType, templateObj.Key)
}

// processDispatchTargets counts total targets and, for immediate dispatch,
// delegates to the appropriate email operation via the integration runtime.
// Actual sent/skipped/failed counts are determined by the async operation
func (r *mutationResolver) processDispatchTargets(ctx context.Context, state *campaignDispatchState) error {
	totalCount, err := withTransactionalMutation(ctx).CampaignTarget.Query().
		Where(campaigntarget.CampaignIDEQ(state.campaignObj.ID)).
		Count(ctx)
	if err != nil {
		return parseRequestError(ctx, err, common.Action{Action: common.ActionGet, Object: "campaigntarget"})
	}

	state.queuedCount = totalCount

	if state.shouldSchedule {
		return nil
	}

	// trust center update campaigns materialize their targets from the trust center's subscribers
	// at send time (inside the email operation), so dispatch even when no targets exist yet
	if totalCount == 0 && state.campaignObj.CampaignType != enums.CampaignTypeTrustCenterUpdate {
		return nil
	}

	return r.dispatchCampaignOperation(ctx, state)
}

// dispatchCampaignOperation dispatches the campaign email operation through the
// integration runtime. It performs an active lookup for the email integration at
// dispatch time so integrations created after campaign creation are picked up
func (r *mutationResolver) dispatchCampaignOperation(ctx context.Context, state *campaignDispatchState) error {
	rt := intruntime.Default()
	if rt == nil {
		return ErrCampaignDispatchRuntimeRequired
	}

	req, err := r.buildCampaignEmailDispatchRequest(ctx, rt, state.campaignObj, state.resend, state.includeOverdue, emaildef.CampaignTestRecipient{}, nil)
	if err != nil {
		return err
	}

	if _, err := rt.Dispatch(ctx, req); err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("campaign_id", state.campaignObj.ID).Msg("failed dispatching campaign operation")

		return err
	}

	return nil
}

// updateCampaignAfterDispatch updates campaign status based on scheduled vs immediate dispatch.
func (r *mutationResolver) updateCampaignAfterDispatch(ctx context.Context, state *campaignDispatchState) error {
	if state.shouldSchedule {
		return r.updateCampaignForScheduledDispatch(ctx, state)
	}
	return r.updateCampaignForImmediateDispatch(ctx, state)
}

// updateCampaignForScheduledDispatch enqueues the job and persists schedule
// metadata for both initial launches and scheduled resends
func (r *mutationResolver) updateCampaignForScheduledDispatch(ctx context.Context, state *campaignDispatchState) error {
	if err := r.enqueueCampaignDispatchJob(ctx, state); err != nil {
		return parseRequestError(ctx, err, common.Action{Action: common.ActionCreate, Object: "campaign"})
	}

	update := withTransactionalMutation(ctx).Campaign.UpdateOneID(state.campaignObj.ID)

	if state.scheduleAt != nil {
		update.SetScheduledAt(models.DateTime(*state.scheduleAt))
	}

	switch state.opts.Action {
	case campaignDispatchActionLaunch:
		update.SetStatus(enums.CampaignStatusScheduled).
			SetIsActive(false)
	case campaignDispatchActionResend, campaignDispatchActionResendIncomplete:
		update.AddResendCount(1)
	}

	if err := update.Exec(ctx); err != nil {
		return parseRequestError(ctx, err, common.Action{Action: common.ActionUpdate, Object: "campaign"})
	}

	return nil
}

// updateCampaignForImmediateDispatch sets the campaign to active and updates timestamps.
func (r *mutationResolver) updateCampaignForImmediateDispatch(ctx context.Context, state *campaignDispatchState) error {
	update := withTransactionalMutation(ctx).Campaign.UpdateOneID(state.campaignObj.ID).
		SetStatus(enums.CampaignStatusActive).
		SetIsActive(true)

	if state.campaignObj.LaunchedAt == nil || state.campaignObj.LaunchedAt.IsZero() {
		update.SetLaunchedAt(models.DateTime(state.now))
	}

	if state.resend && state.queuedCount > 0 {
		update.SetLastResentAt(models.DateTime(state.now)).
			AddResendCount(1)
	}

	if err := update.Exec(ctx); err != nil {
		return parseRequestError(ctx, err, common.Action{Action: common.ActionUpdate, Object: "campaign"})
	}

	return nil
}

// buildDispatchPayload fetches the final campaign state and constructs the response.
func (r *mutationResolver) buildDispatchPayload(ctx context.Context, state *campaignDispatchState) (*model.CampaignLaunchPayload, error) {
	query, err := withTransactionalMutation(ctx).Campaign.Query().
		Where(campaign.ID(state.campaignObj.ID)).
		CollectFields(ctx)
	if err != nil {
		return nil, parseRequestError(ctx, err, common.Action{Action: common.ActionGet, Object: "campaign"})
	}

	finalResult, err := query.Only(ctx)
	if err != nil {
		return nil, parseRequestError(ctx, err, common.Action{Action: common.ActionGet, Object: "campaign"})
	}

	return &model.CampaignLaunchPayload{
		Campaign:     finalResult,
		QueuedCount:  state.queuedCount,
		SkippedCount: state.skippedCount,
	}, nil
}

// campaignDispatchBehavior resolves resend and overdue handling based on the action.
func campaignDispatchBehavior(action jobspec.CampaignDispatchAction) (bool, bool, error) {
	switch action {
	case campaignDispatchActionLaunch:
		return false, false, nil
	case campaignDispatchActionResend:
		return true, false, nil
	case campaignDispatchActionResendIncomplete:
		return true, true, nil
	default:
		return false, false, ErrCampaignDispatchActionUnsupported
	}
}

// resolveCampaignScheduleAt chooses the effective schedule time for a dispatch action.
func resolveCampaignScheduleAt(now time.Time, campaignObj *generated.Campaign, action jobspec.CampaignDispatchAction, input *models.DateTime) (*time.Time, error) {
	if input != nil && !input.IsZero() {
		scheduled := time.Time(*input)
		if scheduled.Before(now) {
			return nil, ErrCampaignDispatchScheduledAtInPast
		}

		return &scheduled, nil
	}

	if action == campaignDispatchActionLaunch && campaignObj != nil && campaignObj.ScheduledAt != nil && !campaignObj.ScheduledAt.IsZero() {
		scheduled := time.Time(*campaignObj.ScheduledAt)
		if scheduled.After(now) {
			return &scheduled, nil
		}
	}

	return nil, nil
}

// buildCampaignEmailDispatchRequest constructs the integration dispatch request for the campaign email operation
func (r *mutationResolver) buildCampaignEmailDispatchRequest(ctx context.Context, rt *intruntime.Runtime, campaignObj *generated.Campaign, resend bool, includeOverdue bool, testRecipient emaildef.CampaignTestRecipient, scheduledAt *time.Time) (types.DispatchRequest, error) {
	if campaignObj == nil {
		return types.DispatchRequest{}, emaildef.ErrCampaignNotFound
	}

	operation := emaildef.SendCampaignOp.Name()
	config, err := json.Marshal(emaildef.SendBrandedCampaignRequest{
		CampaignID:            campaignObj.ID,
		Resend:                resend,
		IncludeOverdue:        includeOverdue,
		CampaignTestRecipient: testRecipient,
	})
	if campaignObj.CampaignType == enums.CampaignTypeQuestionnaire {
		operation = emaildef.SendQuestionnaireCampaignOp.Name()
		config, err = json.Marshal(emaildef.SendQuestionnaireCampaignRequest{
			CampaignID:            campaignObj.ID,
			Resend:                resend,
			IncludeOverdue:        includeOverdue,
			CampaignTestRecipient: testRecipient,
		})
	}
	if err != nil {
		return types.DispatchRequest{}, err
	}

	integrationID, err := rt.ResolveOwnerIntegration(ctx, emaildef.DefinitionID.ID(), campaignObj.OwnerID, func(inst *generated.Integration) bool {
		return inst.CampaignEmail
	})
	if err != nil {
		return types.DispatchRequest{}, err
	}

	return types.DispatchRequest{
		IntegrationID: integrationID,
		DefinitionID:  emaildef.DefinitionID.ID(),
		OwnerID:       campaignObj.OwnerID,
		Operation:     operation,
		Config:        config,
		RunType:       enums.IntegrationRunTypeEvent,
		ScheduledAt:   scheduledAt,
		Runtime:       integrationID == "",
	}, nil
}

// enqueueCampaignDispatchJob schedules a campaign dispatch through the integration
// framework with deferred execution at the specified time. Uses the customer
// integration when available, falling back to the runtime provider
func (r *mutationResolver) enqueueCampaignDispatchJob(ctx context.Context, state *campaignDispatchState) error {
	if state == nil || state.campaignObj == nil || state.scheduleAt == nil {
		return ErrCampaignDispatchScheduleRequired
	}

	rt := intruntime.Default()
	if rt == nil {
		return ErrCampaignDispatchRuntimeRequired
	}

	req, err := r.buildCampaignEmailDispatchRequest(ctx, rt, state.campaignObj, state.resend, state.includeOverdue, emaildef.CampaignTestRecipient{}, state.scheduleAt)
	if err != nil {
		return err
	}

	if _, err := rt.Dispatch(ctx, req); err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("campaign_id", state.campaignObj.ID).Msg("failed scheduling campaign dispatch")

		return err
	}

	return nil
}

// ensureCampaignEditAccess verifies the caller can edit the campaign.
func (r *mutationResolver) ensureCampaignEditAccess(ctx context.Context, campaignID string) error {
	ctx = logx.WithField(ctx, "campaign_id", campaignID)

	caller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return auth.ErrNoAuthUser
	}

	if caller.Has(auth.CapSystemAdmin) {
		return nil
	}

	if caller.SubjectID == "" {
		return parseRequestError(ctx, auth.ErrNoAuthUser, common.Action{Action: common.ActionGet, Object: "user"})
	}

	allow, err := r.db.Authz.CheckAccess(ctx, fgax.AccessCheck{
		Relation:    fgax.CanEdit,
		ObjectType:  generated.TypeCampaign,
		ObjectID:    campaignID,
		SubjectType: caller.SubjectType(),
		SubjectID:   caller.SubjectID,
	})
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("error checking campaign edit access")

		return err
	}
	if !allow {
		logx.FromContext(ctx).Warn().Msg("access denied to edit campaign")

		return newPermissionDeniedError()
	}
	return nil
}
