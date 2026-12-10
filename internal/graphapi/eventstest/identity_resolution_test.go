package eventstest_test

import (
	"testing"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/directoryaccount"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi"
)

func TestIdentityResolution(t *testing.T) {
	ctx := th.SetInternalContext(th.SharedTestUser1.UserCtx, suite.Client.DB)

	irSetup, err := graphapi.SetupListenerRuntime(suite.GalaRuntime, hooks.IdentityResolutionListeners())
	assert.NilError(t, err)
	defer irSetup.Teardown()

	t.Run("single create with primary source", func(t *testing.T) {
		email := "single-create@testresolution.io"

		da := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			DisplayName:    "Single Create User",
			GivenName:      new("Single"),
			FamilyName:     new("Create"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			JobTitle:       new("Engineer"),
			Department:     new("Platform"),
			PhoneNumber:    new("800-867-5309"),
			EmailAliases:   []string{"single-create@mail.testresolution.io"},
			OwnerID:        th.SharedTestUser1.OrganizationID,
			ExternalID:     "1234871001",
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da.ID)
		assert.NilError(t, err)
		assert.Assert(t, linked.IdentityHolderID != nil)

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, *linked.IdentityHolderID)
		assert.NilError(t, err)

		assert.Check(t, is.Equal(email, holder.Email))
		assert.Check(t, is.Equal("Single Create User", holder.FullName))
		assert.Check(t, is.Equal(enums.UserStatusActive, holder.Status))
		assert.Check(t, holder.IsActive)
		assert.Check(t, is.Equal("Engineer", holder.Title))
		assert.Check(t, is.Equal("Platform", holder.Department))
		assert.Check(t, is.Equal("800-867-5309", holder.PhoneNumber))
		assert.Check(t, is.Equal("1234871001", holder.ExternalUserID))

		// confirmed aliases from the directory account are synced onto the holder
		assert.Check(t, is.Contains(holder.EmailAliases, "single-create@mail.testresolution.io"))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da.ID}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holder.ID}).MustDelete(ctx, t)
	})

	t.Run("cross directory email match", func(t *testing.T) {
		email := "cross-dir@testresolution.io"

		da1 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			DisplayName:    "Cross Dir User",
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			JobTitle:       new("SRE"),
			Department:     new("Infra"),
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked1, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da1.ID)
		assert.NilError(t, err)
		assert.Assert(t, linked1.IdentityHolderID != nil)

		holderID := *linked1.IdentityHolderID

		da2 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			DisplayName:    "Cross Dir User (GitHub)",
			DirectoryName:  new("github"),
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
			PhoneNumber:    new("800-867-5309"),
			EmailAliases:   []string{"single-create@mail.testresolution.io"},
			ExternalID:     "1234871001",
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked2, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da2.ID)
		assert.NilError(t, err)
		assert.Assert(t, linked2.IdentityHolderID != nil)
		assert.Check(t, is.Equal(holderID, *linked2.IdentityHolderID))

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, holderID)
		assert.NilError(t, err)
		assert.Check(t, is.Contains(holder.EmailAliases, "single-create@mail.testresolution.io"))

		// ensure phone number, external id are not set from the non-primary record
		assert.Check(t, holder.PhoneNumber == "")
		assert.Check(t, holder.ExternalUserID == da1.ExternalID)

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, IDs: []string{da1.ID, da2.ID}}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)
	})

	t.Run("alias email match links to existing holder", func(t *testing.T) {
		primaryEmail := "alias-primary@testresolution.io"
		aliasEmail := "alias-confirmed@testresolution.io"

		da1 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &primaryEmail,
			DisplayName:    "Alias Match User",
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked1, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da1.ID)
		assert.NilError(t, err)

		holderID := *linked1.IdentityHolderID

		// second account has a different canonical email but carries the first
		// account's canonical email as a confirmed alias, so the cascade should
		// match through the alias instead of creating a new holder
		da2 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &aliasEmail,
			DisplayName:    "Alias Match User (GitHub)",
			DirectoryName:  new("github"),
			Status:         enums.DirectoryAccountStatusActive,
			EmailAliases:   []string{primaryEmail},
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked2, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da2.ID)
		assert.NilError(t, err)
		assert.Assert(t, linked2.IdentityHolderID != nil)
		assert.Check(t, is.Equal(holderID, *linked2.IdentityHolderID))

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, holderID)
		assert.NilError(t, err)
		assert.Check(t, is.Contains(holder.EmailAliases, aliasEmail))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, IDs: []string{da1.ID, da2.ID}}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)
	})

	t.Run("primary source enrichment overrides non-primary", func(t *testing.T) {
		email := "primary-enrichment@testresolution.io"

		da1 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			DisplayName:    "Enrichment User",
			DirectoryName:  new("slack"),
			PrimarySource:  false,
			Status:         enums.DirectoryAccountStatusActive,
			JobTitle:       new("Slack Title"),
			Department:     new("Slack Dept"),
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked1, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da1.ID)
		assert.NilError(t, err)

		holderID := *linked1.IdentityHolderID

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, holderID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.UserStatusUnknown, holder.Status))

		da2 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			DisplayName:    "Enrichment User (Primary)",
			GivenName:      new("Enrichment"),
			FamilyName:     new("User"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusSuspended,
			JobTitle:       new("Staff Engineer"),
			Department:     new("Platform"),
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked2, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da2.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(holderID, *linked2.IdentityHolderID))

		holder, err = suite.Client.DB.IdentityHolder.Get(ctx, holderID)
		assert.NilError(t, err)

		assert.Check(t, is.Equal(enums.UserStatusSuspended, holder.Status))
		assert.Check(t, !holder.IsActive)
		assert.Check(t, is.Equal("Staff Engineer", holder.Title))
		assert.Check(t, is.Equal("Platform", holder.Department))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, IDs: []string{da1.ID, da2.ID}}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)
	})

	t.Run("status mapping", func(t *testing.T) {
		testCases := []struct {
			name           string
			dirStatus      enums.DirectoryAccountStatus
			expectedStatus enums.UserStatus
			expectedActive bool
		}{
			{"active maps to active", enums.DirectoryAccountStatusActive, enums.UserStatusActive, true},
			{"inactive maps to inactive", enums.DirectoryAccountStatusInactive, enums.UserStatusInactive, false},
			{"suspended maps to suspended", enums.DirectoryAccountStatusSuspended, enums.UserStatusSuspended, false},
			{"deleted maps to deactivated", enums.DirectoryAccountStatusDeleted, enums.UserStatusDeactivated, false},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				email := "status-" + tc.dirStatus.String() + "@testresolution.io"

				da := (&th.DirectoryAccountBuilder{
					Client:         suite.Client,
					CanonicalEmail: &email,
					DisplayName:    "Status " + tc.dirStatus.String(),
					DirectoryName:  new("googleworkspace"),
					PrimarySource:  true,
					Status:         tc.dirStatus,
					OwnerID:        th.SharedTestUser1.OrganizationID,
				}).MustNew(ctx, t)

				waitForGala(t, irSetup.Runtime)

				linked, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da.ID)
				assert.NilError(t, err)
				assert.Assert(t, linked.IdentityHolderID != nil)

				holder, err := suite.Client.DB.IdentityHolder.Get(ctx, *linked.IdentityHolderID)
				assert.NilError(t, err)

				assert.Check(t, is.Equal(tc.expectedStatus, holder.Status))
				assert.Check(t, is.Equal(tc.expectedActive, holder.IsActive))

				(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da.ID}).MustDelete(ctx, t)
				(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holder.ID}).MustDelete(ctx, t)
			})
		}
	})

	t.Run("no email no holder", func(t *testing.T) {
		da := (&th.DirectoryAccountBuilder{
			Client:        suite.Client,
			DisplayName:   "No Email User",
			DirectoryName: new("github"),
			Status:        enums.DirectoryAccountStatusActive,
			OwnerID:       th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		account, err := suite.Client.DB.DirectoryAccount.Get(ctx, da.ID)
		assert.NilError(t, err)
		assert.Check(t, account.IdentityHolderID == nil || *account.IdentityHolderID == "")

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da.ID}).MustDelete(ctx, t)
	})

	t.Run("delete directory account syncs aliases", func(t *testing.T) {
		primaryEmail := "delete-sync-primary@testresolution.io"
		secondaryEmail := "delete-sync-secondary@testresolution.io"

		da1 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &primaryEmail,
			GivenName:      new("Delete"),
			FamilyName:     new("Sync"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked1, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da1.ID)
		assert.NilError(t, err)

		holderID := *linked1.IdentityHolderID

		da2 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &secondaryEmail,
			GivenName:      new("Delete"),
			FamilyName:     new("Sync"),
			DirectoryName:  new("github"),
			Status:         enums.DirectoryAccountStatusActive,
			EmailAliases:   []string{primaryEmail},
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		_, err = graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da2.ID)
		assert.NilError(t, err)

		// wait for the handler to fully complete (syncEmailAliases runs after identity_holder_id is set)
		waitForGala(t, irSetup.Runtime)

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, holderID)
		assert.NilError(t, err)
		assert.Check(t, is.Contains(holder.EmailAliases, secondaryEmail))

		// hard delete the secondary directory account — triggers alias sync via hook
		err = suite.Client.DB.DirectoryAccount.DeleteOneID(da2.ID).Exec(ctx)
		assert.NilError(t, err)

		holder, err = suite.Client.DB.IdentityHolder.Get(ctx, holderID)
		assert.NilError(t, err)

		for _, alias := range holder.EmailAliases {
			assert.Check(t, alias != secondaryEmail, "secondary email should have been removed from aliases")
		}

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da1.ID}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)
	})

	t.Run("soft delete holder clears directory account links", func(t *testing.T) {
		email1 := "holder-delete-link1@testresolution.io"
		email2 := "holder-delete-link2@testresolution.io"

		da1 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email1,
			GivenName:      new("HolderDel"),
			FamilyName:     new("Test"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked1, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da1.ID)
		assert.NilError(t, err)

		holderID := *linked1.IdentityHolderID

		da2 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email2,
			GivenName:      new("HolderDel"),
			FamilyName:     new("Test"),
			DirectoryName:  new("github"),
			Status:         enums.DirectoryAccountStatusActive,
			EmailAliases:   []string{email1},
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked2, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da2.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(holderID, *linked2.IdentityHolderID))

		// soft-delete the identity holder
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)

		acct1, err := suite.Client.DB.DirectoryAccount.Get(ctx, da1.ID)
		assert.NilError(t, err)
		assert.Check(t, acct1.IdentityHolderID == nil || *acct1.IdentityHolderID == "", "da1 identity_holder_id should be cleared after holder soft-delete")

		acct2, err := suite.Client.DB.DirectoryAccount.Get(ctx, da2.ID)
		assert.NilError(t, err)
		assert.Check(t, acct2.IdentityHolderID == nil || *acct2.IdentityHolderID == "", "da2 identity_holder_id should be cleared after holder soft-delete")

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, IDs: []string{da1.ID, da2.ID}}).MustDelete(ctx, t)
	})

	t.Run("update re-enriches from primary source", func(t *testing.T) {
		email := "update-enrich@testresolution.io"

		da := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			DisplayName:    "Update Enrich",
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			JobTitle:       new("Engineer"),
			Department:     new("Platform"),
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da.ID)
		assert.NilError(t, err)

		holderID := *linked.IdentityHolderID

		err = suite.Client.DB.DirectoryAccount.UpdateOneID(da.ID).
			SetJobTitle("Staff Engineer").
			SetDepartment("SRE").
			SetStatus(enums.DirectoryAccountStatusSuspended).
			Exec(ctx)
		assert.NilError(t, err)

		waitForGala(t, irSetup.Runtime)

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, holderID)
		assert.NilError(t, err)

		assert.Check(t, is.Equal(enums.UserStatusSuspended, holder.Status))
		assert.Check(t, !holder.IsActive)
		assert.Check(t, is.Equal("Staff Engineer", holder.Title))
		assert.Check(t, is.Equal("SRE", holder.Department))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da.ID}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)
	})

	t.Run("update unlinked account triggers resolution", func(t *testing.T) {
		da := (&th.DirectoryAccountBuilder{
			Client:        suite.Client,
			DisplayName:   "Unlinked Update",
			DirectoryName: new("github"),
			Status:        enums.DirectoryAccountStatusActive,
			OwnerID:       th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		account, err := suite.Client.DB.DirectoryAccount.Get(ctx, da.ID)
		assert.NilError(t, err)
		assert.Check(t, account.IdentityHolderID == nil || *account.IdentityHolderID == "")

		email := "unlinked-update@testresolution.io"

		err = suite.Client.DB.DirectoryAccount.UpdateOneID(da.ID).
			SetCanonicalEmail(email).
			Exec(ctx)
		assert.NilError(t, err)

		waitForGala(t, irSetup.Runtime)

		linked, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da.ID)
		assert.NilError(t, err)
		assert.Assert(t, linked.IdentityHolderID != nil)

		holderID := *linked.IdentityHolderID

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, holderID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(email, holder.Email))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da.ID}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)
	})

	t.Run("existing holder email match step 1", func(t *testing.T) {
		email := "preexisting-holder@testresolution.io"

		holder := (&th.IdentityHolderBuilder{
			Client: suite.Client,
			Email:  email,
		}).MustNew(ctx, t)

		da := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			DisplayName:    "Preexisting Match",
			DirectoryName:  new("googleworkspace"),
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(holder.ID, *linked.IdentityHolderID))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da.ID}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holder.ID}).MustDelete(ctx, t)
	})

	t.Run("given name only", func(t *testing.T) {
		email := "given-only@testresolution.io"

		da := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			GivenName:      new("Madonna"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da.ID)
		assert.NilError(t, err)

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, *linked.IdentityHolderID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal("Madonna", holder.FullName))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da.ID}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holder.ID}).MustDelete(ctx, t)
	})

	t.Run("family name only", func(t *testing.T) {
		email := "family-only@testresolution.io"

		da := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			FamilyName:     new("McLovin"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da.ID)
		assert.NilError(t, err)

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, *linked.IdentityHolderID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal("McLovin", holder.FullName))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da.ID}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holder.ID}).MustDelete(ctx, t)
	})

	t.Run("display name takes precedence", func(t *testing.T) {
		email := "displayname-prio@testresolution.io"

		da := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			DisplayName:    "Display Wins",
			GivenName:      new("Given"),
			FamilyName:     new("Family"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da.ID)
		assert.NilError(t, err)

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, *linked.IdentityHolderID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal("Display Wins", holder.FullName))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da.ID}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holder.ID}).MustDelete(ctx, t)
	})

	t.Run("multiple directory sources three dirs", func(t *testing.T) {
		primaryEmail := "multi-source@testresolution.io"
		slackEmail := "multi-source-slack@testresolution.io"
		githubEmail := "multi-source-github@testresolution.io"

		da1 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &primaryEmail,
			DisplayName:    "Multi Source User",
			GivenName:      new("Multi"),
			FamilyName:     new("Source"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			JobTitle:       new("Principal Engineer"),
			Department:     new("Engineering"),
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked1, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da1.ID)
		assert.NilError(t, err)

		holderID := *linked1.IdentityHolderID

		da2 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &slackEmail,
			GivenName:      new("Multi"),
			FamilyName:     new("Source"),
			DirectoryName:  new("slack"),
			Status:         enums.DirectoryAccountStatusActive,
			EmailAliases:   []string{primaryEmail},
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked2, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da2.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(holderID, *linked2.IdentityHolderID))

		da3 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &githubEmail,
			GivenName:      new("Multi"),
			FamilyName:     new("Source"),
			DirectoryName:  new("github"),
			Status:         enums.DirectoryAccountStatusActive,
			EmailAliases:   []string{primaryEmail},
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked3, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da3.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(holderID, *linked3.IdentityHolderID))

		accounts, err := suite.Client.DB.DirectoryAccount.Query().
			Where(directoryaccount.IdentityHolderID(holderID)).
			All(ctx)
		assert.NilError(t, err)
		assert.Check(t, is.Len(accounts, 3))

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, holderID)
		assert.NilError(t, err)
		assert.Check(t, is.Contains(holder.EmailAliases, slackEmail))
		assert.Check(t, is.Contains(holder.EmailAliases, githubEmail))

		for _, alias := range holder.EmailAliases {
			assert.Check(t, alias != primaryEmail, "primary email should not appear in aliases")
		}

		assert.Check(t, is.Equal("Principal Engineer", holder.Title))
		assert.Check(t, is.Equal("Engineering", holder.Department))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, IDs: []string{da1.ID, da2.ID, da3.ID}}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)
	})

	t.Run("same name different emails creates separate holders", func(t *testing.T) {
		email1 := "same-name-1@testresolution.io"
		email2 := "same-name-2@testresolution.io"
		email3 := "same-name-3@testresolution.io"

		da1 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email1,
			GivenName:      new("John"),
			FamilyName:     new("Smith"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked1, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da1.ID)
		assert.NilError(t, err)

		holderID1 := *linked1.IdentityHolderID

		da2 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email2,
			GivenName:      new("John"),
			FamilyName:     new("Smith"),
			DirectoryName:  new("slack"),
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked2, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da2.ID)
		assert.NilError(t, err)

		holderID2 := *linked2.IdentityHolderID
		assert.Check(t, holderID2 != holderID1, "same name should not link to an existing holder")

		da3 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email3,
			GivenName:      new("John"),
			FamilyName:     new("Smith"),
			DirectoryName:  new("github"),
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked3, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da3.ID)
		assert.NilError(t, err)

		holderID3 := *linked3.IdentityHolderID
		assert.Check(t, holderID3 != holderID1, "same name should create a new holder")
		assert.Check(t, holderID3 != holderID2, "same name should not pick either existing holder")

		holder3, err := suite.Client.DB.IdentityHolder.Get(ctx, holderID3)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(email3, holder3.Email))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, IDs: []string{da1.ID, da2.ID, da3.ID}}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, IDs: []string{holderID1, holderID2, holderID3}}).MustDelete(ctx, t)
	})

	t.Run("no email links by name to existing holder", func(t *testing.T) {
		email := "name-fallback@testresolution.io"

		da1 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			GivenName:      new("Name"),
			FamilyName:     new("Fallback"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked1, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da1.ID)
		assert.NilError(t, err)

		holderID := *linked1.IdentityHolderID

		da2 := (&th.DirectoryAccountBuilder{
			Client:        suite.Client,
			GivenName:     new("Name"),
			FamilyName:    new("Fallback"),
			DirectoryName: new("github"),
			Status:        enums.DirectoryAccountStatusActive,
			OwnerID:       th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked2, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da2.ID)
		assert.NilError(t, err)
		assert.Assert(t, linked2.IdentityHolderID != nil)
		assert.Check(t, is.Equal(holderID, *linked2.IdentityHolderID))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, IDs: []string{da1.ID, da2.ID}}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)
	})

	t.Run("non-primary source unknown status no metadata", func(t *testing.T) {
		email := "non-primary-status@testresolution.io"

		da := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			DisplayName:    "NonPrimary User",
			DirectoryName:  new("slack"),
			PrimarySource:  false,
			Status:         enums.DirectoryAccountStatusActive,
			JobTitle:       new("Should Not Propagate"),
			Department:     new("Should Not Propagate"),
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da.ID)
		assert.NilError(t, err)

		holder, err := suite.Client.DB.IdentityHolder.Get(ctx, *linked.IdentityHolderID)
		assert.NilError(t, err)

		assert.Check(t, is.Equal(enums.UserStatusUnknown, holder.Status))
		assert.Check(t, is.Equal("", holder.Title))
		assert.Check(t, is.Equal("", holder.Department))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, ID: da.ID}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holder.ID}).MustDelete(ctx, t)
	})

	t.Run("invalid email links by name to existing holder", func(t *testing.T) {
		email := "invalid-fallback@testresolution.io"
		invalidEmail := "not-an-email"

		da1 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			GivenName:      new("Invalid"),
			FamilyName:     new("Fallback"),
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked1, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da1.ID)
		assert.NilError(t, err)

		holderID := *linked1.IdentityHolderID

		da2 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &invalidEmail,
			GivenName:      new("Invalid"),
			FamilyName:     new("Fallback"),
			DirectoryName:  new("github"),
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked2, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da2.ID)
		assert.NilError(t, err)
		assert.Assert(t, linked2.IdentityHolderID != nil)
		assert.Check(t, is.Equal(holderID, *linked2.IdentityHolderID))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, IDs: []string{da1.ID, da2.ID}}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)
	})

	t.Run("display name email links by address to existing holder", func(t *testing.T) {
		email := "display-name@testresolution.io"
		displayNameEmail := "Display Name <display-name@testresolution.io>"

		da1 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &email,
			DirectoryName:  new("googleworkspace"),
			PrimarySource:  true,
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked1, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da1.ID)
		assert.NilError(t, err)

		holderID := *linked1.IdentityHolderID

		da2 := (&th.DirectoryAccountBuilder{
			Client:         suite.Client,
			CanonicalEmail: &displayNameEmail,
			DirectoryName:  new("github"),
			Status:         enums.DirectoryAccountStatusActive,
			OwnerID:        th.SharedTestUser1.OrganizationID,
		}).MustNew(ctx, t)

		waitForGala(t, irSetup.Runtime)

		linked2, err := graphapi.WaitForIdentityHolderLink(ctx, suite.Client.DB, da2.ID)
		assert.NilError(t, err)
		assert.Assert(t, linked2.IdentityHolderID != nil)
		assert.Check(t, is.Equal(holderID, *linked2.IdentityHolderID))

		(&th.Cleanup[*generated.DirectoryAccountDeleteOne]{Client: suite.Client.DB.DirectoryAccount, IDs: []string{da1.ID, da2.ID}}).MustDelete(ctx, t)
		(&th.Cleanup[*generated.IdentityHolderDeleteOne]{Client: suite.Client.DB.IdentityHolder, ID: holderID}).MustDelete(ctx, t)
	})
}
