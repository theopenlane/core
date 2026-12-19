package enums

import "io"

// AccessGrantStatus is a custom type for the status of an access grant
type AccessGrantStatus string

var (
	// AccessGrantStatusPending indicates the grant is waiting on approval or on a required agreement and gives no access
	AccessGrantStatusPending AccessGrantStatus = "PENDING"
	// AccessGrantStatusActive indicates the grant is approved, any required agreement is signed, and it gives access
	AccessGrantStatusActive AccessGrantStatus = "ACTIVE"
	// AccessGrantStatusRevoked indicates the grant was revoked and gives no access
	AccessGrantStatusRevoked AccessGrantStatus = "REVOKED"
	// AccessGrantStatusInvalid indicates the access grant status is invalid
	AccessGrantStatusInvalid AccessGrantStatus = "INVALID"
)

var accessGrantStatusValues = []AccessGrantStatus{
	AccessGrantStatusPending,
	AccessGrantStatusActive,
	AccessGrantStatusRevoked,
}

// Values returns a slice of strings that represents all the possible values of the AccessGrantStatus enum
func (AccessGrantStatus) Values() []string {
	return stringValues(accessGrantStatusValues)
}

// String returns the AccessGrantStatus as a string
func (r AccessGrantStatus) String() string { return string(r) }

// ToAccessGrantStatus returns the AccessGrantStatus enum based on string input
func ToAccessGrantStatus(r string) *AccessGrantStatus {
	return parse(r, accessGrantStatusValues, nil)
}

// MarshalGQL implement the Marshaler interface for gqlgen
func (r AccessGrantStatus) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implement the Unmarshaler interface for gqlgen
func (r *AccessGrantStatus) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
