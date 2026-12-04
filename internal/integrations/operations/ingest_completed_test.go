package operations

import (
	"encoding/json"
	"strings"
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/integrations/types"
)

func TestIngestCompletedEnvelopeCarriesSource(t *testing.T) {
	envelope := IngestCompletedEnvelope{
		OperationContext: types.NewOperationContext("org-1", "vulnerabilities.sync", types.IntegrationSource{
			IntegrationID: "int-1",
			DefinitionID:  "def-1",
		}),
		Schemas: []string{"Vulnerability"},
	}

	raw, err := json.Marshal(envelope)
	assert.NilError(t, err)

	var decoded IngestCompletedEnvelope
	assert.NilError(t, json.Unmarshal(raw, &decoded))

	src := types.IntegrationSourceFrom(decoded.OperationContext)
	assert.Check(t, is.Equal("org-1", decoded.OwnerID))
	assert.Check(t, is.Equal("vulnerabilities.sync", decoded.Operation))
	assert.Check(t, is.Equal("int-1", src.IntegrationID))
	assert.Check(t, is.Equal("def-1", src.DefinitionID))
	assert.Check(t, is.DeepEqual([]string{"Vulnerability"}, decoded.Schemas))

	key := ingestCompletedKey(decoded)
	assert.Check(t, strings.HasSuffix(key, ":int-1:vulnerabilities.sync"), "unexpected key %q", key)
}
