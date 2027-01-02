package graphapi_test

import (
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated/note"
	"github.com/theopenlane/core/v2/internal/ent/generated/subscriber"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
)

// TestTrustCenterPostComplianceProgressDate covers the date a compliance progress update must carry
func TestTrustCenterPostComplianceProgressDate(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter
	ownerCtx := tcOrg.Owner.UserCtx
	dbCtx := th.SetInternalContext(ownerCtx, suite.Client.DB)

	accomplished := models.DateTime(time.Now().Add(-24 * time.Hour))

	post := func(input testclient.CreateNoteInput) error {
		input.Text = gofakeit.Sentence()

		_, err := suite.Client.API.UpdateTrustCenter(ownerCtx, trustCenter.ID, testclient.UpdateTrustCenterInput{AddPost: &input})

		return err
	}

	postID := func(t *testing.T, updateType enums.TrustCenterUpdateType) string {
		t.Helper()

		id, err := suite.Client.DB.Note.Query().Where(note.TrustCenterID(trustCenter.ID), note.UpdateTypeEQ(updateType)).OnlyID(dbCtx)
		assert.NilError(t, err)

		return id
	}

	t.Run("a general update needs no date", func(t *testing.T) {
		assert.NilError(t, post(testclient.CreateNoteInput{}))
		assert.NilError(t, post(testclient.CreateNoteInput{UpdateType: &enums.TrustCenterUpdateTypeSecurity}))
	})

	t.Run("a compliance progress update without a date is rejected", func(t *testing.T) {
		err := post(testclient.CreateNoteInput{UpdateType: &enums.TrustCenterUpdateTypeComplianceProgress})
		assert.ErrorContains(t, err, hooks.ErrDisplayDateRequired.Error())
	})

	t.Run("a compliance progress update with a date is saved", func(t *testing.T) {
		assert.NilError(t, post(testclient.CreateNoteInput{UpdateType: &enums.TrustCenterUpdateTypeComplianceProgress, DisplayDate: &accomplished}))
	})

	t.Run("the date cannot be removed from a compliance progress update", func(t *testing.T) {
		id := postID(t, enums.TrustCenterUpdateTypeComplianceProgress)

		err := suite.Client.DB.Note.UpdateOneID(id).ClearDisplayDate().Exec(dbCtx)
		assert.ErrorIs(t, err, hooks.ErrDisplayDateRequired)

		assert.NilError(t, suite.Client.DB.Note.UpdateOneID(id).SetText(gofakeit.Sentence()).Exec(dbCtx))
	})

	t.Run("an update cannot become compliance progress without a date", func(t *testing.T) {
		id := postID(t, enums.TrustCenterUpdateTypeSecurity)

		err := suite.Client.DB.Note.UpdateOneID(id).SetUpdateType(enums.TrustCenterUpdateTypeComplianceProgress).Exec(dbCtx)
		assert.ErrorIs(t, err, hooks.ErrDisplayDateRequired)

		assert.NilError(t, suite.Client.DB.Note.UpdateOneID(id).SetUpdateType(enums.TrustCenterUpdateTypeComplianceProgress).SetDisplayDate(accomplished).Exec(dbCtx))
	})

	th.CleanupOrganizationDataWithContext(ownerCtx, t)
}

// TestSubscriberSubscriptionTypes covers the kinds of update a subscriber can choose
func TestSubscriberSubscriptionTypes(t *testing.T) {
	t.Parallel()

	ctx := th.SharedTestUser1.UserCtx
	email := gofakeit.Email()

	t.Run("a kind of update that does not exist is rejected", func(t *testing.T) {
		_, err := suite.Client.API.CreateSubscriber(ctx, testclient.CreateSubscriberInput{Email: gofakeit.Email(), SubscriptionTypes: []string{"NEWSLETTER"}})
		assert.ErrorContains(t, err, hooks.ErrInvalidEnumValue.Error())
	})

	t.Run("the kinds of update chosen are saved", func(t *testing.T) {
		chosen := []string{enums.TrustCenterUpdateTypeSecurity.String(), enums.TrustCenterUpdateTypeChange.String()}

		resp, err := suite.Client.API.CreateSubscriber(ctx, testclient.CreateSubscriberInput{Email: email, SubscriptionTypes: chosen})
		assert.NilError(t, err)
		assert.Check(t, is.DeepEqual(chosen, resp.CreateSubscriber.Subscriber.SubscriptionTypes))
	})

	t.Run("a subscriber cannot add a kind of update that does not exist", func(t *testing.T) {
		_, err := suite.Client.API.UpdateSubscriber(ctx, email, testclient.UpdateSubscriberInput{AppendSubscriptionTypes: []string{"NEWSLETTER"}})
		assert.ErrorContains(t, err, hooks.ErrInvalidEnumValue.Error())

		_, err = suite.Client.API.UpdateSubscriber(ctx, email, testclient.UpdateSubscriberInput{SubscriptionTypes: []string{"NEWSLETTER"}})
		assert.ErrorContains(t, err, hooks.ErrInvalidEnumValue.Error())

		_, err = suite.Client.API.UpdateSubscriber(ctx, email, testclient.UpdateSubscriberInput{AppendSubscriptionTypes: []string{enums.TrustCenterUpdateTypeComplianceProgress.String()}})
		assert.NilError(t, err)

		saved, err := suite.Client.DB.Subscriber.Query().Where(subscriber.Email(email)).Only(th.SetInternalContext(ctx, suite.Client.DB))
		assert.NilError(t, err)
		assert.Check(t, is.DeepEqual([]enums.TrustCenterUpdateType{enums.TrustCenterUpdateTypeSecurity, enums.TrustCenterUpdateTypeChange, enums.TrustCenterUpdateTypeComplianceProgress}, saved.SubscriptionTypes))
	})

	_, err := suite.Client.API.DeleteSubscriber(ctx, email, nil)
	assert.NilError(t, err)
}

