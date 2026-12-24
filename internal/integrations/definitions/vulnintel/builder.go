package vulnintel

import (
	"github.com/theopenlane/core/v2/internal/integrations/registry"
	"github.com/theopenlane/core/v2/internal/integrations/types"
)

// DefinitionID is the stable identifier for the vulnerability intelligence definition
var DefinitionID = types.NewDefinitionRef("def_01K0VULNINTEL0000000000001")

// Builder returns the vulnerability intelligence definition, hidden and with no connections since it only listens for
// vulnerability ingests from other definitions and enriches them from the public OSV database
// the OSV mirror sync runs only when enabled and the objectstore runtime bucket holding the mirror is provisioned
func Builder(cfg Config, mirrorProvisioned bool) registry.Builder {
	return registry.Builder(func() (types.Definition, error) {
		osv, err := newOSVClient()
		if err != nil {
			return types.Definition{}, err
		}

		return types.Definition{
			ID:          DefinitionID.ID(),
			Family:      "intelligence",
			DisplayName: "Vulnerability Intelligence",
			Description: "Fill in vulnerability descriptions, CVSS vectors and references from the OSV database.",
			Category:    "security-posture",
			Tags:        []string{"vulnerabilities", "enrichment"},
			Active:      true,
			Visible:     false,
			Operations: []types.OperationRegistration{
				OSVSyncOp.DisabledForAll(!cfg.mirrored(mirrorProvisioned)).Description("Seed the OSV mirror, then apply the advisories OSV modified since the last sync").Registration(),
			},
			GalaListeners: []types.GalaListenerRegistration{
				enrichmentListener(cfg, osv, cfg.mirrored(mirrorProvisioned)),
			},
		}, nil
	})
}
