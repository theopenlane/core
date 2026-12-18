package enums

import "io"

// AccessSetting is a custom type for which access grants may cover an object
type AccessSetting string

var (
	// AccessSettingAllGrants indicates the object is included in full access grants and may also be granted individually
	AccessSettingAllGrants AccessSetting = "ALL_GRANTS"
	// AccessSettingIndividualOnly indicates the object is left out of full access grants and may only be granted individually
	AccessSettingIndividualOnly AccessSetting = "INDIVIDUAL_ONLY"
	// AccessSettingFullOnly indicates the object is included in full access grants and may not be granted individually
	AccessSettingFullOnly AccessSetting = "FULL_ONLY"
	// AccessSettingInvalid indicates the access setting is invalid
	AccessSettingInvalid AccessSetting = "INVALID"
)

var accessSettingValues = []AccessSetting{
	AccessSettingAllGrants,
	AccessSettingIndividualOnly,
	AccessSettingFullOnly,
}

// Values returns a slice of strings that represents all the possible values of the AccessSetting enum
func (AccessSetting) Values() []string {
	return stringValues(accessSettingValues)
}

// String returns the AccessSetting as a string
func (r AccessSetting) String() string { return string(r) }

// ToAccessSetting returns the AccessSetting enum based on string input
func ToAccessSetting(r string) *AccessSetting {
	return parse(r, accessSettingValues, nil)
}

// MarshalGQL implement the Marshaler interface for gqlgen
func (r AccessSetting) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implement the Unmarshaler interface for gqlgen
func (r *AccessSetting) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
