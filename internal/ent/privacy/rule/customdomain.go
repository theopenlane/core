package rule

import (
	"context"

	"entgo.io/ent"

	"github.com/theopenlane/core/common/models"

	"github.com/theopenlane/core/v2/internal/domains"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/privacy"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
)

// DenyIfMissingCustomDomainFeature checks to validate that the org has the right modules based off the mutation.
// the "purpose" field is used to determine what the user should have access to.
func DenyIfMissingCustomDomainFeature() privacy.CustomDomainMutationRuleFunc {
	return privacy.CustomDomainMutationRuleFunc(func(ctx context.Context, m *generated.CustomDomainMutation) error {

		if !m.Op().Is(ent.OpCreate) || !utils.ModulesEnabled(m.Client()) {
			return privacy.Skip
		}

		purpose, _ := m.Purpose()

		// a domain created without a purpose defaults to the trust center
		feature, ok := domains.Module(purpose)
		if !ok {
			feature = models.CatalogTrustCenterModule
		}

		ok, err := HasFeature(ctx, feature.String())
		if err != nil {
			return err
		}

		if !ok {
			return privacy.Denyf("feature %s not enabled", feature)
		}

		return privacy.Skip
	})
}
