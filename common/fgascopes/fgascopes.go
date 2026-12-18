// Package fgascopes holds the FGA model's service scopes and the helpers that normalize them,
// for modules that depend on common and can't import core
package fgascopes

import (
	"maps"
	"slices"
	"strings"
)

const (
	// CanView allows read-only access to an object
	CanView = "can_view"
	// CanEdit allows read and write access to an object
	CanEdit = "can_edit"
	// CanDelete allows deletion of an object
	CanDelete = "can_delete"
	// CanCreate allows creating an object in the organization
	CanCreate = "can_create"

	// scopePartsCount is the expected number of parts when splitting a scope like "control:write"
	scopePartsCount = 2
)

// OrganizationRole is an organization role annotated in the FGA roles model
type OrganizationRole struct {
	// ID is the organization relation that grants the role, such as compliance_manager
	ID string
	// Name is the role's display name
	Name string
	// Description says what the role allows
	Description string
}

// aliasToRelation maps the read, write, and delete verbs to their relations
var aliasToRelation = map[string]string{
	"read":   CanView,
	"write":  CanEdit,
	"delete": CanDelete,
}

// ScopeRelation returns the relation for a base relation on an object, such as can_edit_control
func ScopeRelation(relation, object string) string {
	return relation + "_" + object
}

// NormalizeScope returns the relation name for a provided scope, handling common aliases
// Accepts object:verb (e.g., control:write) and simple verbs (read/write/delete)
func NormalizeScope(scope string) string {
	normalized := strings.ToLower(strings.TrimSpace(scope))
	if normalized == "" {
		return ""
	}

	if parts := strings.SplitN(normalized, ":", scopePartsCount); len(parts) == scopePartsCount && parts[1] != "" {
		return ScopeRelation(relationForVerb(parts[1]), parts[0])
	}

	return relationForVerb(normalized)
}

// ScopeAliases returns a copy of the read, write, and delete aliases and the relations they map to
func ScopeAliases() map[string]string {
	return maps.Clone(aliasToRelation)
}

// ParseScopeRelation returns the base relation and object of a read, write, or delete scope,
// such as can_edit and control for control:write
func ParseScopeRelation(scope string) (relation, object string, ok bool) {
	normalized := NormalizeScope(scope)

	for _, rel := range aliasToRelation {
		if obj, found := strings.CutPrefix(normalized, rel+"_"); found && obj != "" {
			return rel, obj, true
		}
	}

	return "", "", false
}

// ScopeOptions groups the read, write, and delete verbs a service subject can be granted by object
func ScopeOptions() map[string][]string {
	relToVerb := make(map[string]string, len(aliasToRelation))
	for verb, rel := range aliasToRelation {
		relToVerb[rel] = verb
	}

	opts := make(map[string][]string)

	for _, scope := range ServiceScopes {
		relation, object, ok := ParseScopeRelation(scope)
		if !ok {
			continue
		}

		opts[object] = append(opts[object], relToVerb[relation])
	}

	for object := range opts {
		slices.Sort(opts[object])
	}

	return opts
}

// ScopeList returns every object:verb scope a service subject can be granted, sorted
func ScopeList() []string {
	var scopes []string

	for object, verbs := range ScopeOptions() {
		for _, verb := range verbs {
			scopes = append(scopes, object+":"+verb)
		}
	}

	slices.Sort(scopes)

	return scopes
}

// CreateOptions returns the objects with a can_create relation, sorted
func CreateOptions() []string {
	var objects []string

	for _, scope := range ServiceScopes {
		if object, ok := strings.CutPrefix(scope, CanCreate+"_"); ok && object != "" {
			objects = append(objects, object)
		}
	}

	slices.Sort(objects)

	return objects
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

// relationForVerb returns the relation a verb alias maps to, or the verb unchanged
func relationForVerb(verb string) string {
	if rel, ok := aliasToRelation[verb]; ok {
		return rel
	}

	return verb
}
