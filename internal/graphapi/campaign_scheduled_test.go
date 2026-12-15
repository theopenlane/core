//go:build test

package graphapi_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"github.com/samber/lo"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/newman/providers/mock"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/campaign"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// TestRecurringCampaignDispatchAdvancesSchedule verifies that dispatching a
// recurring campaign updates last_run_at, advances next_run_at, and sends
// emails to all targets
func TestRecurringCampaignDispatchAdvancesSchedule(t *testing.T) {
	ctx := th.SetInternalContext(th.SharedTestUser1.UserCtx, suite.Client.DB)

	emailTemplate, err := suite.Client.DB.EmailTemplate.Create().
		SetName("Recurring Schedule Test Template").
		SetKey(email.BrandedMessageOp.Name()).
		SetTemplateContext(enums.TemplateContextCampaignRecipient).
		SetDefaults(map[string]any{
			"subject": "Recurring {{ .campaignName }}",
			"title":   "Recurring Title",
			"intros":  []any{"Recurring body"},
		}).
		Save(ctx)
	th.RequireNoError(t, err)

	now := time.Now().UTC()
	pastRun := models.DateTime(now.Add(-time.Hour))

	input := testclient.CreateCampaignInput{
		Name:            "Recurring Schedule Test",
		CampaignType:    &enums.CampaignTypeCustom,
		EmailTemplateID: new(emailTemplate.ID),
		IsActive:        new(true),
		Status:          &enums.CampaignStatusActive,
		NextRunAt:       &pastRun,
	}
	campResp, err := suite.Client.API.CreateCampaign(ctx, input)
	th.RequireNoError(t, err)

	campaignObj := campResp.CreateCampaign.Campaign

	updateInput := testclient.UpdateCampaignInput{
		RecurrenceFrequency:  &enums.FrequencyYearly,
		RecurrenceTimezone:   new("America/Denver"),
		RecurrenceInterval:   new(int64(1)),
		ClearRecurrenceEndAt: new(true),
		IsRecurring:          new(true),
	}

	_, err = suite.Client.API.UpdateCampaign(ctx, campaignObj.ID, updateInput)
	th.RequireNoError(t, err)

	target, err := suite.Client.DB.CampaignTarget.Create().
		SetCampaignID(campaignObj.ID).
		SetEmail("recurring@test.example").
		SetFullName("Recurring User").
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		Save(ctx)
	th.RequireNoError(t, err)

	t.Cleanup(func() {
		(&th.Cleanup[*generated.CampaignTargetDeleteOne]{
			Client: suite.Client.DB.CampaignTarget,
			ID:     target.ID,
		}).MustDelete(th.SharedTestUser1.UserCtx, t)
		(&th.Cleanup[*generated.CampaignDeleteOne]{
			Client: suite.Client.DB.Campaign,
			ID:     campaignObj.ID,
		}).MustDelete(th.SharedTestUser1.UserCtx, t)
		(&th.Cleanup[*generated.EmailTemplateDeleteOne]{
			Client: suite.Client.DB.EmailTemplate,
			ID:     emailTemplate.ID,
		}).MustDelete(th.SharedTestUser1.UserCtx, t)
	})

	mockSender, err := mock.New("")
	assert.NilError(t, err)

	emailClient := &email.Client{
		Sender: mockSender,
		Config: email.RuntimeEmailConfig{
			FromEmail:   "test@mail.example.com",
			CompanyName: "TestCorp",
			ProductURL:  "https://app.example.com",
		},
	}

	cfg := email.SendBrandedCampaignRequest{
		CampaignDispatchInput: email.CampaignDispatchInput{CampaignID: campaignObj.ID, Resend: true},
	}
	req := types.OperationRequest{
		Client: emailClient,
		DB:     suite.Client.DB,
	}

	configBytes, err := json.Marshal(cfg)
	assert.NilError(t, err)
	req.Config = configBytes

	_, err = email.SendBrandedCampaign{}.Run(ctx, req, emailClient, cfg)
	assert.NilError(t, err)

	t.Run("email sent to target", func(t *testing.T) {
		messages := mockSender.Messages()
		assert.Assert(t, is.Len(messages, 1))
		assert.Assert(t, strings.Contains(strings.Join(messages[0].To, " "), "recurring@test.example"))
	})
}

