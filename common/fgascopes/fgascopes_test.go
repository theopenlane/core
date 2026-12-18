package fgascopes

import (
	"slices"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestNormalizeScope(t *testing.T) {
	tests := []struct {
		scope string
		want  string
	}{
		{scope: "read", want: CanView},
		{scope: "write", want: CanEdit},
		{scope: "delete", want: CanDelete},
		{scope: "control:write", want: "can_edit_control"},
		{scope: "evidence:read", want: "can_view_evidence"},
		{scope: "api_token:read", want: "can_view_api_token"},
		{scope: "api_token:write", want: "can_edit_api_token"},
		{scope: " Risk:Delete ", want: "can_delete_risk"},
		{scope: "can_view_control", want: "can_view_control"},
		{scope: "control:", want: "control:"},
		{scope: "", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.scope, func(t *testing.T) {
			assert.Check(t, is.Equal(NormalizeScope(tc.scope), tc.want))
		})
	}
}

func TestIsServiceScope(t *testing.T) {
	assert.Check(t, is.Len(serviceScopeSet, len(ServiceScopes)))
	assert.Check(t, IsServiceScope("can_view_control"))
	assert.Check(t, IsServiceScope("can_edit_control"))
	assert.Check(t, IsServiceScope(NormalizeScope("api_token:delete")))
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

func TestScopeAliasesIsACopy(t *testing.T) {
	aliases := ScopeAliases()
	aliases["read"] = "changed"

	assert.Check(t, is.Equal(NormalizeScope("read"), CanView))
}

func TestScopeRelation(t *testing.T) {
	tests := []struct {
		relation string
		object   string
		want     string
	}{
		{relation: CanView, object: "control", want: "can_view_control"},
		{relation: CanEdit, object: "vendor_risk_score", want: "can_edit_vendor_risk_score"},
		{relation: CanDelete, object: "api_token", want: "can_delete_api_token"},
	}

	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			assert.Check(t, is.Equal(ScopeRelation(tc.relation, tc.object), tc.want))
		})
	}
}

func TestParseScopeRelation(t *testing.T) {
	tests := []struct {
		scope        string
		wantRelation string
		wantObject   string
		wantOK       bool
	}{
		{scope: "control:read", wantRelation: CanView, wantObject: "control", wantOK: true},
		{scope: "vendor_risk_score:write", wantRelation: CanEdit, wantObject: "vendor_risk_score", wantOK: true},
		{scope: "Risk:Delete", wantRelation: CanDelete, wantObject: "risk", wantOK: true},
		{scope: "control:admin"},
		{scope: "read"},
		{scope: ""},
	}

	for _, tc := range tests {
		t.Run(tc.scope, func(t *testing.T) {
			relation, object, ok := ParseScopeRelation(tc.scope)
			assert.Check(t, is.Equal(ok, tc.wantOK))
			assert.Check(t, is.Equal(relation, tc.wantRelation))
			assert.Check(t, is.Equal(object, tc.wantObject))
		})
	}
}

func TestScopeOptions(t *testing.T) {
	opts := ScopeOptions()

	assert.Check(t, is.Contains(opts["organization"], "read"))
	assert.Check(t, is.Contains(opts["organization"], "write"))
	assert.Check(t, is.Contains(opts["control"], "read"))
	assert.Check(t, is.Contains(opts["control"], "write"))
	assert.Check(t, slices.IsSorted(opts["control"]))

	_, empty := opts[""]
	assert.Check(t, !empty)
}

func TestScopeList(t *testing.T) {
	scopes := ScopeList()

	assert.Check(t, is.Contains(scopes, "control:read"))
	assert.Check(t, is.Contains(scopes, "control:write"))
	assert.Check(t, is.Contains(scopes, "api_token:delete"))
	assert.Check(t, !slices.Contains(scopes, "control:create"))
	assert.Check(t, slices.IsSorted(scopes))
}

func TestCreateOptions(t *testing.T) {
	objects := CreateOptions()

	assert.Check(t, is.Contains(objects, "control"))
	assert.Check(t, is.Contains(objects, "risk"))
	assert.Check(t, slices.IsSorted(objects))
}
