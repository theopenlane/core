package enums

import "io"

// AccessGrantScope is a custom type for the objects an access grant covers
type AccessGrantScope string

var (
	// AccessGrantScopeAll indicates the grant covers every object that is included in full access grants
	AccessGrantScopeAll AccessGrantScope = "ALL"
	// AccessGrantScopeSelected indicates the grant covers only the objects linked to it
	AccessGrantScopeSelected AccessGrantScope = "SELECTED"
	// AccessGrantScopeInvalid indicates the access grant scope is invalid
	AccessGrantScopeInvalid AccessGrantScope = "INVALID"
)

var accessGrantScopeValues = []AccessGrantScope{
	AccessGrantScopeAll,
	AccessGrantScopeSelected,
}

// Values returns a slice of strings that represents all the possible values of the AccessGrantScope enum
func (AccessGrantScope) Values() []string {
	return stringValues(accessGrantScopeValues)
}

// String returns the AccessGrantScope as a string
func (r AccessGrantScope) String() string { return string(r) }

// ToAccessGrantScope returns the AccessGrantScope enum based on string input
func ToAccessGrantScope(r string) *AccessGrantScope {
	return parse(r, accessGrantScopeValues, nil)
}

// MarshalGQL implement the Marshaler interface for gqlgen
func (r AccessGrantScope) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implement the Unmarshaler interface for gqlgen
func (r *AccessGrantScope) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
