package federaldomains

import (
	"strings"

	"github.com/samber/lo"

	"github.com/theopenlane/core/v2/pkg/ssoutils"
)

// accessDomains are the domains whose emails get the FedRAMP access exemptions
var accessDomains = []string{"fedramp.gov", "gsa.gov"}

// AccessEmail reports whether an email is on an access domain or one of its subdomains
func AccessEmail(email string) bool {
	domain := ssoutils.EmailDomain(email)

	return lo.ContainsBy(accessDomains, func(known string) bool {
		return domain == known || strings.HasSuffix(domain, "."+known)
	})
}