// TestTrustCenterServiceOverviewLastUpdated covers the time recorded when the service overview is written
func TestTrustCenterServiceOverviewLastUpdated(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	settingID := tcOrg.TrustCenter.Edges.Setting.ID
	dbCtx := th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB)

	// a time the caller sends is replaced with the time of the write
	stale := time.Now().Add(-365 * 24 * time.Hour)
	before := time.Now().Add(-time.Minute)

	_, err := suite.Client.API.UpdateTrustCenterSetting(tcOrg.Owner.UserCtx, settingID, testclient.UpdateTrustCenterSettingInput{
		ServiceOverview: &models.TrustCenterServiceOverview{Name: "Example Cloud", Acronym: "EC", LastUpdated: &stale},
	}, nil, nil, nil, nil, nil, nil)
	assert.NilError(t, err)

	setting, err := suite.Client.DB.TrustCenterSetting.Get(dbCtx, settingID)
	assert.NilError(t, err)
	assert.Check(t, is.Equal("Example Cloud", setting.ServiceOverview.Name))
	assert.Assert(t, setting.ServiceOverview.LastUpdated != nil)
	assert.Check(t, setting.ServiceOverview.LastUpdated.After(before))

	written := *setting.ServiceOverview.LastUpdated

	// a change to another setting leaves the time alone
	_, err = suite.Client.API.UpdateTrustCenterSetting(tcOrg.Owner.UserCtx, settingID, testclient.UpdateTrustCenterSettingInput{Title: new("Example Cloud Trust Center")}, nil, nil, nil, nil, nil, nil)
	assert.NilError(t, err)

	setting, err = suite.Client.DB.TrustCenterSetting.Get(dbCtx, settingID)
	assert.NilError(t, err)
	assert.Check(t, setting.ServiceOverview.LastUpdated.Equal(written))

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
}

// TestTrustCenterPostVisibility covers who is shown a post that is not public
func TestTrustCenterPostVisibility(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	trustCenter := tcOrg.TrustCenter
	ownerCtx := tcOrg.Owner.UserCtx

	publicText, restrictedText := gofakeit.Sentence(), gofakeit.Sentence()

	_, err := suite.Client.API.UpdateTrustCenter(ownerCtx, trustCenter.ID, testclient.UpdateTrustCenterInput{AddPost: &testclient.CreateNoteInput{Text: publicText}})
	assert.NilError(t, err)

	_, err = suite.Client.API.UpdateTrustCenter(ownerCtx, trustCenter.ID, testclient.UpdateTrustCenterInput{AddPost: &testclient.CreateNoteInput{Text: restrictedText, IsPublic: new(false)}})
	assert.NilError(t, err)

	t.Run("a member of the organization sees both posts", func(t *testing.T) {
		count, err := suite.Client.DB.Note.Query().Where(note.TrustCenterID(trustCenter.ID)).Count(ownerCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(2, count))
	})

	t.Run("a visitor sees only the public post", func(t *testing.T) {
		resp, err := suite.Client.API.GetTrustCenterFrontendQuery(th.CreateAnonymousTrustCenterContext(trustCenter.ID, trustCenter.OwnerID))
		assert.NilError(t, err)
		assert.Assert(t, is.Len(resp.TrustCenters.Edges, 1))

		posts := resp.TrustCenters.Edges[0].Node.Posts.Edges
		assert.Assert(t, is.Len(posts, 1))
		assert.Check(t, is.Equal(publicText, posts[0].Node.Text))
	})

	t.Run("the holder of an access grant sees both posts", func(t *testing.T) {
		resp, err := suite.Client.API.GetTrustCenterFrontendQuery(th.CreateAccessGrantContext(trustCenter.ID, trustCenter.OwnerID, ulids.New().String()))
		assert.NilError(t, err)
		assert.Assert(t, is.Len(resp.TrustCenters.Edges, 1))
		assert.Check(t, is.Len(resp.TrustCenters.Edges[0].Node.Posts.Edges, 2))
	})

	th.CleanupOrganizationDataWithContext(ownerCtx, t)
}
