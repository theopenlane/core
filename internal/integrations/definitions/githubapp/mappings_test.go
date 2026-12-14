package githubapp

import (
	"encoding/json"
	"testing"

	"github.com/samber/lo"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/integrations/mappingtest"
	"github.com/theopenlane/core/v2/internal/integrations/types"
)

// testMappings returns the ingest mappings from the built GitHub App definition
func testMappings(t *testing.T) []types.MappingRegistration {
	t.Helper()

	def, err := Builder(Config{})()
	assert.NilError(t, err)

	return def.Mappings
}

func TestMappingExpressionsValid(t *testing.T) {
	mappingtest.AssertExpressionsValid(t, testMappings(t))
}

func TestCodeScanning_MappingFindings(t *testing.T) {

	mapping, found := lo.Find(testMappings(t), func(candidate types.MappingRegistration) bool {
		return candidate.Variant == githubAlertTypeCodeScanning
	})
	assert.Assert(t, found)

	assert.Equal(t, entityops.SchemaFinding.Name, mapping.Schema)

	payload := mappingtest.LoadExample(t, "examples", "code_scanning_alert.json")

	envelope := types.MappingEnvelope{
		Variant:  githubAlertTypeCodeScanning,
		Resource: "theopenlane/iam",
		Payload:  payload,
	}
	assert.Assert(t, mappingtest.AssertFiltered(t, mapping.Spec, envelope))

	mapped := mappingtest.EvalMap(t, mapping.Spec, envelope)

	assert.Equal(t, "dismissed", mapped["finding_status_name"])
	assert.Equal(t, false, mapped["open"])
	assert.Equal(t, "github:theopenlane/iam:code_scanning:35", mapped["external_id"])
	assert.Equal(t, "code_scanning", mapped["category"])
	assert.Equal(t, "high", mapped["severity"])
}

func TestDependabot_MappingFixAvailable(t *testing.T) {
	tests := []struct {
		name             string
		variant          string
		payload          string
		wantFixAvailable bool
		wantPatched      string
	}{
		{
			name:             "webhook with patched version",
			variant:          githubAlertTypeDependabot,
			payload:          `{"number":1,"state":"open","security_vulnerability":{"first_patched_version":{"identifier":"1.2.3"}}}`,
			wantFixAvailable: true,
			wantPatched:      "1.2.3",
		},
		{
			name:    "webhook with empty patched version",
			variant: githubAlertTypeDependabot,
			payload: `{"number":2,"state":"open","security_vulnerability":{"first_patched_version":{"identifier":""}}}`,
		},
		{
			name:    "webhook without patched version",
			variant: githubAlertTypeDependabot,
			payload: `{"number":3,"state":"open","security_vulnerability":{}}`,
		},
		{
			name:             "poll with patched version",
			variant:          githubAlertTypeDependabotPoll,
			payload:          `{"Number":1,"State":"OPEN","SecurityVulnerability":{"Advisory":{"GHSAID":"GHSA-1"},"FirstPatchedVersion":{"Identifier":"1.2.3"}}}`,
			wantFixAvailable: true,
			wantPatched:      "1.2.3",
		},
		{
			name:    "poll with empty patched version",
			variant: githubAlertTypeDependabotPoll,
			payload: `{"Number":2,"State":"OPEN","SecurityVulnerability":{"Advisory":{"GHSAID":"GHSA-2"},"FirstPatchedVersion":{"Identifier":""}}}`,
		},
		{
			name:    "poll without patched version",
			variant: githubAlertTypeDependabotPoll,
			payload: `{"Number":3,"State":"OPEN","SecurityVulnerability":{"Advisory":{"GHSAID":"GHSA-3"}}}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec := mappingtest.VariantMappingSpec(t, testMappings(t), entityops.SchemaVulnerability.Name, tc.variant)

			mapped := mappingtest.EvalMap(t, spec, types.MappingEnvelope{
				Variant:  tc.variant,
				Resource: "theopenlane/core",
				Payload:  json.RawMessage(tc.payload),
			})

			assert.Check(t, is.Equal(tc.wantFixAvailable, mapped["fix_available"]))
			assert.Check(t, is.Equal(tc.wantPatched, mapped["first_patched_version"]))
		})
	}
}
