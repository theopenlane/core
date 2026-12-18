package models

import "io"

// EnrichmentCompany is what is known about the company
type EnrichmentCompany struct {
	// Name is the name the company goes by
	Name string `json:"name,omitempty"`
	// Description is a summary of what the company does
	Description string `json:"description,omitempty"`
	// Industry is the industry the company operates in
	Industry string `json:"industry,omitempty"`
	// Website is the company's home page
	Website string `json:"website,omitempty"`
	// LogoURL is a link to the company's logo
	LogoURL string `json:"logoUrl,omitempty"`
	// Location is where the company is headquartered
	Location string `json:"location,omitempty"`
	// EmployeeRange is the size of the company
	EmployeeRange string `json:"employeeRange,omitempty"`
	// FoundedYear is the year the company was founded
	FoundedYear string `json:"foundedYear,omitempty"`
	// Address is the registered address of the company
	Address *Address `json:"address,omitempty"`
	// ProvidedServices are the services or product categories
	ProvidedServices []string `json:"providedServices,omitempty"`
	// Identifiers are the registration numbers
	Identifiers []EnrichmentIdentifier `json:"identifiers,omitempty"`
}

// EnrichmentIdentifier is a registration number an authority assigned
type EnrichmentIdentifier struct {
	// Type is the scheme the identifier belongs to
	Type string `json:"type"`
	// Value is the identifier itself
	Value string `json:"value"`
}

// EnrichmentContract is the commercial agreement in place with a company
type EnrichmentContract struct {
	// StartDate is when the contract starts
	StartDate *DateTime `json:"startDate,omitempty"`
	// EndDate is when the contract ends
	EndDate *DateTime `json:"endDate,omitempty"`
	// RenewalAt is when the contract is up for renewal
	RenewalAt *DateTime `json:"renewalAt,omitempty"`
	// AutoRenews indicates the contract renews without action
	AutoRenews bool `json:"autoRenews,omitempty"`
	// TerminationNoticeDays is the number of days of notice required to terminate
	TerminationNoticeDays int `json:"terminationNoticeDays,omitempty"`
	// AnnualSpend is the annual spend
	AnnualSpend float64 `json:"annualSpend,omitempty"`
	// SpendCurrency is the ISO 4217 currency code of the annual spend
	SpendCurrency string `json:"spendCurrency,omitempty"`
	// BillingModel is how the contract is billed
	BillingModel string `json:"billingModel,omitempty"`
	// RenewalRisk is the assessed risk of the upcoming renewal
	RenewalRisk string `json:"renewalRisk,omitempty"`
}

// EnrichmentSecurity is the sign-in security of a company's product
type EnrichmentSecurity struct {
	// SSOSupported indicates the product offers single sign-on
	SSOSupported bool `json:"ssoSupported,omitempty"`
	// SSOEnforced indicates single sign-on is required
	SSOEnforced bool `json:"ssoEnforced,omitempty"`
	// MFASupported indicates the product offers multi-factor authentication
	MFASupported bool `json:"mfaSupported,omitempty"`
	// MFAEnforced indicates multi-factor authentication is required
	MFAEnforced bool `json:"mfaEnforced,omitempty"`
}

// EnrichmentContact is a point of contact
type EnrichmentContact struct {
	// Type is what the contact is for
	Type string `json:"type"`
	// Name is the person or team to contact
	Name string `json:"name,omitempty"`
	// Email is the address to reach the contact at
	Email string `json:"email,omitempty"`
	// Phone is the phone number to reach the contact at
	Phone string `json:"phone,omitempty"`
}

// EnrichmentProduct is a product or service offering of a company
type EnrichmentProduct struct {
	// Name is the name the product is marketed under
	Name string `json:"name"`
	// Acronym is the short form of the product name
	Acronym string `json:"acronym,omitempty"`
	// Description is a summary of the product
	Description string `json:"description,omitempty"`
	// Website is the product's page
	Website string `json:"website,omitempty"`
	// LogoURL is a link to the product's logo
	LogoURL string `json:"logoUrl,omitempty"`
	// ServiceModels are how the product is delivered
	ServiceModels []string `json:"serviceModels,omitempty"`
	// DeploymentModel is where the product runs
	DeploymentModel string `json:"deploymentModel,omitempty"`
	// Categories are the business categories the product falls in
	Categories []string `json:"categories,omitempty"`
	// Services are the named features or services
	Services []EnrichmentService `json:"services,omitempty"`
}

// EnrichmentService is a named feature or service within a product
type EnrichmentService struct {
	// Name is the name the service is marketed under
	Name string `json:"name"`
	// Description is a summary of the service
	Description string `json:"description,omitempty"`
	// AvailableAt is when the service became available
	AvailableAt *DateTime `json:"availableAt,omitempty"`
}

