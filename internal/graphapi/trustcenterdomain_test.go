package graphapi_test

import (
	"context"
	"strings"
	"testing"

	"github.com/theopenlane/utils/ulids"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"github.com/brianvoe/gofakeit/v7"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertest"
	"github.com/samber/lo"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/jobspec"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/mappabledomain"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	"github.com/theopenlane/core/v2/internal/testutils"
)

func TestMutationCreatePreviewDomain(t *testing.T) {
	org := th.CreateFreshOrgWithTrustCenter(t, th.WithAllUserTypes(), th.WithSupportUser())
	secondOrg := th.CreateFreshOrgWithTrustCenter(t)

	mappableDomain := trustCenterMappableDomain(t, org)

	defer func() {
		th.CleanupOrganizationDataWithContext(org.Owner.UserCtx, t)
		th.CleanupOrganizationDataWithContext(secondOrg.Owner.UserCtx, t)
		(&th.Cleanup[*generated.MappableDomainDeleteOne]{Client: suite.Client.DB.MappableDomain, ID: mappableDomain.ID}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)
	}()

	tt := []struct {
		name          string
		ctx           context.Context
		trustCenterID string
		expectedErr   string
	}{
		{
			name:          "owner can create a preview domain",
			ctx:           org.Owner.UserCtx,
			trustCenterID: org.TrustCenter.ID,
		},
		{
			name:          "support user can create a preview domain",
			ctx:           org.SupportCtx,
			trustCenterID: org.TrustCenter.ID,
		},
		{
			name:          "view only user cannot create a preview domain",
			ctx:           org.Member.UserCtx,
			trustCenterID: org.TrustCenter.ID,
			expectedErr:   "request denied by access for user in trust center",
		},

		{
			name:          "no access to another organization",
			ctx:           secondOrg.Owner.UserCtx,
			trustCenterID: org.TrustCenter.ID,
			expectedErr:   th.NotFoundErrorMsg,
		},
		{
			name:          "cannot create preview domain for non existent trustcenter",
			ctx:           org.Owner.UserCtx,
			trustCenterID: ulids.New().String(),
			expectedErr:   th.NotFoundErrorMsg,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			assert.NilError(t, suite.Client.DB.Job.TruncateRiverTables(tc.ctx))

			_, err := suite.Client.API.CreateTrustCenterPreviewDomain(tc.ctx, tc.trustCenterID)
			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)
				return
			}

			assert.NilError(t, err)

			requirePreviewDomain(t, org)

			_, err = suite.Client.API.CreateTrustCenterPreviewDomain(tc.ctx, tc.trustCenterID)
			assert.ErrorContains(t, err, "domain already exists for this trust center")

			deletePreviewDomain(t, org)
		})
	}
}

// trustCenterMappableDomain returns the mappable domain of the trust center cname target, creating it when
// no earlier test has
func trustCenterMappableDomain(t *testing.T, org *th.TrustCenterOrg) *generated.MappableDomain {
	t.Helper()

	dbCtx := th.SetInternalContext(org.Owner.UserCtx, suite.Client.DB)

	existing, err := suite.Client.DB.MappableDomain.Query().Where(mappabledomain.Name(testutils.TrustCenterCnameTarget)).First(dbCtx)
	if generated.IsNotFound(err) {
		return (&th.MappableDomainBuilder{Client: suite.Client, Name: testutils.TrustCenterCnameTarget}).MustNew(org.Owner.UserCtx, t)
	}

	assert.NilError(t, err)

	return existing
}

