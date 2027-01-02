package enums

import "io"

// TrustCenterCertificationType is a custom type representing the variants of the FedRAMP program.
type TrustCenterCertificationType string

var (
	// TrustCenterCertificationTypeTwentyX indicates 20x
	TrustCenterCertificationTypeTwentyX TrustCenterCertificationType = "TWENTY_X"
	// TrustCenterCertificationTypeRev5 indicates Rev5
	TrustCenterCertificationTypeRev5 TrustCenterCertificationType = "REV5"
	// TrustCenterCertificationTypeInvalid is used when an unknown or unsupported value is provided.
	TrustCenterCertificationTypeInvalid TrustCenterCertificationType = "TRUSTCENTERCERTIFICATIONTYPE_INVALID"
)

var trustCenterCertificationTypeValues = []TrustCenterCertificationType{TrustCenterCertificationTypeTwentyX, TrustCenterCertificationTypeRev5}

// Values returns a slice of strings representing all valid TrustCenterCertificationType values.
func (TrustCenterCertificationType) Values() []string {
	return stringValues(trustCenterCertificationTypeValues)
}

// String returns the string representation of the TrustCenterCertificationType value.
func (r TrustCenterCertificationType) String() string { return string(r) }

// ToTrustCenterCertificationType converts a string to its corresponding TrustCenterCertificationType enum value.
func ToTrustCenterCertificationType(r string) *TrustCenterCertificationType {
	return parse(r, trustCenterCertificationTypeValues, &TrustCenterCertificationTypeInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface.
func (r TrustCenterCertificationType) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface.
func (r *TrustCenterCertificationType) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
