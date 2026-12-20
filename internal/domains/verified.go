package domains

import (
	"context"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/customdomain"
	"github.com/theopenlane/core/v2/internal/ent/generated/dnsverification"
	"github.com/theopenlane/core/v2/internal/ent/generated/predicate"
)

// VerifiedHostname returns the hostname of the custom domain the predicates select once its DNS verification is
// active, and an empty string when there is no such domain or it is not verified yet
func VerifiedHostname(ctx context.Context, client *generated.Client, predicates ...predicate.CustomDomain) (string, error) {
	hostname, err := client.CustomDomain.Query().
		Where(predicates...).
		Where(customdomain.HasDNSVerificationWith(
			dnsverification.DNSVerificationStatusEQ(enums.DNSVerificationStatusActive),
		)).
		Select(customdomain.FieldCnameRecord).
		String(ctx)
	if generated.IsNotFound(err) {
		return "", nil
	}

	return hostname, err
}