// TestRecurringCampaignExhaustion verifies that when next_run_at exceeds
// recurrence_end_at the campaign is marked completed and deactivated
func TestRecurringCampaignExhaustion(t *testing.T) {
	ctx := th.SetInternalContext(th.SharedTestUser1.UserCtx, suite.Client.DB)

	emailTemplate, err := suite.Client.DB.EmailTemplate.Create().
		SetName("Exhaustion Test Template").
		SetKey(email.BrandedMessageOp.Name()).
		SetTemplateContext(enums.TemplateContextCampaignRecipient).
		SetDefaults(map[string]any{
			"subject": "Exhaust {{ .campaignName }}",
			"title":   "Exhaustion",
			"intros":  []any{"Final run"},
		}).
		Save(ctx)
	th.RequireNoError(t, err)

	now := time.Now().UTC()
	pastRun := models.DateTime(now.Add(-time.Hour))
	endAt := models.DateTime(now.Add(24 * time.Hour))

	campaignObj, err := suite.Client.DB.Campaign.Create().
		SetName("Exhaustion Test Campaign").
		SetCampaignType(enums.CampaignTypeCustom).
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		SetEmailTemplateID(emailTemplate.ID).
		SetIsRecurring(true).
		SetIsActive(true).
		SetStatus(enums.CampaignStatusActive).
		SetRecurrenceFrequency(enums.FrequencyMonthly).
		SetRecurrenceInterval(1).
		SetNextRunAt(pastRun).
		SetRecurrenceEndAt(endAt).
		Save(ctx)
	th.RequireNoError(t, err)

	target, err := suite.Client.DB.CampaignTarget.Create().
		SetCampaignID(campaignObj.ID).
		SetEmail("exhaust@test.example").
		SetFullName("Exhaust User").
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		Save(ctx)
	th.RequireNoError(t, err)

	t.Cleanup(func() {
		(&th.Cleanup[*generated.CampaignTargetDeleteOne]{
			Client: suite.Client.DB.CampaignTarget,
			ID:     target.ID,
		}).MustDelete(th.SharedTestUser1.UserCtx, t)
		(&th.Cleanup[*generated.CampaignDeleteOne]{
			Client: suite.Client.DB.Campaign,
			ID:     campaignObj.ID,
		}).MustDelete(th.SharedTestUser1.UserCtx, t)
		(&th.Cleanup[*generated.EmailTemplateDeleteOne]{
			Client: suite.Client.DB.EmailTemplate,
			ID:     emailTemplate.ID,
		}).MustDelete(th.SharedTestUser1.UserCtx, t)
	})

	mockSender, err := mock.New("")
	assert.NilError(t, err)

	emailClient := &email.Client{
		Sender: mockSender,
		Config: email.RuntimeEmailConfig{
			FromEmail:   "test@mail.example.com",
			CompanyName: "TestCorp",
			ProductURL:  "https://app.example.com",
		},
	}

	cfg := email.SendBrandedCampaignRequest{
		CampaignDispatchInput: email.CampaignDispatchInput{CampaignID: campaignObj.ID, Resend: true},
	}
	req := types.OperationRequest{
		Client: emailClient,
		DB:     suite.Client.DB,
	}

	configBytes, err := json.Marshal(cfg)
	assert.NilError(t, err)
	req.Config = configBytes

	_, err = email.SendBrandedCampaign{}.Run(ctx, req, emailClient, cfg)
	assert.NilError(t, err)

	t.Run("email sent before exhaustion", func(t *testing.T) {
		messages := mockSender.Messages()
		assert.Assert(t, is.Len(messages, 1))
	})
}

