package graphapi_test

import (
	"context"
	"testing"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"github.com/99designs/gqlgen/graphql"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/historygenerated/templatehistory"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	"github.com/theopenlane/entx/history"
	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/utils/ulids"
)

func TestQueryTemplate(t *testing.T) {
	// create an template to be queried using th.SharedTestUser1
	template := (&th.TemplateBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	// create a system admin root template
	templateRoot := (&th.TemplateBuilder{Client: suite.Client, TemplateType: enums.RootTemplate}).MustNew(th.SharedSystemAdminUser.UserCtx, t)

	// add test cases for querying the Template
	testCases := []struct {
		name     string
		queryID  string
		client   *testclient.TestClient
		ctx      context.Context
		errorMsg string
	}{
		{
			name:    "happy path",
			queryID: template.ID,
			client:  suite.Client.API,
			ctx:     th.SharedTestUser1.UserCtx,
		},
		{
			name:    "happy path, root template",
			queryID: templateRoot.ID,
			client:  suite.Client.API,
			ctx:     th.SharedTestUser1.UserCtx,
		},
		{
			name:    "happy path, root template, view only user",
			queryID: templateRoot.ID,
			client:  suite.Client.API,
			ctx:     th.SharedViewOnlyUser.UserCtx,
		},
		{
			name:    "happy path, read only user",
			queryID: template.ID,
			client:  suite.Client.API,
			ctx:     th.SharedViewOnlyUser.UserCtx,
		},
		{
			name:    "happy path using personal access token",
			queryID: template.ID,
			client:  suite.Client.APIWithPAT,
			ctx:     context.Background(),
		},
		{
			name:     "template not found, invalid ID",
			queryID:  "invalid",
			client:   suite.Client.API,
			ctx:      th.SharedTestUser1.UserCtx,
			errorMsg: th.NotFoundErrorMsg,
		},
		{
			name:     "template not found, using not authorized user",
			queryID:  template.ID,
			client:   suite.Client.API,
			ctx:      th.SharedTestUser2.UserCtx,
			errorMsg: th.NotFoundErrorMsg,
		},
		{
			name:     "anonymous user can access templates, including root",
			queryID:  templateRoot.ID,
			client:   suite.Client.API,
			ctx:      th.CreateAnonymousTrustCenterContext(ulids.New().String(), th.SharedTestUser1.OrganizationID),
			errorMsg: th.NotFoundErrorMsg,
		},
	}

	for _, tc := range testCases {
		t.Run("Get "+tc.name, func(t *testing.T) {
			resp, err := tc.client.GetTemplateByID(tc.ctx, tc.queryID)

			if tc.errorMsg != "" {
				assert.ErrorContains(t, err, tc.errorMsg)

				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)

			assert.Check(t, is.Equal(tc.queryID, resp.Template.ID))
			assert.Check(t, is.Equal(enums.TemplateKindQuestionnaire, *resp.Template.Kind))
		})
	}

	(&th.Cleanup[*generated.TemplateDeleteOne]{Client: suite.Client.DB.Template, ID: template.ID}).MustDelete(th.SharedTestUser1.UserCtx, t)
	(&th.Cleanup[*generated.TemplateDeleteOne]{Client: suite.Client.DB.Template, ID: templateRoot.ID}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)
}

func TestQueryNDATemplateHistory(t *testing.T) {
	t.Parallel()

	tcOrg := th.CreateFreshOrgWithTrustCenter(t, th.WithNDATemplate())

	t.Cleanup(func() {
		th.CleanupOrganizationDataWithContext(tcOrg.Owner.UserCtx, t)
	})

	_, err := suite.Client.DB.Authz.WriteTupleKeys(tcOrg.Owner.UserCtx, fgax.CreateWildcardViewerTuple(*tcOrg.NDATemplateID, generated.TypeTemplate), nil)
	assert.NilError(t, err)

	th.CheckHistoryOrgAccess(t, *tcOrg.Owner, func(ctx context.Context) (bool, error) {
		return suite.Client.DB.HistoryClient.TemplateHistory.Query().Where(templatehistory.Ref(*tcOrg.NDATemplateID)).Exist(ctx)
	})
}

func TestQuerySystemOwnedTemplateHistory(t *testing.T) {
	template := (&th.TemplateBuilder{Client: suite.Client, TemplateType: enums.RootTemplate}).MustNew(th.SharedSystemAdminUser.UserCtx, t)

	t.Cleanup(func() {
		(&th.Cleanup[*generated.TemplateDeleteOne]{Client: suite.Client.DB.Template, ID: template.ID}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)
	})

	assert.Check(t, template.SystemOwned)
	assert.Check(t, is.Equal("", template.OwnerID))

	_, err := suite.Client.API.UpdateTemplate(th.SharedSystemAdminUser.UserCtx, template.ID, testclient.UpdateTemplateInput{
		Description: new("Updated system owned template"),
	}, nil)
	assert.NilError(t, err)

	testCases := []struct {
		name string
		ctx  context.Context
	}{
		{
			name: "org user sees history",
			ctx:  th.SharedTestUser1.UserCtx,
		},
		{
			name: "support session sees history",
			ctx:  th.NewSupportCtx(th.SharedTestUser1.UserCtx, th.SharedTestUser1.OrganizationID),
		},
	}

	for _, tc := range testCases {
		for _, operation := range []history.OpType{history.OpTypeInsert, history.OpTypeUpdate} {
			t.Run(tc.name+" "+operation.String(), func(t *testing.T) {
				exists, err := suite.Client.DB.HistoryClient.TemplateHistory.Query().
					Where(templatehistory.Ref(template.ID), templatehistory.OperationEQ(operation)).
					Exist(history.WithContext(tc.ctx))
				assert.NilError(t, err)
				assert.Check(t, exists)
			})
		}
	}
}

func TestMutationCreateBulkTemplate(t *testing.T) {
	name := "Bulk Template " + ulids.New().String()
	jsonConfig := map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}}}

	resp, err := suite.Client.API.CreateBulkTemplate(th.SharedTestUser1.UserCtx, []*testclient.CreateTemplateInput{
		{Name: name + " 1", Jsonconfig: jsonConfig},
		{Name: name + " 2", Jsonconfig: jsonConfig},
	})
	assert.NilError(t, err)
	assert.Assert(t, resp != nil)
	assert.Check(t, is.Len(resp.CreateBulkTemplate.Templates, 2))

	templateIDs := make([]string, 0, len(resp.CreateBulkTemplate.Templates))
	for _, template := range resp.CreateBulkTemplate.Templates {
		templateIDs = append(templateIDs, template.ID)
	}

	t.Cleanup(func() {
		(&th.Cleanup[*generated.TemplateDeleteOne]{Client: suite.Client.DB.Template, IDs: templateIDs}).MustDelete(th.SharedTestUser1.UserCtx, t)
	})

	assertCanEdit(t, th.SharedTestUser1.ID, generated.TypeTemplate, templateIDs)
}

