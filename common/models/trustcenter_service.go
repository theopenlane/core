package models

import (
	"io"
	"time"
)

// TrustCenterContact is a point of contact shown on a trust center
type TrustCenterContact struct {
	// Type is what the contact is for, shown as a label
	Type string `json:"type"`
	// Name is the person or team to contact
	Name string `json:"name,omitempty"`
	// Email is the address to reach the contact at
	Email string `json:"email,omitempty"`
}

// TrustCenterServiceOverview describes the service offering a trust center represents
type TrustCenterServiceOverview struct {
	// Name is the name the offering is marketed under
	Name string `json:"name,omitempty"`
	// Acronym is the short form of the offering name
	Acronym string `json:"acronym,omitempty"`
	// Description is a summary of the offering
	Description string `json:"description,omitempty"`
	// SecurityCategory is the security category of the offering
	SecurityCategory string `json:"securityCategory,omitempty"`
	// FedRAMPPackageID is the identifier FedRAMP assigned the offering
	FedRAMPPackageID string `json:"fedrampPackageId,omitempty"`
	// UEINumber is the unique entity identifier assigned to the provider
	UEINumber string `json:"ueiNumber,omitempty"`
	// AssessorName is the name of the independent assessor
	AssessorName string `json:"assessorName,omitempty"`
	// AssessorID is the identifier FedRAMP assigned the independent assessor
	AssessorID string `json:"assessorId,omitempty"`
	// AdvisorName is the name of the advisory firm engaged for the offering
	AdvisorName string `json:"advisorName,omitempty"`
	// NextOngoingCertificationDate is the date of the next ongoing certification report
	NextOngoingCertificationDate *DateTime `json:"nextOngoingCertificationDate,omitempty"`
	// LastUpdated is when the overview was last edited
	LastUpdated *time.Time `json:"lastUpdated,omitempty"`
}

// TrustCenterService is a named service within the offering a trust center represents
type TrustCenterService struct {
	// Name is the name the service is marketed under
	Name string `json:"name"`
	// Description is a summary of the service
	Description string `json:"description,omitempty"`
	// SecurityCategory is the security category of the service
	SecurityCategory string `json:"securityCategory,omitempty"`
	// DateAvailable is when the service became available
	DateAvailable *DateTime `json:"dateAvailable,omitempty"`
	// InScope indicates whether the service is inside the assessed scope, unset shows neither label
	InScope *bool `json:"inScope,omitempty"`
	// Certified indicates whether the service is covered by a certification, unset shows neither label
	Certified *bool `json:"certified,omitempty"`
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (t TrustCenterContact) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, t)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (t *TrustCenterContact) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, t)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (t TrustCenterServiceOverview) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, t)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (t *TrustCenterServiceOverview) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, t)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (t TrustCenterService) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, t)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (t *TrustCenterService) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, t)
}