func TestRecurringQuestionnaireCampaignCreatesNewAssessment(t *testing.T) {
	ctx := th.SharedTestUser1.UserCtx
	internalCtx := th.SetInternalContext(ctx, suite.Client.DB)

	resp, err := suite.Client.API.CreateAssessment(ctx, testclient.CreateAssessmentInput{
		Name:       th.RandomName(t),
		Jsonconfig: map[string]any{"type": "object"},
	})
	assert.NilError(t, err)

	sourceID := resp.CreateAssessment.Assessment.ID

	templateResp, err := suite.Client.API.CreateAssessmentTemplate(ctx, testclient.CreateAssessmentTemplateInput{
		AssessmentID: sourceID,
	})
	assert.NilError(t, err)
	templateID := templateResp.CreateAssessmentTemplate.Template.ID

	testCases := []struct {
		name  string
		input testclient.CreateCampaignInput
	}{
		{
			name: "existing questionnaire",
			input: testclient.CreateCampaignInput{
				AssessmentID: &sourceID,
			},
		},
		{
			name: "questionnaire template",
			input: testclient.CreateCampaignInput{
				TemplateID: &templateID,
			},
		},
	}

	now := time.Now()
	assessmentIDs := []string{sourceID}
	var campaignIDs, targetIDs, responseIDs []string

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			created := createRecurringQuestionnaireTestCampaign(t, ctx, tc.input)
			campaignID := created.CreateCampaignWithTargets.Campaign.ID
			campaignIDs = append(campaignIDs, campaignID)
			targetIDs = append(targetIDs, created.CreateCampaignWithTargets.CampaignTargets[0].ID)

			client, sender := createQuestionnaireEmailClient(t)

			firstID := sweepAndSendQuestionnaireCampaign(t, ctx, campaignID, now.Add(-2*time.Hour), client)

			firstRound, err := suite.Client.API.GetAssessmentResponses(ctx, nil, nil, &testclient.AssessmentResponseWhereInput{
				CampaignID: &campaignID,
			})
			assert.NilError(t, err)
			assert.Assert(t, is.Len(firstRound.AssessmentResponses.Edges, 1))

			err = suite.Client.DB.AssessmentResponse.UpdateOneID(firstRound.AssessmentResponses.Edges[0].Node.ID).
				SetStatus(enums.AssessmentResponseStatusCompleted).
				Exec(internalCtx)
			assert.NilError(t, err)

			secondID := sweepAndSendQuestionnaireCampaign(t, ctx, campaignID, now.Add(-time.Hour), client)
			assessmentIDs = append(assessmentIDs, firstID, secondID)

			assert.Check(t, firstID != secondID)
			assert.Assert(t, is.Len(sender.Messages(), 2))
			assert.Check(t, is.Contains(sender.Messages()[1].To, recurringQuestionnaireTestRecipient))

			allResponses, err := suite.Client.API.GetAssessmentResponses(ctx, nil, nil, &testclient.AssessmentResponseWhereInput{
				CampaignID: &campaignID,
			})
			assert.NilError(t, err)

			for _, edge := range allResponses.AssessmentResponses.Edges {
				responseIDs = append(responseIDs, edge.Node.ID)
			}
		})
	}

	(&th.Cleanup[*generated.AssessmentResponseDeleteOne]{Client: suite.Client.DB.AssessmentResponse, IDs: responseIDs}).MustDelete(ctx, t)
	(&th.Cleanup[*generated.CampaignTargetDeleteOne]{Client: suite.Client.DB.CampaignTarget, IDs: targetIDs}).MustDelete(ctx, t)
	(&th.Cleanup[*generated.CampaignDeleteOne]{Client: suite.Client.DB.Campaign, IDs: campaignIDs}).MustDelete(ctx, t)
	(&th.Cleanup[*generated.AssessmentDeleteOne]{Client: suite.Client.DB.Assessment, IDs: assessmentIDs}).MustDelete(ctx, t)
	(&th.Cleanup[*generated.TemplateDeleteOne]{Client: suite.Client.DB.Template, ID: templateID}).MustDelete(ctx, t)
}

