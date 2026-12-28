package enums

import "io"

// TrustCenterUpdateType is a custom type representing the kinds of update posted to a trust center.
type TrustCenterUpdateType string

var (
	// TrustCenterUpdateTypeGeneral indicates a general update
	TrustCenterUpdateTypeGeneral TrustCenterUpdateType = "GENERAL"
	// TrustCenterUpdateTypeComplianceProgress indicates progress toward a compliance milestone
	TrustCenterUpdateTypeComplianceProgress TrustCenterUpdateType = "COMPLIANCE_PROGRESS"
	// TrustCenterUpdateTypeSecurity indicates a security update
	TrustCenterUpdateTypeSecurity TrustCenterUpdateType = "SECURITY"
	// TrustCenterUpdateTypeChange indicates a change to the service
	TrustCenterUpdateTypeChange TrustCenterUpdateType = "CHANGE"
	// TrustCenterUpdateTypeSubprocessor indicates a subprocessor update
	TrustCenterUpdateTypeSubprocessor TrustCenterUpdateType = "SUBPROCESSOR"
	// TrustCenterUpdateTypePlannedChange indicates a planned change to the service
	TrustCenterUpdateTypePlannedChange TrustCenterUpdateType = "PLANNED_CHANGE"
	// TrustCenterUpdateTypeRecommendation indicates a recommendation to customers
	TrustCenterUpdateTypeRecommendation TrustCenterUpdateType = "RECOMMENDATION"
	// TrustCenterUpdateTypeInvalid is used when an unknown or unsupported value is provided.
	TrustCenterUpdateTypeInvalid TrustCenterUpdateType = "TRUSTCENTERUPDATETYPE_INVALID"
)

var trustCenterUpdateTypeValues = []TrustCenterUpdateType{TrustCenterUpdateTypeGeneral, TrustCenterUpdateTypeComplianceProgress, TrustCenterUpdateTypeSecurity, TrustCenterUpdateTypeChange, TrustCenterUpdateTypeSubprocessor, TrustCenterUpdateTypePlannedChange, TrustCenterUpdateTypeRecommendation}

// Values returns a slice of strings representing all valid TrustCenterUpdateType values.
func (TrustCenterUpdateType) Values() []string { return stringValues(trustCenterUpdateTypeValues) }

// String returns the string representation of the TrustCenterUpdateType value.
func (r TrustCenterUpdateType) String() string { return string(r) }

// ToTrustCenterUpdateType converts a string to its corresponding TrustCenterUpdateType enum value.
func ToTrustCenterUpdateType(r string) *TrustCenterUpdateType {
	return parse(r, trustCenterUpdateTypeValues, &TrustCenterUpdateTypeInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface.
func (r TrustCenterUpdateType) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface.
func (r *TrustCenterUpdateType) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
