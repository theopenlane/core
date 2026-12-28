package enums

import "io"

// ControlStatementType is a custom type representing what a control implementation statement describes.
type ControlStatementType string

var (
	// ControlStatementTypeImplementation indicates how the control is implemented
	ControlStatementTypeImplementation ControlStatementType = "IMPLEMENTATION"
	// ControlStatementTypeValidation indicates how the implementation is validated
	ControlStatementTypeValidation ControlStatementType = "VALIDATION"
	// ControlStatementTypeAssessment indicates how the implementation was assessed
	ControlStatementTypeAssessment ControlStatementType = "ASSESSMENT"
	// ControlStatementTypeInvalid is used when an unknown or unsupported value is provided.
	ControlStatementTypeInvalid ControlStatementType = "CONTROLSTATEMENTTYPE_INVALID"
)

var controlStatementTypeValues = []ControlStatementType{ControlStatementTypeImplementation, ControlStatementTypeValidation, ControlStatementTypeAssessment}

// Values returns a slice of strings representing all valid ControlStatementType values.
func (ControlStatementType) Values() []string { return stringValues(controlStatementTypeValues) }

// String returns the string representation of the ControlStatementType value.
func (r ControlStatementType) String() string { return string(r) }

// ToControlStatementType converts a string to its corresponding ControlStatementType enum value.
func ToControlStatementType(r string) *ControlStatementType {
	return parse(r, controlStatementTypeValues, &ControlStatementTypeInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface.
func (r ControlStatementType) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface.
func (r *ControlStatementType) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