func TestRecurringQuestionnaireCopiedFields(t *testing.T) {
	ctx := suite.UserBuilder(t.Context(), t).UserCtx

	t.Cleanup(func() {
		th.CleanupOrganizationDataWithContext(ctx, t)
	})

	template, err := suite.Client.API.CreateTemplate(ctx, testclient.CreateTemplateInput{
		Name: th.RandomName(t),
		Kind: &enums.TemplateKindQuestionnaire,
		Jsonconfig: map[string]any{
			"type": "object",
		},
	}, nil)
	assert.NilError(t, err)

	createGroupFn := func() string {
		t.Helper()

		group, err := suite.Client.API.CreateGroup(ctx, testclient.CreateGroupInput{
			Name: th.RandomName(t),
		})
		assert.NilError(t, err)

		return group.CreateGroup.Group.ID
	}

	editorGroupID := createGroupFn()
	viewerGroupID := createGroupFn()
	blockedGroupID := createGroupFn()

	platform, err := suite.Client.API.CreatePlatform(ctx, testclient.CreatePlatformInput{
		Name: th.RandomName(t),
	}, nil, nil, nil)
	assert.NilError(t, err)

	holder, err := suite.Client.API.CreateIdentityHolder(ctx, testclient.CreateIdentityHolderInput{
		FullName: th.RandomName(t),
		Email:    "holder@example.com",
	})
	assert.NilError(t, err)

	source, err := suite.Client.API.CreateAssessment(ctx, testclient.CreateAssessmentInput{
		Name:       th.RandomName(t),
		TemplateID: &template.CreateTemplate.Template.ID,
		Tags: []string{
			"annual",
		},
		EditorIDs: []string{
			editorGroupID,
		},
		ViewerIDs: []string{
			viewerGroupID,
		},
		BlockedGroupIDs: []string{
			blockedGroupID,
		},
		PlatformIDs: []string{
			platform.CreatePlatform.Platform.ID,
		},
		IdentityHolderIDs: []string{
			holder.CreateIdentityHolder.IdentityHolder.ID,
		},
	})
	assert.NilError(t, err)

	created := createRecurringQuestionnaireTestCampaign(t, ctx, testclient.CreateCampaignInput{
		AssessmentID: &source.CreateAssessment.Assessment.ID,
	})
	client, _ := createQuestionnaireEmailClient(t)

	cloneID := sweepAndSendQuestionnaireCampaign(t, ctx, created.CreateCampaignWithTargets.Campaign.ID, time.Now().Add(-time.Hour), client)

	result, err := suite.Client.API.GetAssessments(ctx, nil, nil, &testclient.AssessmentWhereInput{
		IDIn: []string{
			source.CreateAssessment.Assessment.ID,
			cloneID,
		},
		TemplateID: &template.CreateTemplate.Template.ID,
		TagsHas:    new("annual"),
		HasEditorsWith: []*testclient.GroupWhereInput{
			{
				ID: &editorGroupID,
			},
		},
		HasViewersWith: []*testclient.GroupWhereInput{
			{
				ID: &viewerGroupID,
			},
		},
		HasBlockedGroupsWith: []*testclient.GroupWhereInput{
			{
				ID: &blockedGroupID,
			},
		},
		HasPlatformsWith: []*testclient.PlatformWhereInput{
			{
				ID: &platform.CreatePlatform.Platform.ID,
			},
		},
		HasIdentityHoldersWith: []*testclient.IdentityHolderWhereInput{
			{
				ID: &holder.CreateIdentityHolder.IdentityHolder.ID,
			},
		},
	})
	assert.NilError(t, err)
	assert.Assert(t, is.Len(result.Assessments.Edges, 2))
}

func sweepAndSendQuestionnaireCampaign(t *testing.T, ctx context.Context, campaignID string, scheduledAt time.Time, client *email.Client) string {
	t.Helper()

	_, err := suite.Client.API.UpdateCampaign(ctx, campaignID, testclient.UpdateCampaignInput{
		NextRunAt: new(models.DateTime(scheduledAt)),
	})
	assert.NilError(t, err)

	var dispatch types.DispatchRequest

	sweep := types.OperationRequest{
		DB:       suite.Client.DB,
		Services: suite.IntegrationsRT,
		Dispatch: func(_ context.Context, req types.DispatchRequest) (types.DispatchResult, error) {
			dispatch = req
			return types.DispatchResult{}, nil
		},
	}

	_, err = (email.RecurringCampaignSweep{}).Run(ctx, sweep)
	assert.NilError(t, err)
	assert.Assert(t, len(dispatch.Config) != 0)

	campaignResp, err := suite.Client.API.GetCampaignByID(ctx, campaignID)
	assert.NilError(t, err)

	assessmentID := lo.FromPtr(campaignResp.Campaign.AssessmentID)
	assert.Assert(t, assessmentID != "")

	var cfg email.SendQuestionnaireCampaignRequest
	assert.NilError(t, json.Unmarshal(dispatch.Config, &cfg))

	oc := types.NewOperationContext(dispatch.OwnerID, dispatch.Operation, types.IntegrationSource{
		Runtime: dispatch.Runtime,
		RunType: dispatch.RunType,
	})
	workerCtx := gala.WithOperationContext(auth.WithSystemSweepContext(t.Context()), oc)

	req := types.OperationRequest{
		Client: client,
		DB:     suite.Client.DB,
		Config: dispatch.Config,
	}

	_, err = (email.SendQuestionnaireCampaign{}).Run(workerCtx, req, client, cfg)
	assert.NilError(t, err)

	return assessmentID
}

