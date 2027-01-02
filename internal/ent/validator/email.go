package validator

import (
	"errors"
	"net/mail"
	"slices"
	"strings"

	emailverifier "github.com/AfterShip/email-verifier"
	"github.com/rs/zerolog/log"
	"github.com/theopenlane/utils/rout"

	"github.com/theopenlane/core/v2/pkg/metrics"
	"github.com/theopenlane/core/v2/pkg/ssoutils"
)

// ValidateNormalizedEmail validates that an email is a bare, lower case address with no display name
func ValidateNormalizedEmail() func(email string) error {
	return func(email string) error {
		parsed, err := mail.ParseAddress(email)
		if err != nil || parsed.Address != email || strings.ToLower(email) != email {
			return rout.InvalidField("email")
		}

		return nil
	}
}

// EmailVerificationConfig is the configuration for email verification
type EmailVerificationConfig struct {
	// Enabled indicates whether email verification is enabled
	Enabled bool `json:"enabled" koanf:"enabled" default:"false" description:"enable email verification"`
	// EnableAutoUpdateDisposable indicates whether to automatically update disposable email addresses
	EnableAutoUpdateDisposable bool `json:"enableautoupdatedisposable" koanf:"enableautoupdatedisposable" default:"true" description:"automatically update disposable email addresses"`
	// EnableGravatarCheck indicates whether to check for Gravatar existence
	EnableGravatarCheck bool `json:"enablegravatarcheck" koanf:"enablegravatarcheck" default:"true" description:"check for Gravatar existence"`
	// EnableSMTPCheck indicates whether to check email by smtp
	EnableSMTPCheck bool `json:"enablesmtpcheck" koanf:"enablesmtpcheck" default:"false" description:"check email by smtp"`
	// AllowedEmailTypes defines the allowed email types for verification
	AllowedEmailTypes AllowedEmailTypes `json:"allowedemailtypes" koanf:"allowedemailtypes"`
	// BlockedDomains allows the extension of the default disposable emails provided by the verification list
	// this may be a new known domain that is yet to be updated in the list or just an email we explicitly do
	// not want ( e.g iCloud or duckduckgo's hide my email )
	BlockedDomains []string `json:"blockeddomains" koanf:"blockeddomains" description:"custom emails to extend the known disposable emails from the validator"`
}

// EmailVerifier is a wrapper around the emailverifier.Verifier with additional configuration
type EmailVerifier struct {
	// Client is the email verifier client
	Client *emailverifier.Verifier
	// AllowedEmailTypes defines the allowed email types for verification
	AllowedEmailTypes AllowedEmailTypes

	blockedDomains []string
}

// AllowedEmailTypes defines the allowed email types for verification
type AllowedEmailTypes struct {
	// Disposable indicates whether disposable email addresses are allowed
	Disposable bool `json:"disposable" koanf:"disposable" default:"false" description:"allow disposable email addresses"`
	// Free indicates whether free email addresses are allowed
	Free bool `json:"free" koanf:"free" default:"false" description:"allow free email addresses"`
	// Role indicates whether role-based email addresses are allowed
	Role bool `json:"role" koanf:"role" default:"false" description:"allow role-based email addresses such as info@, support@"`
}

const (
	// ResultDisposable indicates the email is disposable
	ResultDisposable = "disposable"
	// ResultFree indicates the email is from a free provider
	ResultFree = "free"
	// ResultRole indicates the email is a role-based account, e.g. info@, support@
	ResultRole = "role"
	// ResultSyntax indicates the email has invalid syntax
	ResultSyntax = "syntax"
	// ResultUnknown indicates the email verification result is unknown, usually due to an error during verification
	ResultUnknown = "unknown"
	// ResultValid indicates the email is valid
	ResultValid = "valid"
)

var (
	ErrEmailNotAllowed = errors.New("email address is not allowed, please use your corporate email address")
)

func (c *EmailVerificationConfig) NewVerifier() *EmailVerifier {
	if c == nil || !c.Enabled {
		return nil
	}

	v := emailverifier.NewVerifier()

	if c.EnableGravatarCheck {
		v.EnableGravatarCheck()
	}

	if c.EnableSMTPCheck {
		v.EnableSMTPCheck()
	}

	if c.EnableAutoUpdateDisposable {
		v.EnableAutoUpdateDisposable()
	}

	v.AddDisposableDomains(c.BlockedDomains)

	return &EmailVerifier{
		Client:            v,
		AllowedEmailTypes: c.AllowedEmailTypes,
		blockedDomains:    c.BlockedDomains,
	}
}

// VerifyEmailAddress verifies the given email address based on the configuration
// and returns whether it is verified, the verification result, and any error encountered
func (c *EmailVerifier) VerifyEmailAddress(email string) (bool, *emailverifier.Result, error) {
	if c == nil || c.Client == nil {
		return true, nil, nil
	}

	ret, err := c.Client.Verify(email)
	if err != nil {
		log.Error().Err(err).Msg("error verifying email address")
		metrics.RecordEmailValidation(false, ResultUnknown)

		return false, nil, err
	}

	if !ret.Syntax.Valid {
		log.Warn().Str("email", email).Msg("email address failed syntax check")
		metrics.RecordEmailValidation(false, ResultSyntax)

		return false, nil, nil
	}

	ret.Disposable = ret.Disposable || c.isBlockedSubdomain(ret.Syntax.Domain)
	if ret.Disposable && !c.AllowedEmailTypes.Disposable {
		log.Warn().Str("email", email).Msg("email address is disposable and disposable emails are not allowed")
		metrics.RecordEmailValidation(false, ResultDisposable)

		return false, nil, nil
	}

	if ret.Free && !c.AllowedEmailTypes.Free {
		log.Warn().Str("email", email).Msg("email address is free and free emails are not allowed")
		metrics.RecordEmailValidation(false, ResultFree)

		return false, nil, nil
	}

	if ret.RoleAccount && !c.AllowedEmailTypes.Role {
		log.Warn().Str("email", email).Msg("email address is role-based and role-based emails are not allowed")
		metrics.RecordEmailValidation(false, ResultRole)

		return false, nil, nil
	}

	metrics.RecordEmailValidation(true, ResultValid)

	return true, ret, nil
}

// isBlockedSubdomain checks if it contains a subdomain of an explicitly blocked domain
func (c *EmailVerifier) isBlockedSubdomain(domain string) bool {
	return slices.ContainsFunc(c.blockedDomains, func(blocked string) bool {

		blocked = strings.ToLower(blocked)
		// only check subdomain here as AddDisposableDomains in the verifier library
		// already matches by domain alone
		return strings.HasSuffix(domain, "."+blocked)
	})
}

// IsBlockedDomain reports whether the domain is an explicitly blocked domain or a subdomain of one
func (c *EmailVerifier) IsBlockedDomain(domain string) bool {
	return ssoutils.DomainMatches(domain, c.blockedDomains) || c.isBlockedSubdomain(domain)
}

// IsFreeDomain checks if the domain of the given email is a free email domain
// If there is no client configured, it returns false
func (c *EmailVerifier) IncludesFreeDomain(domains []string) bool {
	if c == nil || c.Client == nil {
		return false
	}

	return slices.ContainsFunc(domains, c.Client.IsFreeDomain)
}
