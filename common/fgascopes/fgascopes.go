// Package fgascopes holds the FGA model's service scopes and organization roles,
// for modules that depend on common and can't import core
package fgascopes

import (
	"slices"
)

// OrganizationRole is an organization role annotated in the FGA roles model
type OrganizationRole struct {
	// ID is the organization relation that grants the role, such as compliance_manager
	ID string `json:"id" description:"The role relation ID" example:"policy_manager"`
	// Name is the role's display name
	Name string `json:"name" description:"The display name for the role" example:"Policy Manager"`
	// Description says what the role allows
	Description string `json:"description" description:"The role description" example:"Manage all policies and procedures"`
}

// serviceScopeSet holds ServiceScopes for IsServiceScope
var serviceScopeSet = newScopeSet(ServiceScopes)

// IsServiceScope reports whether relation is a service scope in the FGA model, such as can_edit_control
func IsServiceScope(relation string) bool {
	_, ok := serviceScopeSet[relation]

	return ok
}

// newScopeSet returns scopes as a set
func newScopeSet(scopes []string) map[string]struct{} {
	set := make(map[string]struct{}, len(scopes))
	for _, scope := range scopes {
		set[scope] = struct{}{}
	}

	return set
}

// FilterOrganizationRoles returns the organization roles among assigned, in OrganizationRoles order
func FilterOrganizationRoles(assigned []string) []OrganizationRole {
	filtered := make([]OrganizationRole, 0, len(assigned))
	for _, role := range OrganizationRoles {
		if slices.Contains(assigned, role.ID) {
			filtered = append(filtered, role)
		}
	}

	return filtered
}

// OrganizationRoleNames returns the display names of the organization roles among assigned
func OrganizationRoleNames(assigned []string) []string {
	roles := FilterOrganizationRoles(assigned)

	names := make([]string, 0, len(roles))
	for _, role := range roles {
		names = append(names, role.Name)
	}

	return names
}

// IsOrganizationRole reports whether roleID is an organization role in the FGA model
func IsOrganizationRole(roleID string) bool {
	return slices.Contains(OrganizationRoleIDs, roleID)
}
