package enums

import "io"

// TrustCenterCertificationPath is a custom type representing the routes through the FedRAMP program.
type TrustCenterCertificationPath string

var (
	// TrustCenterCertificationPathProgram indicates Program
	TrustCenterCertificationPathProgram TrustCenterCertificationPath = "PROGRAM"
	// TrustCenterCertificationPathAgency indicates Agency
	TrustCenterCertificationPathAgency TrustCenterCertificationPath = "AGENCY"
	// TrustCenterCertificationPathInvalid is used when an unknown or unsupported value is provided.
	TrustCenterCertificationPathInvalid TrustCenterCertificationPath = "TRUSTCENTERCERTIFICATIONPATH_INVALID"
)

var trustCenterCertificationPathValues = []TrustCenterCertificationPath{TrustCenterCertificationPathProgram, TrustCenterCertificationPathAgency}

// Values returns a slice of strings representing all valid TrustCenterCertificationPath values.
func (TrustCenterCertificationPath) Values() []string {
	return stringValues(trustCenterCertificationPathValues)
}

// String returns the string representation of the TrustCenterCertificationPath value.
func (r TrustCenterCertificationPath) String() string { return string(r) }

// ToTrustCenterCertificationPath converts a string to its corresponding TrustCenterCertificationPath enum value.
func ToTrustCenterCertificationPath(r string) *TrustCenterCertificationPath {
	return parse(r, trustCenterCertificationPathValues, &TrustCenterCertificationPathInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface.
func (r TrustCenterCertificationPath) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface.
func (r *TrustCenterCertificationPath) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