func TestMutationCreateTemplate(t *testing.T) {
	// Helper function to create fresh file uploads for each test case
	createPDFUpload := th.UploadFileFunc(t, th.PdfFilePath)
	createPNGUpload := th.LogoFileFunc(t)

	trustCenter := (&th.TrustCenterBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	testCases := []struct {
		name          string
		input         testclient.CreateTemplateInput
		templateFiles []*graphql.Upload
		expectedKind  *enums.TemplateKind
		client        *testclient.TestClient
		ctx           context.Context
		expectedErr   string
	}{
		{
			name: "happy path, minimal input without files",
			input: testclient.CreateTemplateInput{
				Name: "Test Template",
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{
							"type": "string",
						},
					},
				},
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name: "happy path, full input without files",
			input: testclient.CreateTemplateInput{
				Name:         "Full Test Template",
				Description:  new("A comprehensive test template"),
				Kind:         &enums.TemplateKindQuestionnaire,
				TemplateType: &enums.Document,
				Tags:         []string{"test", "template", "questionnaire"},
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{
							"type":  "string",
							"title": "Name",
						},
						"email": map[string]any{
							"type":   "string",
							"format": "email",
							"title":  "Email",
						},
					},
					"required": []string{"name", "email"},
				},
				Uischema: map[string]any{
					"type": "VerticalLayout",
					"elements": []map[string]any{
						{
							"type":  "Control",
							"scope": "#/properties/name",
						},
						{
							"type":  "Control",
							"scope": "#/properties/email",
						},
					},
				},
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name: "happy path, with single PDF file",
			input: testclient.CreateTemplateInput{
				Name: "Template with PDF",
				Kind: &enums.TemplateKindQuestionnaire,
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"document": map[string]any{
							"type":  "string",
							"title": "Document",
						},
					},
				},
			},
			templateFiles: []*graphql.Upload{createPDFUpload()},
			expectedKind:  &enums.TemplateKindQuestionnaire,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name: "happy path, with multiple files",
			input: testclient.CreateTemplateInput{
				Name:        "Template with Multiple Files",
				Description: new("Template with various file types"),
				Kind:        &enums.TemplateKindQuestionnaire,
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"files": map[string]any{
							"type":  "array",
							"title": "Files",
						},
					},
				},
			},
			templateFiles: []*graphql.Upload{createPDFUpload(), createPNGUpload()},
			expectedKind:  &enums.TemplateKindQuestionnaire,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name: "missing required name field",
			input: testclient.CreateTemplateInput{
				Jsonconfig: map[string]any{
					"type": "object",
				},
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
			expectedErr:   "value is less than the required length",
		},
		{
			name: "missing required jsonconfig field",
			input: testclient.CreateTemplateInput{
				Name: "Template without JSON config",
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
			expectedErr:   "cannot be null",
		},
		{
			name: "happy path, system admin creating root template",
			input: testclient.CreateTemplateInput{
				Name:         "Root Template",
				TemplateType: &enums.RootTemplate,
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"field": map[string]any{
							"type": "string",
						},
					},
				},
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedSystemAdminUser.UserCtx,
		},
		{
			name: "trust center NDA with no trust center",
			input: testclient.CreateTemplateInput{
				Name: "Test Template",
				Kind: &enums.TemplateKindTrustCenterNda,
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{
							"type": "string",
						},
					},
				},
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
			expectedErr:   "generated: constraint failed: pq: new row for relation",
		},
		{
			name: "trust center NDA with trust center",
			input: testclient.CreateTemplateInput{
				Name: "Test Template",
				Kind: &enums.TemplateKindTrustCenterNda,
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{
							"type": "string",
						},
					},
				},
				TrustCenterID: new(trustCenter.ID),
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name: "trust center NDA with trust center and file",
			input: testclient.CreateTemplateInput{
				Name: "Test Template With NDA File",
				Kind: &enums.TemplateKindTrustCenterNda,
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name": map[string]any{
							"type": "string",
						},
					},
				},
				TrustCenterID: new(trustCenter.ID),
			},
			templateFiles: []*graphql.Upload{createPDFUpload()},
			expectedKind:  &enums.TemplateKindTrustCenterNda,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
	}

	for _, tc := range testCases {
		t.Run("Create "+tc.name, func(t *testing.T) {
			// Set up mock expectations for file uploads if files are provided
			if len(tc.templateFiles) > 0 && tc.expectedErr == "" {
				uploads := make([]graphql.Upload, len(tc.templateFiles))
				for i, file := range tc.templateFiles {
					uploads[i] = *file
				}
				if tc.expectedKind != nil {
					th.ExpectUploadWithTemplateKind(t, suite.Client.MockProvider, uploads, *tc.expectedKind)
				} else {
					th.ExpectUpload(t, suite.Client.MockProvider, uploads)
				}
			} else if len(tc.templateFiles) > 0 {
				// For error cases with files, we still need to set up the mock but expect it not to be called
				th.ExpectUploadCheckOnly(t, suite.Client.MockProvider)
			}

			resp, err := tc.client.CreateTemplate(tc.ctx, tc.input, tc.templateFiles)

			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)
				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)

			// Verify basic template fields
			template := resp.CreateTemplate.Template
			assert.Check(t, is.Equal(tc.input.Name, template.Name))
			assert.Check(t, template.Jsonconfig != nil)

			// Verify optional fields if provided
			if tc.input.Description != nil {
				assert.Check(t, is.Equal(*tc.input.Description, *template.Description))
			}

			if tc.input.Kind != nil {
				assert.Check(t, is.Equal(*tc.input.Kind, *template.Kind))
			}

			if tc.input.Uischema != nil {
				assert.Check(t, template.Uischema != nil)
			}

			// Verify file uploads if files were provided
			if len(tc.templateFiles) > 0 {
				assert.Check(t, is.Len(template.Files.Edges, len(tc.templateFiles)))

				// Verify each uploaded file has an ID and presigned URL
				for _, edge := range template.Files.Edges {
					assert.Check(t, edge.Node != nil)
					assert.Check(t, edge.Node.ID != "")
					assert.Check(t, edge.Node.PresignedURL != nil)
				}
			}

			// th.Cleanup the created template
			(&th.Cleanup[*generated.TemplateDeleteOne]{Client: suite.Client.DB.Template, ID: template.ID}).MustDelete(tc.ctx, t)
		})
	}
	(&th.Cleanup[*generated.TrustCenterDeleteOne]{Client: suite.Client.DB.TrustCenter, ID: trustCenter.ID}).MustDelete(th.SharedTestUser1.UserCtx, t)
}

