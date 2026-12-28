package graphapi_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/utils/ulids"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
)

func TestQueryEntity(t *testing.T) {
	entity := (&th.EntityBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)
	anonymousContext := th.CreateAnonymousTrustCenterContext(ulids.New().String(), th.SharedTestUser1.OrganizationID)

	testCases := []struct {
		name     string
		queryID  string
		client   *testclient.TestClient
		ctx      context.Context
		errorMsg string
	}{
		{
			name:    "happy path entity",
			queryID: entity.ID,
			client:  suite.Client.API,
			ctx:     th.SharedTestUser1.UserCtx,
		},
		{
			name:    "happy path entity, using api token",
			queryID: entity.ID,
			client:  suite.Client.APIWithToken,
			ctx:     context.Background(),
		},
		{
			name:    "happy path entity, using personal access token",
			queryID: entity.ID,
			client:  suite.Client.APIWithPAT,
			ctx:     context.Background(),
		},
		{
			name:     "no access",
			queryID:  entity.ID,
			client:   suite.Client.API,
			ctx:      th.SharedTestUser2.UserCtx,
			errorMsg: "entity not found",
		},
		{
			name:     "no access, anonymous user",
			client:   suite.Client.API,
			ctx:      anonymousContext,
			queryID:  entity.ID,
			errorMsg: "entity not found",
		},
	}

	for _, tc := range testCases {
		t.Run("Get "+tc.name, func(t *testing.T) {
			resp, err := tc.client.GetEntityByID(tc.ctx, tc.queryID)

			if tc.errorMsg != "" {
				assert.ErrorContains(t, err, tc.errorMsg)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			assert.Check(t, resp.Entity.ID != "")
		})
	}

	// delete created entity
	(&th.Cleanup[*generated.EntityDeleteOne]{Client: suite.Client.DB.Entity, ID: entity.ID}).MustDelete(th.SharedTestUser1.UserCtx, t)
	// delete the entityType
	(&th.Cleanup[*generated.EntityTypeDeleteOne]{Client: suite.Client.DB.EntityType, ID: entity.EntityTypeID}).MustDelete(th.SharedTestUser1.UserCtx, t)
}

func TestQueryEntities(t *testing.T) {
	entity1 := (&th.EntityBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)
	entity2 := (&th.EntityBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	testCases := []struct {
		name            string
		client          *testclient.TestClient
		ctx             context.Context
		expectedResults int
	}{
		{
			name:            "happy path",
			client:          suite.Client.API,
			ctx:             th.SharedTestUser1.UserCtx,
			expectedResults: 2,
		},
		{
			name:            "happy path, using api token",
			client:          suite.Client.APIWithToken,
			ctx:             context.Background(),
			expectedResults: 2,
		},
		{
			name:            "happy path, using pat",
			client:          suite.Client.APIWithPAT,
			ctx:             context.Background(),
			expectedResults: 2,
		},
		{
			name:            "another user, no entities should be returned",
			client:          suite.Client.API,
			ctx:             th.SharedTestUser2.UserCtx,
			expectedResults: 0,
		},
	}

	for _, tc := range testCases {
		t.Run("List "+tc.name, func(t *testing.T) {
			resp, err := tc.client.GetAllEntities(tc.ctx)
			assert.NilError(t, err)
			assert.Assert(t, resp != nil)

			assert.Check(t, is.Len(resp.Entities.Edges, tc.expectedResults))
		})
	}

	(&th.Cleanup[*generated.EntityDeleteOne]{Client: suite.Client.DB.Entity, IDs: []string{entity1.ID, entity2.ID}}).MustDelete(th.SharedTestUser1.UserCtx, t)
	(&th.Cleanup[*generated.EntityTypeDeleteOne]{Client: suite.Client.DB.EntityType, IDs: []string{entity1.EntityTypeID, entity2.EntityTypeID}}).MustDelete(th.SharedTestUser1.UserCtx, t)
}

func TestQueryEntitiesCatalog(t *testing.T) {
	visible := (&th.EntityBuilder{Client: suite.Client, ExternallyVisible: true}).MustNew(th.SharedSystemAdminUser.UserCtx, t)
	hidden := (&th.EntityBuilder{Client: suite.Client}).MustNew(th.SharedSystemAdminUser.UserCtx, t)

	t.Cleanup(func() {
		(&th.Cleanup[*generated.EntityDeleteOne]{Client: suite.Client.DB.Entity, IDs: []string{visible.ID, hidden.ID}}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)
		(&th.Cleanup[*generated.EntityTypeDeleteOne]{Client: suite.Client.DB.EntityType, IDs: []string{visible.EntityTypeID, hidden.EntityTypeID}}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)
	})

	testCases := []struct {
		name     string
		client   *testclient.TestClient
		ctx      context.Context
		errorMsg string
	}{
		{
			name:   "org member",
			client: suite.Client.API,
			ctx:    th.SharedViewOnlyUser.UserCtx,
		},
		{
			name:   "api token",
			client: suite.Client.APIWithToken,
			ctx:    context.Background(),
		},
		{
			name:     "api token without entity scope",
			client:   th.SetupAPIToken(th.SharedTestUser1.UserCtx, t, []string{"control:write"}),
			ctx:      context.Background(),
			errorMsg: th.MissingScopeErrorMsg,
		},
		{
			name:   "personal access token",
			client: suite.Client.APIWithPAT,
			ctx:    context.Background(),
		},
		{
			name:   "user in another org",
			client: suite.Client.API,
			ctx:    th.SharedTestUser2.UserCtx,
		},
	}

	where := &testclient.EntityWhereInput{IDIn: []string{visible.ID, hidden.ID}}

	for _, tc := range testCases {
		t.Run("Catalog "+tc.name, func(t *testing.T) {
			resp, err := tc.client.GetEntitiesCatalog(tc.ctx, where)

			if tc.errorMsg != "" {
				assert.ErrorContains(t, err, tc.errorMsg)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, is.Len(resp.EntitiesCatalog.Edges, 1))
			assert.Check(t, is.Equal(resp.EntitiesCatalog.Edges[0].Node.ID, visible.ID))
		})
	}
}

func TestQueryEntitiesCatalogLimitsNestedEdges(t *testing.T) {
	users := suite.SeedFreshMinimalOrgUsers(t, false)
	otherOrgUser := suite.UserBuilder(context.Background(), t)

	visible := (&th.EntityBuilder{Client: suite.Client, ExternallyVisible: true}).MustNew(th.SharedSystemAdminUser.UserCtx, t)
	hidden := (&th.EntityBuilder{Client: suite.Client}).MustNew(th.SharedSystemAdminUser.UserCtx, t)

	t.Cleanup(func() {
		(&th.Cleanup[*generated.EntityDeleteOne]{Client: suite.Client.DB.Entity, IDs: []string{visible.ID, hidden.ID}}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)
		(&th.Cleanup[*generated.EntityTypeDeleteOne]{Client: suite.Client.DB.EntityType, IDs: []string{visible.EntityTypeID, hidden.EntityTypeID}}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)
	})

	adopted := (&th.EntityBuilder{Client: suite.Client, CatalogID: visible.ID}).MustNew(users.Owner.UserCtx, t)
	(&th.EntityBuilder{Client: suite.Client, CatalogID: visible.ID}).MustNew(otherOrgUser.UserCtx, t)

	t.Cleanup(func() {
		th.CleanupOrganizationDataWithContext(users.Owner.UserCtx, t)
		th.CleanupOrganizationDataWithContext(otherOrgUser.UserCtx, t)
	})

	where := &testclient.EntityWhereInput{IDIn: []string{visible.ID, hidden.ID}}

	resp, err := suite.Client.API.GetEntitiesCatalogAdopted(users.Member.UserCtx, where)
	assert.NilError(t, err)
	assert.Assert(t, is.Len(resp.EntitiesCatalog.Edges, 1))

	catalogRow := resp.EntitiesCatalog.Edges[0].Node
	assert.Check(t, is.Equal(catalogRow.ID, visible.ID))
	assert.Assert(t, is.Len(catalogRow.Adopted.Edges, 1))

	adoptedRow := catalogRow.Adopted.Edges[0].Node
	assert.Check(t, is.Equal(adoptedRow.ID, adopted.ID))
	assert.Assert(t, adoptedRow.Owner != nil)
	assert.Check(t, is.Len(adoptedRow.Owner.Users.Edges, 3))

	for _, member := range adoptedRow.Owner.Users.Edges {
		assert.Assert(t, is.Len(member.Node.Organizations.Edges, 1))
		assert.Check(t, is.Equal(member.Node.Organizations.Edges[0].Node.ID, users.Owner.OrganizationID))
	}
}

func TestMutationCreateEntity(t *testing.T) {
	entitiesToDelete := []string{}
	entityTypesToDelete := []string{}
	defaultTier := new(enums.VendorTierStandard)

	entityType := (&th.EntityTypeBuilder{Client: suite.Client, Name: "superheros"}).MustNew(th.SharedTestUser1.UserCtx, t)
	entityTypeAnotherOrg := (&th.EntityTypeBuilder{Client: suite.Client, Name: "villains"}).MustNew(th.SharedTestUser2.UserCtx, t)

	testCases := []struct {
		name           string
		entityTypeName *string
		request        testclient.CreateEntityInput
		client         *testclient.TestClient
		ctx            context.Context
		expectedErr    string
	}{
		{
			name: "happy path, minimal input",
			request: testclient.CreateEntityInput{
				Name: new("fraser fir"),
				Tier: defaultTier,
			},
			client: suite.Client.API,
			ctx:    th.SharedTestUser1.UserCtx,
		},
		{
			name: "happy path, all input with entity type",
			request: testclient.CreateEntityInput{
				Name:        new("mitb"),
				DisplayName: new("fraser fir"),
				Description: new("the pine trees of appalachia"),
				Domains:     []string{"https://appalachiatrees.com"},
				Status:      &enums.EntityStatusUnderReview,
				Tier:        defaultTier,
				Note: &testclient.CreateNoteInput{
					Text: "matt is the best",
				},
			},
			entityTypeName: &entityType.Name,
			client:         suite.Client.API,
			ctx:            th.SharedAdminUser.UserCtx,
		},
		{
			name: "not allowed to use another org's entity type",
			request: testclient.CreateEntityInput{
				Name: new("peter pan"),
				Tier: defaultTier,
			},
			entityTypeName: &entityTypeAnotherOrg.Name,
			client:         suite.Client.API,
			ctx:            th.SharedTestUser1.UserCtx,
			expectedErr:    "invalid or unparsable field: entity_type_name",
		},
		{
			name: "happy path, using api token",
			request: testclient.CreateEntityInput{
				Name: new("douglas fir"),
				Tier: defaultTier,
			},
			client: suite.Client.APIWithToken,
			ctx:    context.Background(),
		},
		{
			name: "happy path, using pat",
			request: testclient.CreateEntityInput{
				Name:    new("blue spruce"),
				OwnerID: &th.SharedTestUser1.OrganizationID,
				Tier:    defaultTier,
			},
			client: suite.Client.APIWithPAT,
			ctx:    context.Background(),
		},
		{
			name: "do not create if not allowed",
			request: testclient.CreateEntityInput{
				Name: new("test-entity"),
				Tier: defaultTier,
			},
			client:      suite.Client.API,
			ctx:         th.SharedViewOnlyUser.UserCtx,
			expectedErr: th.NotAuthorizedErrorMsg,
		},
		{
			name: "missing name, but display name provided",
			request: testclient.CreateEntityInput{
				DisplayName: new("fraser firs"),
				Tier:        defaultTier,
			},
			client: suite.Client.API,
			ctx:    th.SharedTestUser1.UserCtx,
		},
		{
			name: "name already exists, different casing is allowed",
			request: testclient.CreateEntityInput{
				Name: new("Blue spruce"),
				Tier: defaultTier,
			},
			client: suite.Client.API,
			ctx:    th.SharedTestUser1.UserCtx,
		},
		{
			name: "invalid domain(s)",
			request: testclient.CreateEntityInput{
				Name:    new("stone pines"),
				Domains: []string{"appalachiatrees"},
				Tier:    defaultTier,
			},
			client:      suite.Client.API,
			ctx:         th.SharedTestUser1.UserCtx,
			expectedErr: "invalid or unparsable field: domains",
		},
	}

	for _, tc := range testCases {
		t.Run("Create "+tc.name, func(t *testing.T) {
			resp, err := tc.client.CreateEntity(tc.ctx, tc.request, tc.entityTypeName, nil, nil, nil, nil)
			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)

			// Name is set to the Display Name if not provided
			if tc.request.Name == nil {
				assert.Check(t, is.Contains(*resp.CreateEntity.Entity.Name, *tc.request.DisplayName))
			} else {
				assert.Check(t, is.Equal(*tc.request.Name, *resp.CreateEntity.Entity.Name))
			}

			// Display Name is set to the Name if not provided
			if tc.request.DisplayName == nil {
				assert.Check(t, is.Equal(*tc.request.Name, *resp.CreateEntity.Entity.DisplayName))
			} else {
				assert.Check(t, is.Equal(*tc.request.DisplayName, *resp.CreateEntity.Entity.DisplayName))
			}

			if tc.request.Description == nil {
				assert.Check(t, is.Equal(*resp.CreateEntity.Entity.Description, ""))
			} else {
				assert.Check(t, is.Equal(*tc.request.Description, *resp.CreateEntity.Entity.Description))
			}

			if tc.request.Domains != nil {
				assert.Check(t, is.DeepEqual(tc.request.Domains, resp.CreateEntity.Entity.Domains))
			}

			if tc.request.Status != nil {
				assert.Check(t, is.DeepEqual(tc.request.Status, resp.CreateEntity.Entity.Status))
			} else {
				// default status is active
				assert.Check(t, is.Equal(enums.EntityStatusActive, *resp.CreateEntity.Entity.Status))
			}

			if tc.request.Note != nil {
				assert.Check(t, is.Len(resp.CreateEntity.Entity.Notes.Edges, 1))
				assert.Check(t, is.Equal(tc.request.Note.Text, resp.CreateEntity.Entity.Notes.Edges[0].Node.Text))
			}

			if tc.entityTypeName != nil {
				assert.Check(t, resp.CreateEntity.Entity.EntityType != nil)
				assert.Check(t, is.Equal(*tc.entityTypeName, resp.CreateEntity.Entity.EntityType.Name))
			} else {
				assert.Check(t, resp.CreateEntity.Entity.EntityType == nil)
			}

			entitiesToDelete = append(entitiesToDelete, resp.CreateEntity.Entity.ID)

			if resp.CreateEntity.Entity.EntityType != nil {
				entityTypesToDelete = append(entityTypesToDelete, resp.CreateEntity.Entity.EntityType.ID)
			}
		})
	}

	(&th.Cleanup[*generated.EntityDeleteOne]{Client: suite.Client.DB.Entity, IDs: entitiesToDelete}).MustDelete(th.SharedTestUser1.UserCtx, t)
	(&th.Cleanup[*generated.EntityTypeDeleteOne]{Client: suite.Client.DB.EntityType, IDs: entityTypesToDelete}).MustDelete(th.SharedTestUser1.UserCtx, t)
}

func TestMutationCreateEntityEnrichment(t *testing.T) {
	systemCtx := th.SetInternalContext(th.SharedSystemAdminUser.UserCtx, suite.Client.DB)

	name := "Enriched Vendor " + ulids.New().String()
	description := "Seeded subprocessor description"
	logoRemoteURL := "https://example.com/enriched-logo.png"

	subprocessor := (&th.SubprocessorBuilder{
		Client:        suite.Client,
		Name:          name,
		Description:   description,
		LogoRemoteURL: logoRemoteURL,
	}).MustNew(th.SharedSystemAdminUser.UserCtx, t)

	resp, err := suite.Client.API.CreateEntity(th.SharedTestUser1.UserCtx, testclient.CreateEntityInput{
		Name: new(strings.ToUpper(name)),
		Tier: new(enums.VendorTierStandard),
	}, nil, nil, nil, nil, nil)

	assert.NilError(t, err)
	assert.Assert(t, resp != nil)

	assert.Check(t, is.Equal(description, *resp.CreateEntity.Entity.Description))
	assert.Check(t, is.Equal(logoRemoteURL, *resp.CreateEntity.Entity.LogoRemoteURL))

	userDescription := "User provided description"
	userLogoURL := "https://example.com/requested-logo.png"

	entityResp, err := suite.Client.API.CreateEntity(th.SharedTestUser1.UserCtx, testclient.CreateEntityInput{
		Name:          new(name + " entity"),
		DisplayName:   new(name),
		Description:   new(userDescription),
		Tier:          new(enums.VendorTierStandard),
		LogoRemoteURL: new(userLogoURL),
	}, nil, nil, nil, nil, nil)

	assert.NilError(t, err)
	assert.Assert(t, entityResp != nil)
	assert.Check(t, is.Equal(userDescription, *entityResp.CreateEntity.Entity.Description))
	assert.Check(t, is.Equal(userLogoURL, *entityResp.CreateEntity.Entity.LogoRemoteURL))

	(&th.Cleanup[*generated.EntityDeleteOne]{Client: suite.Client.DB.Entity, IDs: []string{resp.CreateEntity.Entity.ID, entityResp.CreateEntity.Entity.ID}}).MustDelete(th.SharedTestUser1.UserCtx, t)
	(&th.Cleanup[*generated.SubprocessorDeleteOne]{Client: suite.Client.DB.Subprocessor, ID: subprocessor.ID}).MustDelete(systemCtx, t)
}

func TestMutationUpdateEntity(t *testing.T) {
	entity := (&th.EntityBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)
	numNotes := 0
	numDomains := 0

	testCases := []struct {
		name        string
		request     testclient.UpdateEntityInput
		client      *testclient.TestClient
		ctx         context.Context
		expectedErr string
	}{
		{
			name: "happy path, update display name",
			request: testclient.UpdateEntityInput{
				DisplayName:    new("blue spruce"),
				ApprovedForUse: new(true),
				Note: &testclient.CreateNoteInput{
					Text: "the pine tree with blue-green colored needles",
				},
			},
			client: suite.Client.API,
			ctx:    th.SharedTestUser1.UserCtx,
		},
		{
			name: "update description using api token",
			request: testclient.UpdateEntityInput{
				Description: new("the pine tree with blue-green colored needles"),
				Status:      &enums.EntityStatusDraft,
			},
			client: suite.Client.APIWithToken,
			ctx:    context.Background(),
		},
		{
			name: "update notes, domains using personal access token",
			request: testclient.UpdateEntityInput{
				Note: &testclient.CreateNoteInput{
					Text: "the pine tree with blue-green colored needles",
				},
				Domains: []string{"https://appalachiatrees.com"},
				Status:  &enums.EntityStatusActive,
			},
			client: suite.Client.APIWithPAT,
			ctx:    context.Background(),
		},
		{
			name: "update status and domain",
			request: testclient.UpdateEntityInput{
				Status:         &enums.EntityStatusSuspended,
				AppendDomains:  []string{"example.com"},
				ApprovedForUse: new(false),
			},
			client: suite.Client.API,
			ctx:    th.SharedTestUser1.UserCtx,
		},
		{
			name: "conflicting status and approved for use, approved should take precedence",
			request: testclient.UpdateEntityInput{
				Status:         &enums.EntityStatusActive,
				ApprovedForUse: new(false),
			},
			client: suite.Client.API,
			ctx:    th.SharedTestUser1.UserCtx,
		},
		{
			name: "not allowed to update",
			request: testclient.UpdateEntityInput{
				Description: new("pine trees of the west"),
			},
			client:      suite.Client.API,
			ctx:         th.SharedViewOnlyUser.UserCtx,
			expectedErr: th.NotAuthorizedErrorMsg,
		},
		{
			name: "not allowed to update, no access to entity",
			request: testclient.UpdateEntityInput{
				Description: new("pine trees of the west"),
			},
			client:      suite.Client.API,
			ctx:         th.SharedTestUser2.UserCtx,
			expectedErr: "entity not found",
		},
	}

	for _, tc := range testCases {
		t.Run("Update "+tc.name, func(t *testing.T) {
			resp, err := tc.client.UpdateEntity(tc.ctx, entity.ID, tc.request, nil, nil, nil, nil)
			if tc.expectedErr != "" {

				assert.ErrorContains(t, err, tc.expectedErr)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)

			if tc.request.Description != nil {
				assert.Check(t, is.Equal(*tc.request.Description, *resp.UpdateEntity.Entity.Description))
			}

			if tc.request.DisplayName != nil {
				assert.Check(t, is.Equal(*tc.request.DisplayName, *resp.UpdateEntity.Entity.DisplayName))
			}

			if tc.request.Status != nil {
				assert.Check(t, is.Equal(*tc.request.Status, *resp.UpdateEntity.Entity.Status))
			}

			if tc.request.Domains != nil {
				numDomains++

				assert.Check(t, is.Contains(resp.UpdateEntity.Entity.Domains, tc.request.Domains[0]))
				assert.Check(t, is.Len(resp.UpdateEntity.Entity.Domains, numDomains))
			}

			if tc.request.AppendDomains != nil {
				numDomains++

				assert.Check(t, is.Contains(resp.UpdateEntity.Entity.Domains, tc.request.AppendDomains[0]))
				assert.Check(t, is.Len(resp.UpdateEntity.Entity.Domains, numDomains))
			}

			if tc.request.Note != nil {
				numNotes++

				assert.Check(t, is.Len(resp.UpdateEntity.Entity.Notes.Edges, numNotes))
				assert.Check(t, is.Equal(tc.request.Note.Text, resp.UpdateEntity.Entity.Notes.Edges[0].Node.Text))
			}

			// if approed for use is set, it should always respect that over status
			if tc.request.ApprovedForUse != nil {
				assert.Check(t, is.Equal(*tc.request.ApprovedForUse, *resp.UpdateEntity.Entity.ApprovedForUse))
			} else if tc.request.Status != nil {
				// else its done based on status, where active and approved are approved
				status := *tc.request.Status
				if slices.Contains([]enums.EntityStatus{enums.EntityStatusApproved, enums.EntityStatusActive}, status) {
					assert.Check(t, *resp.UpdateEntity.Entity.ApprovedForUse)
				} else {
					assert.Check(t, !*resp.UpdateEntity.Entity.ApprovedForUse)
				}
			}
		})
	}

	(&th.Cleanup[*generated.EntityDeleteOne]{Client: suite.Client.DB.Entity, ID: entity.ID}).MustDelete(th.SharedTestUser1.UserCtx, t)
	(&th.Cleanup[*generated.EntityTypeDeleteOne]{Client: suite.Client.DB.EntityType, ID: entity.EntityTypeID}).MustDelete(th.SharedTestUser1.UserCtx, t)
}

func TestMutationDeleteEntity(t *testing.T) {
	entity1 := (&th.EntityBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)
	entity2 := (&th.EntityBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)
	entity3 := (&th.EntityBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	testCases := []struct {
		name        string
		idToDelete  string
		client      *testclient.TestClient
		ctx         context.Context
		expectedErr string
	}{
		{
			name:        "not allowed to delete",
			idToDelete:  entity1.ID,
			client:      suite.Client.API,
			ctx:         th.SharedViewOnlyUser.UserCtx,
			expectedErr: th.NotAuthorizedErrorMsg,
		},
		{
			name:       "happy path, delete entity",
			idToDelete: entity1.ID,
			client:     suite.Client.API,
			ctx:        th.SharedTestUser1.UserCtx,
		},
		{
			name:        "entity already deleted, not found",
			idToDelete:  entity1.ID,
			client:      suite.Client.API,
			ctx:         th.SharedTestUser1.UserCtx,
			expectedErr: "entity not found",
		},
		{
			name:       "happy path, delete entity using api token",
			idToDelete: entity2.ID,
			client:     suite.Client.APIWithToken,
			ctx:        context.Background(),
		},
		{
			name:       "happy path, delete entity using personal access token",
			idToDelete: entity3.ID,
			client:     suite.Client.APIWithPAT,
			ctx:        context.Background(),
		},
		{
			name:        "unknown entity, not found",
			idToDelete:  ulids.New().String(),
			client:      suite.Client.API,
			ctx:         th.SharedTestUser1.UserCtx,
			expectedErr: "entity not found",
		},
	}

	for _, tc := range testCases {
		t.Run("Delete "+tc.name, func(t *testing.T) {
			resp, err := tc.client.DeleteEntity(tc.ctx, tc.idToDelete)
			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)
			assert.Check(t, is.Equal(tc.idToDelete, resp.DeleteEntity.DeletedID))
		})
	}

	(&th.Cleanup[*generated.EntityTypeDeleteOne]{Client: suite.Client.DB.EntityType, IDs: []string{entity1.EntityTypeID, entity2.EntityTypeID, entity3.EntityTypeID}}).MustDelete(th.SharedTestUser1.UserCtx, t)
}
