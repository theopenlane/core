package enums

import "io"

// TrustCenterServiceModel is a custom type representing the ways a service offering is delivered.
type TrustCenterServiceModel string

var (
	// TrustCenterServiceModelSaaS indicates SaaS
	TrustCenterServiceModelSaaS TrustCenterServiceModel = "SAAS"
	// TrustCenterServiceModelPaaS indicates PaaS
	TrustCenterServiceModelPaaS TrustCenterServiceModel = "PAAS"
	// TrustCenterServiceModelIaaS indicates IaaS
	TrustCenterServiceModelIaaS TrustCenterServiceModel = "IAAS"
	// TrustCenterServiceModelInvalid is used when an unknown or unsupported value is provided.
	TrustCenterServiceModelInvalid TrustCenterServiceModel = "TRUSTCENTERSERVICEMODEL_INVALID"
)

var trustCenterServiceModelValues = []TrustCenterServiceModel{TrustCenterServiceModelSaaS, TrustCenterServiceModelPaaS, TrustCenterServiceModelIaaS}

// Values returns a slice of strings representing all valid TrustCenterServiceModel values.
func (TrustCenterServiceModel) Values() []string { return stringValues(trustCenterServiceModelValues) }

// String returns the string representation of the TrustCenterServiceModel value.
func (r TrustCenterServiceModel) String() string { return string(r) }

// ToTrustCenterServiceModel converts a string to its corresponding TrustCenterServiceModel enum value.
func ToTrustCenterServiceModel(r string) *TrustCenterServiceModel {
	return parse(r, trustCenterServiceModelValues, &TrustCenterServiceModelInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface.
func (r TrustCenterServiceModel) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface.
func (r *TrustCenterServiceModel) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
