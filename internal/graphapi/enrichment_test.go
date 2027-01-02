package graphapi_test

import (
	"testing"

	"github.com/brianvoe/gofakeit/v7"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
)

// TestEnrichment covers recording what a source says about an entity and who can read and change it
func TestEnrichment(t *testing.T) {
	t.Parallel()

	owner := th.SharedTestUser1
	entity := (&th.EntityBuilder{Client: suite.Client}).MustNew(owner.UserCtx, t)

	company := &models.EnrichmentCompany{Name: gofakeit.Company(), Website: "https://example.com"}
	contact := &models.EnrichmentContact{Type: "security", Email: gofakeit.Email()}

	created, err := suite.Client.API.CreateEnrichment(owner.UserCtx, testclient.CreateEnrichmentInput{
		Source:    "vendor website",
		SourceURL: new("https://example.com/security"),
		EntityID:  &entity.ID,
		Company:   company,
		Contacts:  []*models.EnrichmentContact{contact},
	})
	assert.NilError(t, err)

	enrichmentID := created.CreateEnrichment.Enrichment.ID

	t.Run("the source is required", func(t *testing.T) {
		_, err := suite.Client.API.CreateEnrichment(owner.UserCtx, testclient.CreateEnrichmentInput{EntityID: &entity.ID})
		assert.Check(t, err != nil)
	})

	t.Run("the source link must be a link", func(t *testing.T) {
		_, err := suite.Client.API.CreateEnrichment(owner.UserCtx, testclient.CreateEnrichmentInput{Source: "vendor website", SourceURL: new("not a link")})
		assert.Check(t, err != nil)
	})

	t.Run("members of the organization read what was recorded", func(t *testing.T) {
		for _, user := range []th.TestUserDetails{owner, th.SharedAdminUser, th.SharedViewOnlyUser} {
			resp, err := suite.Client.API.GetEnrichmentByID(user.UserCtx, enrichmentID)
			assert.NilError(t, err)
			assert.Check(t, is.Equal("vendor website", resp.Enrichment.Source))
			assert.Check(t, is.Equal(entity.ID, *resp.Enrichment.EntityID))
			assert.Check(t, is.DeepEqual(company, resp.Enrichment.Company))
			assert.Check(t, is.DeepEqual([]*models.EnrichmentContact{contact}, resp.Enrichment.Contacts))
		}

		list, err := suite.Client.API.GetEnrichments(owner.UserCtx, nil, nil, nil, nil, nil, &testclient.EnrichmentWhereInput{EntityID: &entity.ID})
		assert.NilError(t, err)
		assert.Check(t, is.Len(list.Enrichments.Edges, 1))
	})

	t.Run("another organization cannot read or change it", func(t *testing.T) {
		outsider := th.SharedTestUser2

		_, err := suite.Client.API.GetEnrichmentByID(outsider.UserCtx, enrichmentID)
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)

		_, err = suite.Client.API.UpdateEnrichment(outsider.UserCtx, enrichmentID, testclient.UpdateEnrichmentInput{Source: new("changed")})
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)

		_, err = suite.Client.API.DeleteEnrichment(outsider.UserCtx, enrichmentID)
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	})

	t.Run("a view only member cannot record or change it", func(t *testing.T) {
		viewer := th.SharedViewOnlyUser

		_, err := suite.Client.API.CreateEnrichment(viewer.UserCtx, testclient.CreateEnrichmentInput{Source: "vendor website", EntityID: &entity.ID})
		assert.ErrorContains(t, err, th.NotAuthorizedErrorMsg)

		_, err = suite.Client.API.UpdateEnrichment(viewer.UserCtx, enrichmentID, testclient.UpdateEnrichmentInput{Source: new("changed")})
		assert.ErrorContains(t, err, th.NotAuthorizedErrorMsg)

		_, err = suite.Client.API.DeleteEnrichment(viewer.UserCtx, enrichmentID)
		assert.ErrorContains(t, err, th.NotAuthorizedErrorMsg)
	})

	t.Run("an update replaces the source and adds to the lists", func(t *testing.T) {
		added := &models.EnrichmentContact{Type: "privacy", Email: gofakeit.Email()}

		resp, err := suite.Client.API.UpdateEnrichment(owner.UserCtx, enrichmentID, testclient.UpdateEnrichmentInput{
			Source:         new("trust center"),
			ClearCompany:   new(true),
			AppendContacts: []*models.EnrichmentContact{added},
		})
		assert.NilError(t, err)
		assert.Check(t, is.Equal("trust center", resp.UpdateEnrichment.Enrichment.Source))
		assert.Check(t, is.DeepEqual(&models.EnrichmentCompany{}, resp.UpdateEnrichment.Enrichment.Company))
		assert.Check(t, is.DeepEqual([]*models.EnrichmentContact{contact, added}, resp.UpdateEnrichment.Enrichment.Contacts))
	})

	t.Run("several are recorded, changed and removed at once", func(t *testing.T) {
		bulk, err := suite.Client.API.CreateBulkEnrichment(owner.UserCtx, []*testclient.CreateEnrichmentInput{
			{Source: "first source", EntityID: &entity.ID},
			{Source: "second source", EntityID: &entity.ID},
		})
		assert.NilError(t, err)
		assert.Assert(t, is.Len(bulk.CreateBulkEnrichment.Enrichments, 2))

		ids := []string{bulk.CreateBulkEnrichment.Enrichments[0].ID, bulk.CreateBulkEnrichment.Enrichments[1].ID}

		updated, err := suite.Client.API.UpdateBulkEnrichment(owner.UserCtx, ids, testclient.UpdateEnrichmentInput{Source: new("reviewed source")})
		assert.NilError(t, err)
		assert.Assert(t, is.Len(updated.UpdateBulkEnrichment.Enrichments, 2))
		assert.Check(t, is.Equal("reviewed source", updated.UpdateBulkEnrichment.Enrichments[0].Source))

		_, err = suite.Client.API.UpdateBulkEnrichment(owner.UserCtx, nil, testclient.UpdateEnrichmentInput{Source: new("reviewed source")})
		assert.Check(t, err != nil)

		deleted, err := suite.Client.API.DeleteBulkEnrichment(owner.UserCtx, ids)
		assert.NilError(t, err)
		assert.Check(t, is.Len(deleted.DeleteBulkEnrichment.DeletedIDs, 2))

		_, err = suite.Client.API.CreateBulkEnrichment(owner.UserCtx, nil)
		assert.Check(t, err != nil)
	})

	t.Run("once deleted it is gone", func(t *testing.T) {
		resp, err := suite.Client.API.DeleteEnrichment(owner.UserCtx, enrichmentID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enrichmentID, resp.DeleteEnrichment.DeletedID))

		_, err = suite.Client.API.GetEnrichmentByID(owner.UserCtx, enrichmentID)
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	})

	(&th.Cleanup[*generated.EntityDeleteOne]{Client: suite.Client.DB.Entity, ID: entity.ID}).MustDelete(owner.UserCtx, t)
}
