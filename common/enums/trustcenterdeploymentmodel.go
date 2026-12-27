package enums

import "io"

// TrustCenterDeploymentModel is a custom type representing the places a service offering runs.
type TrustCenterDeploymentModel string

var (
	// TrustCenterDeploymentModelPublicCloud indicates Public Cloud
	TrustCenterDeploymentModelPublicCloud TrustCenterDeploymentModel = "PUBLIC_CLOUD"
	// TrustCenterDeploymentModelGovernmentOnlyCloud indicates Government-Only Cloud
	TrustCenterDeploymentModelGovernmentOnlyCloud TrustCenterDeploymentModel = "GOVERNMENT_ONLY_CLOUD"
	// TrustCenterDeploymentModelHybridCloud indicates Hybrid Cloud
	TrustCenterDeploymentModelHybridCloud TrustCenterDeploymentModel = "HYBRID_CLOUD"
	// TrustCenterDeploymentModelCommunityCloud indicates Community Cloud
	TrustCenterDeploymentModelCommunityCloud TrustCenterDeploymentModel = "COMMUNITY_CLOUD"
	// TrustCenterDeploymentModelGovernmentCommunityCloud indicates Government Community Cloud
	TrustCenterDeploymentModelGovernmentCommunityCloud TrustCenterDeploymentModel = "GOVERNMENT_COMMUNITY_CLOUD"
	// TrustCenterDeploymentModelInvalid is used when an unknown or unsupported value is provided.
	TrustCenterDeploymentModelInvalid TrustCenterDeploymentModel = "TRUSTCENTERDEPLOYMENTMODEL_INVALID"
)

var trustCenterDeploymentModelValues = []TrustCenterDeploymentModel{TrustCenterDeploymentModelPublicCloud, TrustCenterDeploymentModelGovernmentOnlyCloud, TrustCenterDeploymentModelHybridCloud, TrustCenterDeploymentModelCommunityCloud, TrustCenterDeploymentModelGovernmentCommunityCloud}

// Values returns a slice of strings representing all valid TrustCenterDeploymentModel values.
func (TrustCenterDeploymentModel) Values() []string {
	return stringValues(trustCenterDeploymentModelValues)
}

// String returns the string representation of the TrustCenterDeploymentModel value.
func (r TrustCenterDeploymentModel) String() string { return string(r) }

// ToTrustCenterDeploymentModel converts a string to its corresponding TrustCenterDeploymentModel enum value.
func ToTrustCenterDeploymentModel(r string) *TrustCenterDeploymentModel {
	return parse(r, trustCenterDeploymentModelValues, &TrustCenterDeploymentModelInvalid)
}

// MarshalGQL implements the gqlgen Marshaler interface.
func (r TrustCenterDeploymentModel) MarshalGQL(w io.Writer) { marshalGQL(r, w) }

// UnmarshalGQL implements the gqlgen Unmarshaler interface.
func (r *TrustCenterDeploymentModel) UnmarshalGQL(v any) error { return unmarshalGQL(r, v) }