// EnrichmentCompliance is the standing in a compliance program
type EnrichmentCompliance struct {
	// Program is the compliance program
	Program string `json:"program"`
	// ExternalID is the identifier the program assigned
	ExternalID string `json:"externalId,omitempty"`
	// Product is the name of the product the standing applies to
	Product string `json:"product,omitempty"`
	// Status is the standing the program reports
	Status string `json:"status,omitempty"`
	// StatusAt is when the status last changed
	StatusAt *DateTime `json:"statusAt,omitempty"`
	// Type is the variant of the program
	Type string `json:"type,omitempty"`
	// Class is the class or level
	Class string `json:"class,omitempty"`
	// Path is the route taken through the program
	Path string `json:"path,omitempty"`
	// Phase is the program phase
	Phase string `json:"phase,omitempty"`
	// CertifiedAt is when the certification or attestation was granted
	CertifiedAt *DateTime `json:"certifiedAt,omitempty"`
	// PeriodEnd is the end of the period an attestation covers
	PeriodEnd *DateTime `json:"periodEnd,omitempty"`
	// NextReportAt is when the next recurring report
	NextReportAt *DateTime `json:"nextReportAt,omitempty"`
	// Assessor is the independent assessor or auditor
	Assessor *EnrichmentAssessor `json:"assessor,omitempty"`
	// Advisors are the advisory firms engaged for the program
	Advisors []string `json:"advisors,omitempty"`
	// Authorizations are the authorizing customers
	Authorizations []string `json:"authorizations,omitempty"`
	// Reuse are the customers relying on an existing authorization
	Reuse []string `json:"reuse,omitempty"`
	// Events are the changes the program recorded over time
	Events []EnrichmentComplianceEvent `json:"events,omitempty"`
}

// EnrichmentAssessor is the independent assessor or auditor
type EnrichmentAssessor struct {
	// Name is the name of the assessor
	Name string `json:"name"`
	// ID is the identifier the program assigned the assessor
	ID string `json:"id,omitempty"`
}

// EnrichmentComplianceEvent is a change a compliance program recorded
type EnrichmentComplianceEvent struct {
	// Date is when the change happened
	Date *DateTime `json:"date,omitempty"`
	// Category is the kind of change
	Category string `json:"category,omitempty"`
	// Description is what changed
	Description string `json:"description,omitempty"`
	// Type is the variant of the program in effect at the time
	Type string `json:"type,omitempty"`
	// Class is the class or level
	Class string `json:"class,omitempty"`
	// Path is the route through the program in effect at the time
	Path string `json:"path,omitempty"`
}

// EnrichmentDocument is a reference to a document a company publishes
type EnrichmentDocument struct {
	// Type is the kind of document
	Type string `json:"type"`
	// Name is the title of the document
	Name string `json:"name"`
	// URL is the link the document is found at
	URL string `json:"url,omitempty"`
	// Public indicates the document can be read without requesting access
	Public bool `json:"public,omitempty"`
	// Summary is a brief summary of what the document covers
	Summary string `json:"summary,omitempty"`
	// UpdatedAt is when the document was last updated
	UpdatedAt *DateTime `json:"updatedAt,omitempty"`
}

// EnrichmentLink is a place a company publishes information
type EnrichmentLink struct {
	// Types are what the location holds
	Types []string `json:"types"`
	// URL is the address of the location
	URL string `json:"url"`
	// Description is a summary of what is found at the location
	Description string `json:"description,omitempty"`
	// AuthenticationRequired indicates sign-in is required
	AuthenticationRequired bool `json:"authenticationRequired"`
	// AccessInstructions explain how to get access
	AccessInstructions string `json:"accessInstructions,omitempty"`
}

// EnrichmentDependency is a third party service
type EnrichmentDependency struct {
	// Name is the name of the service relied on
	Name string `json:"name,omitempty"`
	// Provider is the providing company
	Provider string `json:"provider,omitempty"`
	// Website is the page of the service
	Website string `json:"website,omitempty"`
	// UseCase is what the service is used for
	UseCase string `json:"useCase,omitempty"`
	// ExternalID is the identifier of the service's certification
	ExternalID string `json:"externalId,omitempty"`
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (e EnrichmentCompany) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, e)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (e *EnrichmentCompany) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, e)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (e EnrichmentIdentifier) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, e)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (e *EnrichmentIdentifier) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, e)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (e EnrichmentContract) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, e)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (e *EnrichmentContract) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, e)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (e EnrichmentSecurity) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, e)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (e *EnrichmentSecurity) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, e)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (e EnrichmentContact) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, e)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (e *EnrichmentContact) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, e)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (e EnrichmentProduct) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, e)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (e *EnrichmentProduct) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, e)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (e EnrichmentCompliance) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, e)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (e *EnrichmentCompliance) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, e)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (e EnrichmentDocument) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, e)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (e *EnrichmentDocument) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, e)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (e EnrichmentLink) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, e)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (e *EnrichmentLink) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, e)
}

// MarshalGQL implements the Marshaler interface for gqlgen
func (e EnrichmentDependency) MarshalGQL(w io.Writer) {
	marshalGQLJSON(w, e)
}

// UnmarshalGQL implements the Unmarshaler interface for gqlgen
func (e *EnrichmentDependency) UnmarshalGQL(v any) error {
	return unmarshalGQLJSON(v, e)
}
