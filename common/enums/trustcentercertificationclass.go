package enums

import "io"

// TrustCenterCertificationClass is a custom type representing the classes of a FedRAMP certification.
type TrustCenterCertificationClass string

var (
	// TrustCenterCertificationClassA indicates A
	TrustCenterCertificationClassA TrustCenterCertificationClass = "A"
	// TrustCenterCertificationClassB indicates B
	TrustCenterCertificationClassB TrustCenterCertificationClass = "B"
	// TrustCenterCertificationClassC indicates C
	TrustCenterCertificationClassC TrustCenterCertificationClass = "C"
	// TrustCenterCertificationClassD indicates D
	TrustCenterCertificationClassD TrustCenterCertificationClass = "D"
	// TrustCenterCertificationClassInvalid is used when an unknown or unsupported value is provided.
	TrustCenterCertificationClassInvalid TrustCenterCertificationClass = "TRUSTCENTERCERTIFICATIONCLASS_INVALID"
)

var trustCenterCertificationClassValues = []TrustCenterCertificationClass{TrustCenterCertificationClassA, TrustCenterCertificationClassB, TrustCenterCertificationClassC, TrustCenterCertificationClassD}

// Values returns a slice of strings representing all valid TrustCenterCertificationClass values.
func (TrustCenterCertificationClass) Values() []string {
	return stringValues(trustCenterCertificationClassValues)
}

// String returns the string representation of the TrustCenterCertificationClass value.
func (r TrustCenterCertificationClass) String() string { return string(r) }

// ToTrustCenterCertificationClass converts a string to its corresponding TrustCenterCertificationClass enum value.
func ToTrustCenterCertificationClass(r string) *TrustCenterCertificationClass {
	return parse(r, trustCenterCertificationClassValues, &TrustCenterCertificationClassInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface.
func (r TrustCenterCertificationClass) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface.
func (r *TrustCenterCertificationClass) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
