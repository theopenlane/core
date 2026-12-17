package vulnintel

import (
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/integrations/enrichment"
	"github.com/theopenlane/core/v2/internal/integrations/types"
)

// vulnEnrichName is the name of the listener used to enrich vulnerabilities
const vulnEnrichName = "vulnintel.enrich"

// enrichmentListener registers the listener enriching vulnerabilities after any provider's run persists them
func enrichmentListener(cfg Config) types.GalaListenerRegistration {
	return enrichment.Listener(enrichment.Options{
		Name:       vulnEnrichName,
		Schema:     entityops.SchemaVulnerability.Name,
		MaxLookups: cfg.MaxPerRun,
	}, newOSVEnricher)
}

// newOSVEnricher builds the enricher reading the mirror before the OSV API
func newOSVEnricher(services types.RuntimeServices) enrichment.Enricher[*generated.Vulnerability, osvRecord] {
	return &osvEnricher{services: services, osv: newOSVClient(), mirror: osvMirror{store: runtimeBucket(services)}}
}