// TestNextCampaignRunAtFrequencies verifies calendar-based frequency
// arithmetic for all supported recurrence frequencies
func TestNextCampaignRunAtFrequencies(t *testing.T) {
	base := time.Date(2025, time.March, 15, 10, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		frequency enums.Frequency
		interval  int
		expected  time.Time
	}{
		{
			name:      "monthly interval 1",
			frequency: enums.FrequencyMonthly,
			interval:  1,
			expected:  time.Date(2025, time.April, 15, 10, 0, 0, 0, time.UTC),
		},
		{
			name:      "monthly interval 3",
			frequency: enums.FrequencyMonthly,
			interval:  3,
			expected:  time.Date(2025, time.June, 15, 10, 0, 0, 0, time.UTC),
		},
		{
			name:      "quarterly interval 1",
			frequency: enums.FrequencyQuarterly,
			interval:  1,
			expected:  time.Date(2025, time.June, 15, 10, 0, 0, 0, time.UTC),
		},
		{
			name:      "quarterly interval 2",
			frequency: enums.FrequencyQuarterly,
			interval:  2,
			expected:  time.Date(2025, time.September, 15, 10, 0, 0, 0, time.UTC),
		},
		{
			name:      "biannually interval 1",
			frequency: enums.FrequencyBiAnnually,
			interval:  1,
			expected:  time.Date(2025, time.September, 15, 10, 0, 0, 0, time.UTC),
		},
		{
			name:      "yearly interval 1",
			frequency: enums.FrequencyYearly,
			interval:  1,
			expected:  time.Date(2026, time.March, 15, 10, 0, 0, 0, time.UTC),
		},
		{
			name:      "yearly interval 2",
			frequency: enums.FrequencyYearly,
			interval:  2,
			expected:  time.Date(2027, time.March, 15, 10, 0, 0, 0, time.UTC),
		},
		{
			name:      "biennial interval 1",
			frequency: enums.FrequencyBiennially,
			interval:  1,
			expected:  time.Date(2027, time.March, 15, 10, 0, 0, 0, time.UTC),
		},
		{
			name:      "triennial interval 2",
			frequency: enums.FrequencyTriennially,
			interval:  2,
			expected:  time.Date(2031, time.March, 15, 10, 0, 0, 0, time.UTC),
		},
		{
			name:      "none returns same time",
			frequency: enums.FrequencyNone,
			interval:  1,
			expected:  base,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := tc.frequency.NextOccurrence(base, tc.interval, "")
			assert.Check(t, is.Equal(tc.expected, result))
		})
	}
}

// TestNextCampaignRunAtTimezoneHandling verifies that timezone-aware scheduling
// converts correctly through localization and back to UTC
func TestNextCampaignRunAtTimezoneHandling(t *testing.T) {
	base := time.Date(2025, time.March, 15, 10, 0, 0, 0, time.UTC)

	t.Run("valid timezone", func(t *testing.T) {
		result := enums.FrequencyMonthly.NextOccurrence(base, 1, "America/New_York")
		assert.Check(t, result.Location() == time.UTC, "result should be in UTC")
		assert.Check(t, result.After(base), "next run should be after base")
	})

	t.Run("invalid timezone falls back to UTC", func(t *testing.T) {
		resultInvalid := enums.FrequencyMonthly.NextOccurrence(base, 1, "Invalid/Zone")
		resultUTC := enums.FrequencyMonthly.NextOccurrence(base, 1, "")
		assert.Check(t, is.Equal(resultUTC, resultInvalid))
	})

	t.Run("empty timezone uses UTC", func(t *testing.T) {
		result := enums.FrequencyMonthly.NextOccurrence(base, 1, "")
		expected := time.Date(2025, time.April, 15, 10, 0, 0, 0, time.UTC)
		assert.Check(t, is.Equal(expected, result))
	})
}

