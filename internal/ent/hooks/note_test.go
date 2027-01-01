package hooks_test

import (
	"testing"
	"time"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/theopenlane/iam/auth"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
)

func TestHookNoteComplianceProgressDate(t *testing.T) {
	s := suite.setupTest(t)

	owner := s.seedUser()
	assert.Assert(t, len(owner.Edges.OrgMemberships) > 0)

	orgID := owner.Edges.OrgMemberships[0].OrganizationID

	ctx := auth.NewTestContextWithOrgID(owner.ID, orgID, auth.WithOrganizationRole(auth.OwnerRole))
	ctx = auth.WithCallerCapabilities(generated.NewContext(ctx, s.client), hookTestCapabilities)

	accomplished := models.DateTime(time.Now())

	post := func() *generated.NoteCreate {
		return s.client.Note.Create().SetOwnerID(orgID).SetText(gofakeit.Sentence())
	}

	t.Run("a general update needs no date", func(t *testing.T) {
		assert.NilError(t, post().Exec(ctx))
		assert.NilError(t, post().SetUpdateType(enums.TrustCenterUpdateTypeSecurity).Exec(ctx))
	})

	t.Run("a compliance progress update without a date is rejected", func(t *testing.T) {
		err := post().SetUpdateType(enums.TrustCenterUpdateTypeComplianceProgress).Exec(ctx)
		assert.Check(t, is.ErrorIs(err, hooks.ErrDisplayDateRequired))
	})

	t.Run("the date cannot be removed from a compliance progress update", func(t *testing.T) {
		saved, err := post().SetUpdateType(enums.TrustCenterUpdateTypeComplianceProgress).SetDisplayDate(accomplished).Save(ctx)
		assert.NilError(t, err)

		err = s.client.Note.UpdateOneID(saved.ID).ClearDisplayDate().Exec(ctx)
		assert.Check(t, is.ErrorIs(err, hooks.ErrDisplayDateRequired))

		assert.NilError(t, s.client.Note.UpdateOneID(saved.ID).SetText(gofakeit.Sentence()).Exec(ctx))
		assert.NilError(t, s.client.Note.UpdateOneID(saved.ID).SetDisplayDate(accomplished).Exec(ctx))
		assert.NilError(t, s.client.Note.UpdateOneID(saved.ID).SetUpdateType(enums.TrustCenterUpdateTypeGeneral).ClearDisplayDate().Exec(ctx))
	})

	t.Run("an update cannot become compliance progress without a date", func(t *testing.T) {
		saved, err := post().SetUpdateType(enums.TrustCenterUpdateTypeSecurity).Save(ctx)
		assert.NilError(t, err)

		err = s.client.Note.UpdateOneID(saved.ID).SetUpdateType(enums.TrustCenterUpdateTypeComplianceProgress).Exec(ctx)
		assert.Check(t, is.ErrorIs(err, hooks.ErrDisplayDateRequired))

		assert.NilError(t, s.client.Note.UpdateOneID(saved.ID).SetUpdateType(enums.TrustCenterUpdateTypeComplianceProgress).SetDisplayDate(accomplished).Exec(ctx))
	})
}
