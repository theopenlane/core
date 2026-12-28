package enums

import "io"

// ChangeType is a custom type representing the kinds of change described by a change notice.
type ChangeType string

var (
	// ChangeTypeAdaptive indicates an adaptive change
	ChangeTypeAdaptive ChangeType = "ADAPTIVE"
	// ChangeTypeTransformative indicates a transformative change
	ChangeTypeTransformative ChangeType = "TRANSFORMATIVE"
	// ChangeTypeInvalid is used when an unknown or unsupported value is provided.
	ChangeTypeInvalid ChangeType = "CHANGETYPE_INVALID"
)

var changeTypeValues = []ChangeType{ChangeTypeAdaptive, ChangeTypeTransformative}

// Values returns a slice of strings representing all valid ChangeType values.
func (ChangeType) Values() []string { return stringValues(changeTypeValues) }

// String returns the string representation of the ChangeType value.
func (r ChangeType) String() string { return string(r) }

// ToChangeType converts a string to its corresponding ChangeType enum value.
func ToChangeType(r string) *ChangeType {
	return parse(r, changeTypeValues, &ChangeTypeInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface.
func (r ChangeType) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface.
func (r *ChangeType) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