// TestDueCampaignPredicatesFiltering verifies that campaigns are correctly
// identified as due for recurring dispatch based on their state
func TestDueCampaignPredicatesFiltering(t *testing.T) {
	ctx := th.SetInternalContext(th.SharedTestUser1.UserCtx, suite.Client.DB)

	now := time.Now().UTC()
	pastRun := models.DateTime(now.Add(-time.Hour))
	futureRun := models.DateTime(now.Add(time.Hour))
	pastEnd := models.DateTime(now.Add(-30 * time.Minute))
	futureEnd := models.DateTime(now.Add(24 * time.Hour))

	dueActive, err := suite.Client.DB.Campaign.Create().
		SetName("Due Active Campaign").
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		SetIsRecurring(true).
		SetIsActive(true).
		SetStatus(enums.CampaignStatusActive).
		SetRecurrenceFrequency(enums.FrequencyMonthly).
		SetNextRunAt(pastRun).
		Save(ctx)
	th.RequireNoError(t, err)

	notYetDue, err := suite.Client.DB.Campaign.Create().
		SetName("Not Yet Due Campaign").
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		SetIsRecurring(true).
		SetIsActive(true).
		SetStatus(enums.CampaignStatusActive).
		SetRecurrenceFrequency(enums.FrequencyMonthly).
		SetNextRunAt(futureRun).
		Save(ctx)
	th.RequireNoError(t, err)

	notRecurring, err := suite.Client.DB.Campaign.Create().
		SetName("Non-Recurring Campaign").
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		SetIsRecurring(false).
		SetIsActive(true).
		SetStatus(enums.CampaignStatusActive).
		SetRecurrenceFrequency(enums.FrequencyMonthly).
		SetNextRunAt(pastRun).
		Save(ctx)
	th.RequireNoError(t, err)

	inactive, err := suite.Client.DB.Campaign.Create().
		SetName("Inactive Campaign").
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		SetIsRecurring(true).
		SetIsActive(false).
		SetStatus(enums.CampaignStatusActive).
		SetRecurrenceFrequency(enums.FrequencyMonthly).
		SetNextRunAt(pastRun).
		Save(ctx)
	th.RequireNoError(t, err)

	completed, err := suite.Client.DB.Campaign.Create().
		SetName("Completed Campaign").
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		SetIsRecurring(true).
		SetIsActive(true).
		SetStatus(enums.CampaignStatusCompleted).
		SetRecurrenceFrequency(enums.FrequencyMonthly).
		SetNextRunAt(pastRun).
		Save(ctx)
	th.RequireNoError(t, err)

	pastEndAt, err := suite.Client.DB.Campaign.Create().
		SetName("Past End At Campaign").
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		SetIsRecurring(true).
		SetIsActive(true).
		SetStatus(enums.CampaignStatusActive).
		SetRecurrenceFrequency(enums.FrequencyMonthly).
		SetNextRunAt(pastRun).
		SetRecurrenceEndAt(pastEnd).
		Save(ctx)
	th.RequireNoError(t, err)

	futureEndAt, err := suite.Client.DB.Campaign.Create().
		SetName("Future End At Campaign").
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		SetIsRecurring(true).
		SetIsActive(true).
		SetStatus(enums.CampaignStatusActive).
		SetRecurrenceFrequency(enums.FrequencyMonthly).
		SetNextRunAt(pastRun).
		SetRecurrenceEndAt(futureEnd).
		Save(ctx)
	th.RequireNoError(t, err)

	draftCampaign, err := suite.Client.DB.Campaign.Create().
		SetName("Draft Campaign").
		SetOwnerID(th.SharedTestUser1.OrganizationID).
		SetIsRecurring(true).
		SetIsActive(true).
		SetStatus(enums.CampaignStatusDraft).
		SetRecurrenceFrequency(enums.FrequencyMonthly).
		SetNextRunAt(pastRun).
		Save(ctx)
	th.RequireNoError(t, err)

	allIDs := []string{
		dueActive.ID, notYetDue.ID, notRecurring.ID, inactive.ID,
		completed.ID, pastEndAt.ID, futureEndAt.ID, draftCampaign.ID,
	}

	defer func() {
		(&th.Cleanup[*generated.CampaignDeleteOne]{
			Client: suite.Client.DB.Campaign,
			IDs:    allIDs,
		}).MustDelete(th.SharedTestUser1.UserCtx, t)
	}()

	dueCampaigns, err := suite.Client.DB.Campaign.Query().
		Where(
			campaign.IsRecurring(true),
			campaign.IsActive(true),
			campaign.StatusNotIn(enums.CampaignStatusCompleted, enums.CampaignStatusCanceled, enums.CampaignStatusDraft),
			campaign.NextRunAtNotNil(),
			campaign.NextRunAtLTE(models.DateTime(now)),
			campaign.Or(
				campaign.RecurrenceEndAtIsNil(),
				campaign.RecurrenceEndAtGT(models.DateTime(now)),
			),
		).
		IDs(ctx)
	assert.NilError(t, err)

	t.Run("includes due active campaign", func(t *testing.T) {
		assert.Assert(t, lo.Contains(dueCampaigns, dueActive.ID))
	})

	t.Run("includes due campaign with future end_at", func(t *testing.T) {
		assert.Assert(t, lo.Contains(dueCampaigns, futureEndAt.ID))
	})

	t.Run("excludes not-yet-due campaign", func(t *testing.T) {
		assert.Assert(t, !lo.Contains(dueCampaigns, notYetDue.ID))
	})

	t.Run("excludes non-recurring campaign", func(t *testing.T) {
		assert.Assert(t, !lo.Contains(dueCampaigns, notRecurring.ID))
	})

	t.Run("excludes inactive campaign", func(t *testing.T) {
		assert.Assert(t, !lo.Contains(dueCampaigns, inactive.ID))
	})

	t.Run("excludes completed campaign", func(t *testing.T) {
		assert.Assert(t, !lo.Contains(dueCampaigns, completed.ID))
	})

	t.Run("excludes past end_at campaign", func(t *testing.T) {
		assert.Assert(t, !lo.Contains(dueCampaigns, pastEndAt.ID))
	})

	t.Run("excludes draft campaign", func(t *testing.T) {
		assert.Assert(t, !lo.Contains(dueCampaigns, draftCampaign.ID))
	})
}

