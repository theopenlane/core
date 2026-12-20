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
func enrichmentListener(cfg Config, osv *osvClient) types.GalaListenerRegistration {
	return enrichment.Listener(enrichment.Options{
		Name:       vulnEnrichName,
		Schema:     entityops.SchemaVulnerability.Name,
		MaxLookups: cfg.MaxLookups,
	}, enricherFactory{osv: osv}.build)
}

// enricherFactory builds enrichers sharing one OSV API client
type enricherFactory struct {
	// osv looks advisories up
	osv *osvClient
}

// build builds the enricher reading the mirror before the OSV API
func (f enricherFactory) build(services types.RuntimeServices) enrichment.Enricher[*generated.Vulnerability, osvRecord] {
	return &osvEnricher{services: services, osv: f.osv, mirror: osvMirror{store: runtimeBucket(services)}}
}
