package domains

import (
	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
)

// modules maps the purpose of a custom domain to the module an organization needs to create one
var modules = map[enums.DomainPurpose]models.OrgModule{
	enums.DomainPurposeTrustcenter: models.CatalogTrustCenterModule,
	enums.DomainPurposeAssessment:  models.CatalogAssessmentCustomDomainAddon,
	// TODO: map enums.DomainPurposeSharelink to its own addon once it is in the catalog; until then share link
	// domains fall back to the trust center module in the custom domain privacy rule
}

// Module returns the module an organization needs to create a custom domain of the purpose
func Module(purpose enums.DomainPurpose) (models.OrgModule, bool) {
	module, ok := modules[purpose]

	return module, ok
}

// Targets holds the platform hostname customer domains of each purpose point at with a CNAME record
type Targets map[enums.DomainPurpose]string