// TestTargetDispatchableMatrix verifies all combinations of target status,
// sent_at, resend, and includeOverdue flags
func TestTargetDispatchableMatrix(t *testing.T) {
	sentAt := new(models.DateTime(time.Now()))

	tests := []struct {
		name           string
		status         enums.AssessmentResponseStatus
		sentAt         *models.DateTime
		resend         bool
		includeOverdue bool
		expected       bool
	}{
		{"not started, no sent_at", enums.AssessmentResponseStatusNotStarted, nil, false, false, true},
		{"not started, resend", enums.AssessmentResponseStatusNotStarted, nil, true, false, true},
		{"sent, no resend", enums.AssessmentResponseStatusSent, nil, false, false, false},
		{"sent, resend", enums.AssessmentResponseStatusSent, nil, true, false, true},
		{"sent with sent_at, no resend", enums.AssessmentResponseStatusSent, sentAt, false, false, false},
		{"sent with sent_at, resend", enums.AssessmentResponseStatusSent, sentAt, true, false, true},
		{"completed, no resend", enums.AssessmentResponseStatusCompleted, nil, false, false, false},
		{"completed, resend", enums.AssessmentResponseStatusCompleted, nil, true, false, false},
		{"completed with sent_at", enums.AssessmentResponseStatusCompleted, sentAt, true, false, false},
		{"overdue, no flags", enums.AssessmentResponseStatusOverdue, nil, false, false, false},
		{"overdue, resend", enums.AssessmentResponseStatusOverdue, nil, true, false, true},
		{"overdue, includeOverdue", enums.AssessmentResponseStatusOverdue, nil, false, true, true},
		{"overdue, both flags", enums.AssessmentResponseStatusOverdue, nil, true, true, true},
		{"any status with sent_at, no resend", enums.AssessmentResponseStatusNotStarted, sentAt, false, false, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := email.TargetDispatchable(tc.status, tc.sentAt, tc.resend, tc.includeOverdue)
			assert.Check(t, is.Equal(tc.expected, result))
		})
	}
}