// requirePreviewDomain asserts the trust center has a ready preview hostname under the preview domain
// that enqueued no custom hostname job
func requirePreviewDomain(t *testing.T, org *th.TrustCenterOrg) {
	t.Helper()

	dbCtx := th.SetInternalContext(org.Owner.UserCtx, suite.Client.DB)

	trustCenter, err := suite.Client.DB.TrustCenter.Get(dbCtx, org.TrustCenter.ID)
	assert.NilError(t, err)
	assert.Assert(t, trustCenter.PreviewDomainID != "")
	assert.Check(t, is.Equal(enums.TrustCenterPreviewStatusReady, trustCenter.PreviewStatus))

	previewDomain, err := suite.Client.DB.CustomDomain.Get(dbCtx, trustCenter.PreviewDomainID)
	assert.NilError(t, err)
	assert.Check(t, is.Equal(enums.CustomDomainTypePreview, previewDomain.DomainType))
	assert.Check(t, strings.HasPrefix(previewDomain.CnameRecord, trustCenter.Slug+"-"))
	assert.Check(t, strings.HasSuffix(previewDomain.CnameRecord, "."+testutils.TrustCenterPreviewDomain))

	rivertest.RequireNotInserted(dbCtx, t, riverpgxv5.New(suite.Client.DB.Job.GetPool()), &jobspec.CreateCustomDomainArgs{}, nil)
}

// deletePreviewDomain removes the preview hostname of the trust center
func deletePreviewDomain(t *testing.T, org *th.TrustCenterOrg) {
	t.Helper()

	dbCtx := th.SetInternalContext(org.Owner.UserCtx, suite.Client.DB)

	trustCenter, err := suite.Client.DB.TrustCenter.Get(dbCtx, org.TrustCenter.ID)
	assert.NilError(t, err)
	assert.NilError(t, suite.Client.DB.CustomDomain.DeleteOneID(trustCenter.PreviewDomainID).Exec(dbCtx))
}

func TestMutationSetupTrustCenterDomains(t *testing.T) {
	org := th.CreateFreshOrgWithTrustCenter(t)

	mappableDomain := trustCenterMappableDomain(t, org)

	defer func() {
		th.CleanupOrganizationDataWithContext(org.Owner.UserCtx, t)
		(&th.Cleanup[*generated.MappableDomainDeleteOne]{Client: suite.Client.DB.MappableDomain, ID: mappableDomain.ID}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)
	}()

	tt := []struct {
		name          string
		ctx           context.Context
		trustCenterID string
		expectedErr   string
	}{
		{
			name:          "owner can setup domains",
			ctx:           org.Owner.UserCtx,
			trustCenterID: org.TrustCenter.ID,
		},
		{
			name:          "trust center not found",
			ctx:           org.Owner.UserCtx,
			trustCenterID: ulids.New().String(),
			expectedErr:   th.NotFoundErrorMsg,
		},
	}

	for _, tc := range tt {
		t.Run(tc.name, func(t *testing.T) {
			assert.NilError(t, suite.Client.DB.Job.TruncateRiverTables(tc.ctx))

			resp, err := suite.Client.API.SetupTrustCenterDomains(tc.ctx, tc.trustCenterID)
			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)
				return
			}

			assert.NilError(t, err)
			assert.Check(t, resp.SetupTrustCenterDomains.Success)

			setting, err := suite.Client.API.GetTrustCenterSettingByID(org.Owner.UserCtx, org.TrustCenter.Edges.PreviewSetting.ID)
			assert.NilError(t, err)
			assert.Assert(t, setting.TrustCenterSetting.DisableDefaultDomain != nil)
			assert.Check(t, !lo.FromPtr(setting.TrustCenterSetting.DisableDefaultDomain))

			requirePreviewDomain(t, org)
		})
	}
}

