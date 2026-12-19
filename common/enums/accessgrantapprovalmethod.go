package enums

import "io"

// AccessGrantApprovalMethod is a custom type for how an access grant was approved
type AccessGrantApprovalMethod string

var (
	// AccessGrantApprovalMethodManual indicates a user approved the grant
	AccessGrantApprovalMethodManual AccessGrantApprovalMethod = "MANUAL"
	// AccessGrantApprovalMethodAutomatic indicates the grant was approved by a rule without a user
	AccessGrantApprovalMethodAutomatic AccessGrantApprovalMethod = "AUTOMATIC"
	// AccessGrantApprovalMethodInvalid indicates the access grant approval method is invalid
	AccessGrantApprovalMethodInvalid AccessGrantApprovalMethod = "INVALID"
)

var accessGrantApprovalMethodValues = []AccessGrantApprovalMethod{
	AccessGrantApprovalMethodManual,
	AccessGrantApprovalMethodAutomatic,
}

// Values returns a slice of strings that represents all the possible values of the AccessGrantApprovalMethod enum
func (AccessGrantApprovalMethod) Values() []string {
	return stringValues(accessGrantApprovalMethodValues)
}

// String returns the AccessGrantApprovalMethod as a string
func (r AccessGrantApprovalMethod) String() string { return string(r) }

// ToAccessGrantApprovalMethod returns the AccessGrantApprovalMethod enum based on string input
func ToAccessGrantApprovalMethod(r string) *AccessGrantApprovalMethod {
	return parse(r, accessGrantApprovalMethodValues, nil)
}

// MarshalGQL implement the Marshaler interface for gqlgen
func (r AccessGrantApprovalMethod) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implement the Unmarshaler interface for gqlgen
func (r *AccessGrantApprovalMethod) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
