package model

import (
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/fgascopes"
)

func TestRelationsForService(t *testing.T) {
	rels, err := RelationsForService()
	assert.NilError(t, err)
	assert.Assert(t, rels != nil)

	// spot check
	assert.Check(t, is.Contains(rels, "can_view_control"))
	assert.Check(t, is.Contains(rels, "can_edit_control"))
	assert.Check(t, is.Contains(rels, "can_view_evidence"))
	assert.Check(t, is.Contains(rels, "can_edit_evidence"))
	assert.Check(t, is.Contains(rels, "can_view_api_token"))
	assert.Check(t, is.Contains(rels, "can_edit_api_token"))
	assert.Check(t, is.Contains(rels, "can_delete_api_token"))
}

func TestGeneratedScopesMatchModel(t *testing.T) {
	rels, err := RelationsForService()
	assert.NilError(t, err)
	assert.Check(t, is.DeepEqual(rels, fgascopes.ServiceScopes), "run task fga:generate")

	roles, err := OrganizationRoles()
	assert.NilError(t, err)

	ids := make([]string, 0, len(roles))
	generated := make([]fgascopes.OrganizationRole, 0, len(roles))

	for _, role := range roles {
		ids = append(ids, role.ID)
		generated = append(generated, fgascopes.OrganizationRole{ID: role.ID, Name: role.Name, Description: role.Description})
	}

	assert.Check(t, is.DeepEqual(ids, fgascopes.OrganizationRoleIDs), "run task fga:generate")
	assert.Check(t, is.DeepEqual(generated, fgascopes.OrganizationRoles), "run task fga:generate")
}

func TestOrganizationRolesExistInModel(t *testing.T) {
	roles, err := OrganizationRoles()
	assert.NilError(t, err)
	assert.Assert(t, len(roles) > 0)

	model, err := GetRolesAuthorizationModel()
	assert.NilError(t, err)

	relations := map[string]struct{}{}

	for _, td := range model.GetTypeDefinitions() {
		if td.GetType() != "organization" || td.Metadata == nil || td.Metadata.Relations == nil {
			continue
		}

		for rel := range *td.Metadata.Relations {
			relations[rel] = struct{}{}
		}
	}

	for _, role := range roles {
		_, ok := relations[role.ID]
		assert.Check(t, ok, "@role %q is annotated on %s, which is not an organization relation", role.Name, role.ID)
	}

	assert.Check(t, is.Contains(relations, "campaign_manager"))
	assert.Check(t, is.Contains(relations, "integration_manager"))
	assert.Check(t, is.Contains(relations, "share_link_manager"))
}
