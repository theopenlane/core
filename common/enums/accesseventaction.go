package enums

import "io"

// AccessEventAction is the action taken on served content
type AccessEventAction string

var (
	// AccessEventActionList indicates content was listed
	AccessEventActionList AccessEventAction = "LIST"
	// AccessEventActionView indicates content was viewed
	AccessEventActionView AccessEventAction = "VIEW"
	// AccessEventActionDownload indicates a file was downloaded
	AccessEventActionDownload AccessEventAction = "DOWNLOAD"
	// AccessEventActionInvalid indicates the action is invalid
	AccessEventActionInvalid AccessEventAction = "INVALID"
)

var accessEventActionValues = []AccessEventAction{
	AccessEventActionList,
	AccessEventActionView,
	AccessEventActionDownload,
}

// Values returns all AccessEventAction values
func (AccessEventAction) Values() []string {
	return stringValues(accessEventActionValues)
}

// String returns the action as a string
func (r AccessEventAction) String() string { return string(r) }

// ToAccessEventAction returns the action enum based on string input
func ToAccessEventAction(r string) *AccessEventAction {
	return parse(r, accessEventActionValues, &AccessEventActionInvalid)
}

// MarshalGQL implement the Marshaler interface for gqlgen
func (r AccessEventAction) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implement the Unmarshaler interface for gqlgen
func (r *AccessEventAction) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