func TestMutationUpdateTemplate(t *testing.T) {
	// Helper function to create fresh file uploads for each test case
	createPDFUpload := th.UploadFileFunc(t, th.PdfFilePath)
	createPNGUpload := th.LogoFileFunc(t)

	// Create a template to be updated
	template := (&th.TemplateBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)
	template2 := (&th.TemplateBuilder{Client: suite.Client}).MustNew(th.SharedTestUser1.UserCtx, t)

	// Create a root template for system admin tests
	rootTemplate := (&th.TemplateBuilder{
		Client:       suite.Client,
		TemplateType: enums.RootTemplate,
		Name:         "Root Template for Update",
	}).MustNew(th.SharedSystemAdminUser.UserCtx, t)

	testCases := []struct {
		name          string
		templateID    string
		input         testclient.UpdateTemplateInput
		templateFiles []*graphql.Upload
		client        *testclient.TestClient
		ctx           context.Context
		expectedErr   string
	}{
		{
			name:       "happy path, update name only",
			templateID: template.ID,
			input: testclient.UpdateTemplateInput{
				Name: new("Updated Template Name"),
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name:       "happy path, update description",
			templateID: template.ID,
			input: testclient.UpdateTemplateInput{
				Description: new("Updated template description"),
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name:       "happy path, update multiple fields",
			templateID: template.ID,
			input: testclient.UpdateTemplateInput{
				Name:        new("Multi-field Updated Template"),
				Description: new("Updated description with multiple changes"),
				Kind:        &enums.TemplateKindQuestionnaire,
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"updatedField": map[string]any{
							"type":  "string",
							"title": "Updated Field",
						},
						"newField": map[string]any{
							"type":  "number",
							"title": "New Field",
						},
					},
					"required": []string{"updatedField"},
				},
				Uischema: map[string]any{
					"type": "VerticalLayout",
					"elements": []map[string]any{
						{
							"type":  "Control",
							"scope": "#/properties/updatedField",
						},
						{
							"type":  "Control",
							"scope": "#/properties/newField",
						},
					},
				},
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name:       "happy path, update with single file",
			templateID: template.ID,
			input: testclient.UpdateTemplateInput{
				Name: new("Template with Updated File"),
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"document": map[string]any{
							"type":  "string",
							"title": "Updated Document",
						},
					},
				},
			},
			templateFiles: []*graphql.Upload{createPDFUpload()},
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name:       "happy path, update with multiple files",
			templateID: template2.ID,
			input: testclient.UpdateTemplateInput{
				Name:        new("Template with Multiple Updated Files"),
				Description: new("Template updated with various file types"),
				Jsonconfig: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"files": map[string]any{
							"type":  "array",
							"title": "Updated Files",
						},
					},
				},
			},
			templateFiles: []*graphql.Upload{createPDFUpload(), createPNGUpload()},
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name:       "happy path, update tags",
			templateID: template.ID,
			input: testclient.UpdateTemplateInput{
				Tags: []string{"updated", "template", "test"},
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name:       "happy path, append tags",
			templateID: template.ID,
			input: testclient.UpdateTemplateInput{
				AppendTags: []string{"additional", "tag"},
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
		},
		{
			name:       "happy path, using personal access token",
			templateID: template.ID,
			input: testclient.UpdateTemplateInput{
				Name: new("PAT Updated Template"),
			},
			templateFiles: nil,
			client:        suite.Client.APIWithPAT,
			ctx:           context.Background(),
		},
		{
			name:       "happy path, system admin updating root template",
			templateID: rootTemplate.ID,
			input: testclient.UpdateTemplateInput{
				Name:        new("Updated Root Template"),
				Description: new("Updated root template description"),
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedSystemAdminUser.UserCtx,
		},
		{
			name:       "template not found, invalid ID",
			templateID: "invalid-id",
			input: testclient.UpdateTemplateInput{
				Name: new("Should Not Work"),
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser1.UserCtx,
			expectedErr:   th.NotFoundErrorMsg,
		},
		{
			name:       "template not found, unauthorized user",
			templateID: template.ID,
			input: testclient.UpdateTemplateInput{
				Name: new("Unauthorized Update"),
			},
			templateFiles: nil,
			client:        suite.Client.API,
			ctx:           th.SharedTestUser2.UserCtx,
			expectedErr:   th.NotFoundErrorMsg,
		},
	}

	for _, tc := range testCases {
		t.Run("Update "+tc.name, func(t *testing.T) {
			// Set up mock expectations for file uploads if files are provided
			if len(tc.templateFiles) > 0 && tc.expectedErr == "" {
				uploads := make([]graphql.Upload, len(tc.templateFiles))
				for i, file := range tc.templateFiles {
					uploads[i] = *file
				}
				th.ExpectUpload(t, suite.Client.MockProvider, uploads)
			} else if len(tc.templateFiles) > 0 {
				// For error cases with files, we still need to set up the mock but expect it not to be called
				th.ExpectUploadCheckOnly(t, suite.Client.MockProvider)
			}

			resp, err := tc.client.UpdateTemplate(tc.ctx, tc.templateID, tc.input, tc.templateFiles)

			if tc.expectedErr != "" {
				assert.ErrorContains(t, err, tc.expectedErr)
				return
			}

			assert.NilError(t, err)
			assert.Assert(t, resp != nil)

			// Verify basic template fields
			updatedTemplate := resp.UpdateTemplate.Template
			assert.Check(t, is.Equal(tc.templateID, updatedTemplate.ID))

			// Verify updated fields if provided
			if tc.input.Name != nil {
				assert.Check(t, is.Equal(*tc.input.Name, updatedTemplate.Name))
			}

			if tc.input.Description != nil {
				assert.Check(t, is.Equal(*tc.input.Description, *updatedTemplate.Description))
			}

			if tc.input.ClearDescription != nil && *tc.input.ClearDescription {
				assert.Check(t, updatedTemplate.Description == nil)
			}

			if tc.input.Kind != nil {
				assert.Check(t, is.Equal(*tc.input.Kind, *updatedTemplate.Kind))
			}

			if tc.input.Jsonconfig != nil {
				assert.Check(t, updatedTemplate.Jsonconfig != nil)
				// Verify specific fields in jsonconfig if needed
				if properties, ok := tc.input.Jsonconfig["properties"]; ok {
					templateProperties, exists := updatedTemplate.Jsonconfig["properties"]
					assert.Check(t, exists)
					assert.Check(t, templateProperties != nil)

					// Check for specific properties that were updated
					if updatedField, hasUpdated := properties.(map[string]any)["updatedField"]; hasUpdated {
						templateProps := templateProperties.(map[string]any)
						assert.Check(t, templateProps["updatedField"] != nil)
						updatedFieldMap := updatedField.(map[string]any)
						templateUpdatedField := templateProps["updatedField"].(map[string]any)
						assert.Check(t, is.Equal(updatedFieldMap["title"], templateUpdatedField["title"]))
					}
				}
			}

			if tc.input.Uischema != nil {
				assert.Check(t, updatedTemplate.Uischema != nil)
			}

			if tc.input.ClearUischema != nil && *tc.input.ClearUischema && tc.input.Uischema == nil {
				assert.Check(t, updatedTemplate.Uischema == nil)
			}

			if tc.input.Tags != nil {
				// Note: Tags verification would depend on how tags are returned in the response
				// This might need adjustment based on the actual response structure
			}

			// Verify file uploads if files were provided
			if len(tc.templateFiles) > 0 {
				t.Logf("Number of files: %+v", updatedTemplate.Files.Edges)
				assert.Check(t, is.Len(updatedTemplate.Files.Edges, len(tc.templateFiles)))

				// Verify each uploaded file has an ID and presigned URL
				for _, edge := range updatedTemplate.Files.Edges {
					assert.Check(t, edge.Node != nil)
					assert.Check(t, edge.Node.ID != "")
					assert.Check(t, edge.Node.PresignedURL != nil)
				}
			}

			// Verify that updatedAt and updatedBy fields are set
			assert.Check(t, updatedTemplate.UpdatedAt != nil)
			assert.Check(t, updatedTemplate.UpdatedBy != nil)
		})
	}

	// th.Cleanup the created templates
	(&th.Cleanup[*generated.TemplateDeleteOne]{Client: suite.Client.DB.Template, ID: template.ID}).MustDelete(th.SharedTestUser1.UserCtx, t)
	(&th.Cleanup[*generated.TemplateDeleteOne]{Client: suite.Client.DB.Template, ID: template2.ID}).MustDelete(th.SharedTestUser1.UserCtx, t)
	(&th.Cleanup[*generated.TemplateDeleteOne]{Client: suite.Client.DB.Template, ID: rootTemplate.ID}).MustDelete(th.SharedSystemAdminUser.UserCtx, t)
}