func TestMutationCreateTrustCenterDomain(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t)
	mappableDomain := trustCenterMappableDomain(t, tcOrg)

	t.Run("happy path, do not require TrustCenterID", func(t *testing.T) {
		domain := gofakeit.DomainName()
		resp, err := suite.Client.API.CreateTrustCenterDomain(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterDomainInput{
			CnameRecord: domain,
		})
		assert.NilError(t, err)
		assert.Assert(t, resp != nil)

		assert.Check(t, is.Equal(domain, resp.CreateTrustCenterDomain.CustomDomain.CnameRecord))
		assert.Check(t, is.Equal(enums.CustomDomainTypeExternal, resp.CreateTrustCenterDomain.CustomDomain.DomainType))
		assert.Check(t, resp.CreateTrustCenterDomain.CustomDomain.TrustCenterID != nil)
		assert.Check(t, is.Equal(tcOrg.TrustCenter.ID, *resp.CreateTrustCenterDomain.CustomDomain.TrustCenterID))
		(&th.Cleanup[*generated.CustomDomainDeleteOne]{Client: suite.Client.DB.CustomDomain, ID: resp.CreateTrustCenterDomain.CustomDomain.ID}).MustDelete(tcOrg.Owner.UserCtx, t)
	})

	t.Run("normalizes cname record input", func(t *testing.T) {
		inputDomain := "https://Trust.Example.com/path"
		resp, err := suite.Client.API.CreateTrustCenterDomain(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterDomainInput{
			CnameRecord: inputDomain,
		})
		assert.NilError(t, err)
		assert.Assert(t, resp != nil)
		assert.Check(t, is.Equal("trust.example.com", resp.CreateTrustCenterDomain.CustomDomain.CnameRecord))
		domainMappableDomain, err := suite.Client.DB.MappableDomain.Get(th.SetInternalContext(tcOrg.Owner.UserCtx, suite.Client.DB), resp.CreateTrustCenterDomain.CustomDomain.MappableDomainID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(testutils.TrustCenterCnameTarget, domainMappableDomain.Name))
		assert.Check(t, is.Equal(mappableDomain.ID, domainMappableDomain.ID))
		assert.Check(t, is.Equal(enums.CustomDomainTypeExternal, resp.CreateTrustCenterDomain.CustomDomain.DomainType))
		(&th.Cleanup[*generated.CustomDomainDeleteOne]{Client: suite.Client.DB.CustomDomain, ID: resp.CreateTrustCenterDomain.CustomDomain.ID}).MustDelete(tcOrg.Owner.UserCtx, t)
	})

	t.Run("trust center not found", func(t *testing.T) {
		_, err := suite.Client.API.CreateTrustCenterDomain(tcOrg.Owner.UserCtx, testclient.CreateTrustCenterDomainInput{
			CnameRecord:   gofakeit.DomainName(),
			TrustCenterID: "non-existent-id",
		})
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	})

	t.Run("view only user cannot create domain", func(t *testing.T) {
		// Create a new user and trust center to avoid slug conflicts
		testUserForViewOnly := suite.UserBuilder(t.Context(), t)

		// Add viewOnlyUser to this new organization as a member (view-only)
		suite.AddUserToOrganization(testUserForViewOnly.UserCtx, t, &th.SharedViewOnlyUser, enums.RoleMember, tcOrg.OrganizationID)

		_, err := suite.Client.API.CreateTrustCenterDomain(th.SharedViewOnlyUser.UserCtx, testclient.CreateTrustCenterDomainInput{
			CnameRecord:   gofakeit.DomainName(),
			TrustCenterID: tcOrg.TrustCenter.ID,
		})
		assert.ErrorContains(t, err, th.NotAuthorizedErrorMsg)

		th.CleanupOrganizationDataWithContext(testUserForViewOnly.UserCtx, t)
	})

	t.Run("user from different organization cannot access trust center", func(t *testing.T) {

		_, err := suite.Client.API.CreateTrustCenterDomain(th.SharedTestUser2.UserCtx, testclient.CreateTrustCenterDomainInput{
			CnameRecord:   gofakeit.DomainName(),
			TrustCenterID: tcOrg.Owner.ID,
		})
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	})

	t.Run("only one domain can be added per trustcenter and previews are rejected", func(t *testing.T) {
		freshOrg := th.CreateFreshOrgWithTrustCenter(t)

		resp, err := suite.Client.API.CreateTrustCenterDomain(freshOrg.Owner.UserCtx, testclient.CreateTrustCenterDomainInput{
			CnameRecord:   gofakeit.DomainName(),
			TrustCenterID: freshOrg.TrustCenter.ID,
		})
		assert.NilError(t, err)
		assert.Check(t, is.Equal(enums.CustomDomainTypeExternal, resp.CreateTrustCenterDomain.CustomDomain.DomainType))

		_, err = suite.Client.API.CreateTrustCenterDomain(freshOrg.Owner.UserCtx, testclient.CreateTrustCenterDomainInput{
			CnameRecord:   gofakeit.DomainName(),
			TrustCenterID: freshOrg.TrustCenter.ID,
		})
		assert.ErrorContains(t, err, "domain already exists for this trust center")

		_, err = suite.Client.API.CreateTrustCenterDomain(freshOrg.Owner.UserCtx, testclient.CreateTrustCenterDomainInput{
			CnameRecord:   gofakeit.DomainName(),
			DomainType:    new(enums.CustomDomainTypePreview),
			TrustCenterID: freshOrg.TrustCenter.ID,
		})
		assert.ErrorContains(t, err, "domainType")

		th.CleanupOrganizationDataWithContext(freshOrg.Owner.UserCtx, t)
	})

	t.Run("trust center already has a domain", func(t *testing.T) {
		// Create trust center in testUser2's org to avoid slug conflicts
		testUserDomainExists := suite.UserBuilder(t.Context(), t)
		trustCenter4 := (&th.TrustCenterBuilder{Client: suite.Client}).MustNew(testUserDomainExists.UserCtx, t)

		// Create a custom domain and associate it with the trust center using the builder
		existingDomain := (&th.CustomDomainBuilder{Client: suite.Client, MappableDomainID: mappableDomain.ID}).MustNew(testUserDomainExists.UserCtx, t)

		// Update trust center to have the custom domain using proper context
		ctx := th.SetInternalContext(testUserDomainExists.UserCtx, suite.Client.DB)
		_, err := suite.Client.DB.TrustCenter.UpdateOneID(trustCenter4.ID).SetCustomDomainID(existingDomain.ID).Save(ctx)
		assert.NilError(t, err)

		_, err = suite.Client.API.CreateTrustCenterDomain(testUserDomainExists.UserCtx, testclient.CreateTrustCenterDomainInput{
			CnameRecord:   gofakeit.DomainName(),
			TrustCenterID: trustCenter4.ID,
		})
		assert.ErrorContains(t, err, "domain already exists for this trust center")

		// th.Cleanup
		th.CleanupOrganizationDataWithContext(testUserDomainExists.UserCtx, t)
	})

	th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
	(&th.Cleanup[*generated.MappableDomainDeleteOne]{Client: suite.Client.DB.MappableDomain, IDs: []string{mappableDomain.ID}}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)

}

