package fgascopes

import (
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestIsServiceScope(t *testing.T) {
	assert.Check(t, is.Len(serviceScopeSet, len(ServiceScopes)))
	assert.Check(t, IsServiceScope("can_view_control"))
	assert.Check(t, IsServiceScope("can_edit_control"))
	assert.Check(t, IsServiceScope("can_delete_api_token"))
	assert.Check(t, !IsServiceScope("control:read"))
	assert.Check(t, !IsServiceScope(""))
}

func TestIsOrganizationRole(t *testing.T) {
	assert.Check(t, IsOrganizationRole("compliance_manager"))
	assert.Check(t, !IsOrganizationRole("not_a_role"))
	assert.Check(t, !IsOrganizationRole(""))
}

func TestFilterOrganizationRoles(t *testing.T) {
	roles := FilterOrganizationRoles([]string{"risk_manager", "admin", "compliance_manager"})

	assert.Check(t, is.Len(roles, 2))
	assert.Check(t, is.Equal(roles[0].ID, "compliance_manager"))
	assert.Check(t, is.Equal(roles[1].ID, "risk_manager"))
	assert.Check(t, roles[0].Name != "")
	assert.Check(t, is.Len(FilterOrganizationRoles(nil), 0))
}

func TestOrganizationRoleNames(t *testing.T) {
	assert.Check(t, is.DeepEqual(OrganizationRoleNames([]string{"compliance_manager", "member"}), []string{"Compliance Manager"}))
	assert.Check(t, is.Len(OrganizationRoleNames(nil), 0))
}
