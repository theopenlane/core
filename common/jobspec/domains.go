package jobspec

import "github.com/riverqueue/river"

// CreateCustomDomainArgs for the worker to process the custom domain
type CreateCustomDomainArgs struct {
	// ID of the custom domain in our system
	CustomDomainID string `json:"custom_domain_id"`
}

// Kind satisfies the river.Job interface
func (CreateCustomDomainArgs) Kind() string { return "create_custom_domain" }

// InsertOpts provides the default configuration when processing this job.
func (CreateCustomDomainArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueDomains}
}

// DeleteCustomDomainArgs for the worker to process the custom domain
type DeleteCustomDomainArgs struct {
	// CustomDomainID of the id of the custom domain in the system
	CustomDomainID string `json:"custom_domain_id"`
	// DNSVerificationID of the dns verification id in the system
	DNSVerificationID string `json:"dns_verification_id"`
	// CloudflareCustomHostnameID of the cloudflare custom hostname id to delete
	CloudflareCustomHostnameID string `json:"cloudflare_custom_hostname_id"`
	// CloudflareZoneID of the cloudflare zone id where the custom domain is located
	CloudflareZoneID string `json:"cloudflare_zone_id"`
}

// Kind satisfies the river.Job interface
func (DeleteCustomDomainArgs) Kind() string { return "delete_custom_domain" }

// InsertOpts provides the default configuration when processing this job.
func (DeleteCustomDomainArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueDomains}
}

// ValidateCustomDomainArgs for the worker to process the custom domain
type ValidateCustomDomainArgs struct {
	CustomDomainID string `json:"custom_domain_id"`
}

// Kind satisfies the river.Job interface
func (ValidateCustomDomainArgs) Kind() string { return "validate_custom_domain" }

// InsertOpts provides the default configuration when processing this job.
func (ValidateCustomDomainArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueDomains}
}

// CreateDomainScanArgs for the worker to scan the domains provided by the organization
type CreateDomainScanArgs struct {
	// OrganizationID is the organization that owns the onboarding
	OrganizationID string `json:"organization_id"`

	Domains []string `json:"domains"`
}

// Kind satisfies the river.Job interface
func (CreateDomainScanArgs) Kind() string { return "create_domain_scan" }

// InsertOpts provides the default configuration when processing this job.
func (CreateDomainScanArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueCompliance}
}

// RetrieveDomainScanArgs for the worker to poll the domain result from cloudflare before creating the notification
type RetrieveDomainScanArgs struct {
	// OrganizationID is the organization that owns the onboarding
	OrganizationID string `json:"organization_id"`

	// ScanResultID is the id from cloudflare radar
	ScanResultID string `json:"scan_result_id"`
}

// Kind satisfies the river.Job interface
func (RetrieveDomainScanArgs) Kind() string { return "retrieve_domain_scan" }

// InsertOpts provides the default configuration when processing this job.
func (RetrieveDomainScanArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: QueueCompliance}
}
