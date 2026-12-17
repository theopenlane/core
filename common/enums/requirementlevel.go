package enums

import "io"

// RequirementLevel is the RFC 2119 keyword of a requirement
type RequirementLevel string

var (
	// RequirementLevelMust is used when the requirement is mandatory
	RequirementLevelMust RequirementLevel = "MUST"
	// RequirementLevelMustNot is used when the requirement is a prohibition
	RequirementLevelMustNot RequirementLevel = "MUST_NOT"
	// RequirementLevelShould is used when the requirement is recommended
	RequirementLevelShould RequirementLevel = "SHOULD"
	// RequirementLevelShouldNot is used when the requirement recommends against something
	RequirementLevelShouldNot RequirementLevel = "SHOULD_NOT"
	// RequirementLevelMay is used when the requirement is optional
	RequirementLevelMay RequirementLevel = "MAY"
	// RequirementLevelInvalid is used when the requirement level is invalid
	RequirementLevelInvalid RequirementLevel = "INVALID"
)

var requirementLevelValues = []RequirementLevel{
	RequirementLevelMust,
	RequirementLevelMustNot,
	RequirementLevelShould,
	RequirementLevelShouldNot,
	RequirementLevelMay,
}

// Values returns all RequirementLevel values
func (RequirementLevel) Values() []string { return stringValues(requirementLevelValues) }

// String returns the RequirementLevel as a string
func (r RequirementLevel) String() string { return string(r) }

// ToRequirementLevel returns the requirement level enum based on string input
func ToRequirementLevel(r string) *RequirementLevel {
	return parse(r, requirementLevelValues, &RequirementLevelInvalid)
}

// MarshalGQL implement the Marshaler interface for gqlgen
func (r RequirementLevel) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implement the Unmarshaler interface for gqlgen
func (r *RequirementLevel) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
