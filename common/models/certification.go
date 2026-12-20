package models

import "io"

// CertificationPackageOverview is the published overview of a certified service offering, its fields mirror the
// FedRAMP Certification Package Overview JSON schema so the stored value is the exported document
type CertificationPackageOverview struct {
	// ServiceIdentification identifies the provider and the offering
	ServiceIdentification CertificationServiceIdentification `json:"serviceIdentification"`
	// ServiceProperties describes how the offering is delivered and where its information is published
	ServiceProperties CertificationServiceProperties `json:"serviceProperties"`
	// ContactInformation are the points of contact for the offering
	ContactInformation []CertificationContact `json:"contactInformation"`
	// Assessor is the independent assessor of the offering
	Assessor *CertificationAssessor `json:"assessor,omitempty"`
	// Advisors are the advisory firms engaged for the offering
	Advisors []CertificationAdvisor `json:"advisors,omitempty"`
	// CertifiedServices are the services of the offering covered by the certification
	CertifiedServices []CertifiedService `json:"certifiedServices,omitempty"`
	// ThirdPartyInformationResources are the third party services the offering relies on
	ThirdPartyInformationResources *CertificationThirdPartyResources `json:"thirdPartyInformationResources,omitempty"`
}

// CertificationServiceIdentification identifies the provider and the offering
type CertificationServiceIdentification struct {
	// FedRAMPPackageID is the identifier the program assigned the provider
	FedRAMPPackageID string `json:"fedRampPackageId"`
	// UEINumber is the unique entity identifier assigned to the provider
	UEINumber string `json:"ueiNumber,omitempty"`
	// ProviderName is the name of the provider
	ProviderName string `json:"providerName"`
	// ServiceName is the name of the offering
	ServiceName string `json:"serviceName"`
	// ServiceAcronym is the short form of the offering name
	ServiceAcronym string `json:"serviceAcronym"`
	// ServiceDescription is a summary of the offering
	ServiceDescription string `json:"serviceDescription"`
	// CertificationType is the variant of the program
	CertificationType string `json:"certificationType"`
	// CertificationPath is the route taken through the program
	CertificationPath string `json:"certificationPath,omitempty"`
	// CertificationClass is the class of the certification
	CertificationClass string `json:"certificationClass,omitempty"`
	// Website is the page of the offering
	Website string `json:"website"`
	// Logo is a link to the logo of the provider
	Logo string `json:"logo"`
}

// CertificationServiceProperties describes how the offering is delivered and where its information is published
type CertificationServiceProperties struct {
	// ServiceType are the service models of the offering
	ServiceType []string `json:"serviceType"`
	// DeploymentModel is where the offering runs
	DeploymentModel string `json:"deploymentModel"`
	// BusinessCategory are the business categories the offering falls in
	BusinessCategory []string `json:"businessCategory,omitempty"`
	// TrustCenter is where the certification data of the offering is published
	TrustCenter *CertificationRepository `json:"trustCenter,omitempty"`
	// SecureConfigurationGuidance is where the secure configuration guidance of the offering is published
	SecureConfigurationGuidance *CertificationRepository `json:"secureConfigurationGuidance,omitempty"`
	// AdditionalRepositories are other places information about the offering is published
	AdditionalRepositories []CertificationRepository `json:"additionalRepositories,omitempty"`
	// NextOngoingCertificationReportDate is the date of the next recurring report, as YYYY-MM-DD
	NextOngoingCertificationReportDate string `json:"nextOngoingCertificationReportDate,omitempty"`
}

// CertificationRepository is a place information about the offering is published
type CertificationRepository struct {
	// RepositoryType are the kinds of information the repository holds
	RepositoryType []string `json:"repositoryType"`
	// URL is the address of the repository
	URL string `json:"url"`
	// RepositoryDescription is a summary of what the repository holds
	RepositoryDescription string `json:"repositoryDescription"`
	// AuthenticationRequired indicates sign-in is required
	AuthenticationRequired bool `json:"authenticationRequired"`
	// AccessRequestInstructions explain how to get access
	AccessRequestInstructions string `json:"accessRequestInstructions,omitempty"`
}

// CertificationContact is a point of contact for the offering
type CertificationContact struct {
	// ContactType is what the contact is for
	ContactType string `json:"contactType"`
	// ContactName is the person or team to contact
	ContactName string `json:"contactName,omitempty"`
	// ContactEmail is the address to reach the contact at
	ContactEmail string `json:"contactEmail,omitempty"`
	// ContactPhone is the phone number to reach the contact at
	ContactPhone string `json:"contactPhone,omitempty"`
}

// CertificationAssessor is the independent assessor of the offering
type CertificationAssessor struct {
	// Name is the name of the assessor
	Name string `json:"name"`
	// AssessorID is the identifier the program assigned the assessor
	AssessorID string `json:"assessorID"`
}

// CertificationAdvisor is an advisory firm engaged for the offering
type CertificationAdvisor struct {
	// Name is the name of the advisor
	Name string `json:"name"`
}

// CertifiedService is a service of the offering covered by the certification
type CertifiedService struct {
	// ServiceName is the name of the service
	ServiceName string `json:"serviceName"`
	// ServiceDescription is a summary of the service
	ServiceDescription string `json:"serviceDescription"`
	// DateAvailable is when the service became available, as YYYY-MM-DD
	DateAvailable string `json:"dateAvailable,omitempty"`
}

// CertificationThirdPartyResources are the third party services the offering relies on
type CertificationThirdPartyResources struct {
	// Certified are the services that hold their own certification
	Certified []CertifiedThirdPartyResource `json:"certified,omitempty"`
	// NonCertified are the services without a certification
	NonCertified []NonCertifiedThirdPartyResource `json:"nonCertified,omitempty"`
}

// CertifiedThirdPartyResource is a third party service that holds its own certification
type CertifiedThirdPartyResource struct {
	// FedRAMPCertifiedThirdPartyInformationResource is the identifier the program assigned the service
	FedRAMPCertifiedThirdPartyInformationResource string `json:"fedRampCertifiedThirdPartyInformationResource"`
	// UseCase is what the service is used for
	UseCase string `json:"useCase"`
}

// NonCertifiedThirdPartyResource is a third party service without a certification
type NonCertifiedThirdPartyResource struct {
	// Name is the name of the service
	Name string `json:"name"`
	// Provider is the providing company
	Provider string `json:"provider"`
	// Website is the page of the service
	Website string `json:"website,omitempty"`
	// UseCase is what the service is used for
	UseCase string `json:"useCase"`
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (c CertificationPackageOverview) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, c)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (c *CertificationPackageOverview) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, c)
}