func TestMutationCreateTrustCenterDomainMappableDomainNotExists(t *testing.T) {
	// Create a new user to avoid slug conflicts
	testUser := suite.UserBuilder(t.Context(), t)
	trustCenter := (&th.TrustCenterBuilder{Client: suite.Client}).MustNew(testUser.UserCtx, t)

	// earlier tests leave the mappable domain of the trust center cname target behind
	existing, err := suite.Client.DB.MappableDomain.Query().
		Where(mappabledomain.Name(testutils.TrustCenterCnameTarget)).
		IDs(th.SetInternalContext(testUser.UserCtx, suite.Client.DB))
	assert.NilError(t, err)

	(&th.Cleanup[*generated.MappableDomainDeleteOne]{Client: suite.Client.DB.MappableDomain, IDs: existing}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)

	t.Run("mappable domain does not exist", func(t *testing.T) {
		_, err := suite.Client.API.CreateTrustCenterDomain(testUser.UserCtx, testclient.CreateTrustCenterDomainInput{
			CnameRecord:   gofakeit.DomainName(),
			TrustCenterID: trustCenter.ID,
		})
		assert.ErrorContains(t, err, th.NotFoundErrorMsg)
	})

	th.CleanupOrganizationDataWithContext(testUser.UserCtx, t)
}
