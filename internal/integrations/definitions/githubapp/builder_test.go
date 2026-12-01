package githubapp

import (
	"testing"

	"gotest.tools/v3/assert"

	"github.com/theopenlane/core/v2/internal/integrations/registry"
	"github.com/theopenlane/core/v2/internal/integrations/types"
)

func TestAlertWebhooksUseVulnerabilitySyncFilter(t *testing.T) {
	def, err := Builder(Config{})()
	assert.NilError(t, err)

	reg := registry.New()
	assert.NilError(t, reg.Register(def))

	// ensure all webhook events take the filter
	events := []string{
		dependabotAlertWebhookEvent.Name(),
		codeScanningAlertWebhookEvent.Name(),
		secretScanningAlertWebhookEvent.Name(),
	}

	for _, event := range events {
		t.Run(event, func(t *testing.T) {
			registration, err := reg.WebhookEvent(DefinitionID.ID(), InstallationEventsWebhook.Name(), event)
			assert.NilError(t, err)

			operation, ok := reg.IngestOperationFor(DefinitionID.ID(), registration.Ingest)
			assert.Check(t, ok)
			assert.Check(t, operation == types.OperationRefOf[VulnerabilitySync]().Name())
		})
	}
}
