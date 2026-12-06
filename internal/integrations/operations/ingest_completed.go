package operations

import (
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// IngestCompletedEnvelope announces that an installation's run finished ingesting, so listeners can act on the schemas it
// wrote, the operation context carries the owner, the operation and the integration source
type IngestCompletedEnvelope struct {
	gala.OperationContext
	// Schemas are the schemas the operation ingests
	Schemas []string `json:"schemas"`
}

// ingestCompletedTopics namespaces the ingest completed envelopes
var ingestCompletedTopics = gala.IntegrationRun.At("ingest.completed")

// IngestCompletedTopic carries one envelope per installation run that persisted records, keyed so repeat runs of one
// operation collapse while a listener is still pending or running
var IngestCompletedTopic = gala.NamespacedTopicFor(ingestCompletedTopics, gala.WithUniqueKey(ingestCompletedKey))

// ingestCompletedKey dedupes pending or running ingest completed envelopes per installation operation
func ingestCompletedKey(envelope IngestCompletedEnvelope) string {
	return ingestCompletedTopics.Key(types.IntegrationSourceFrom(envelope.OperationContext).IntegrationID, envelope.Operation)
}
