package vulnintel

import (
	"context"

	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/integration"
	"github.com/theopenlane/core/v2/internal/ent/generated/vulnerability"
	"github.com/theopenlane/core/v2/internal/integrations/enrichment"
	"github.com/theopenlane/core/v2/internal/integrations/types"
)

// osvEnricher fills the empty advisory fields of an installation's open vulnerabilities from OSV, writing rows
// directly so the provider's provenance on them is kept
type osvEnricher struct {
	// services exposes the database
	services types.RuntimeServices
	// osv looks advisories up
	osv *osvClient
}

// mirroredOSVEnricher is the osvEnricher reading the OSV mirror before the OSV API
type mirroredOSVEnricher struct {
	*osvEnricher
	// mirror holds the OSV advisories, written only by the sync operation
	mirror osvMirror
}

// ensure the interfaces are satisfied
var (
	_ enrichment.Enricher[*generated.Vulnerability, osvRecord] = (*osvEnricher)(nil)
	_ enrichment.LocalSource[osvRecord]                        = (*mirroredOSVEnricher)(nil)
)

// Page implements enrichment.Enricher by loading the installation's open vulnerabilities that carry an advisory id
func (e *osvEnricher) Page(ctx context.Context, integrationID, afterID string, limit int) ([]*generated.Vulnerability, error) {
	return e.services.DB().Vulnerability.Query().
		Where(
			vulnerability.HasIntegrationsWith(integration.ID(integrationID)),
			vulnerability.OpenEQ(true),
			vulnerability.CveIDNotNil(),
			vulnerability.CveIDNEQ(""),
			vulnerability.IDGT(afterID),
		).
		Order(vulnerability.ByID()).
		Limit(limit).
		All(ctx)
}

// RowID implements enrichment.Enricher
func (e *osvEnricher) RowID(vuln *generated.Vulnerability) string {
	return vuln.ID
}

// Key implements enrichment.Enricher by keying on the advisory id, false once every advisory field is set or when the id
// is not a well-formed OSV identifier
func (e *osvEnricher) Key(vuln *generated.Vulnerability) (string, bool) {
	if enriched(vuln) {
		return "", false
	}

	return advisoryID(vuln.CveID)
}

// LookupLocal implements enrichment.LocalSource by reading the advisory from the mirror
func (e *mirroredOSVEnricher) LookupLocal(ctx context.Context, id string) (osvRecord, bool, error) {
	document, found, err := e.mirror.recordDocument(ctx, id)
	if err != nil || !found {
		return osvRecord{}, false, err
	}

	vuln, err := decodeOSV(document)
	if err != nil {
		return osvRecord{}, false, err
	}

	return recordFromOSV(vuln), true, nil
}

// Lookup implements enrichment.Enricher by asking the OSV API for an advisory the mirror does not have, such as one
// published since the last sync, leaving the mirror to the sync so it has a single writer
func (e *osvEnricher) Lookup(ctx context.Context, id string) (osvRecord, bool, error) {
	vuln, found, err := e.osv.fetch(ctx, id)
	if err != nil || !found {
		return osvRecord{}, found, err
	}

	return recordFromOSV(vuln), true, nil
}

// Apply implements enrichment.Enricher by setting the advisory fields the provider left empty
func (e *osvEnricher) Apply(ctx context.Context, vuln *generated.Vulnerability, record osvRecord) (bool, error) {
	update, changed := advisoryUpdate(e.services.DB().Vulnerability.UpdateOneID(vuln.ID), vuln, record)
	if !changed {
		return false, nil
	}

	return true, update.Exec(ctx)
}

// enriched reports whether the vulnerability already has every field an advisory can fill, so no lookup is needed
func enriched(vuln *generated.Vulnerability) bool {
	return vuln.Summary != "" && vuln.Description != "" && vuln.Vector != "" && vuln.PublishedAt != nil && len(vuln.References) > 0
}

// advisoryUpdate sets each advisory field the vulnerability does not have yet and merges the advisory references,
// reporting whether anything changed
func advisoryUpdate(update *generated.VulnerabilityUpdateOne, vuln *generated.Vulnerability, record osvRecord) (*generated.VulnerabilityUpdateOne, bool) {
	changed := false

	if vuln.Summary == "" && record.Summary != "" {
		update.SetSummary(record.Summary)
		changed = true
	}

	if vuln.Description == "" && record.Details != "" {
		update.SetDescription(record.Details)
		changed = true
	}

	if vector := record.vector(vuln.Score); vuln.Vector == "" && vector != "" {
		update.SetVector(vector)
		changed = true
	}

	if published := record.publishedAt(); vuln.PublishedAt == nil && !published.IsZero() {
		update.SetPublishedAt(models.DateTime(published))
		changed = true
	}

	if len(vuln.References) == 0 {
		update.SetReferences(record.referenceURLs())
		changed = true
	}

	return update, changed
}
