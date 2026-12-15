package email

import (
	"testing"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestBuildTemplateVarsConfigFieldPrecedence(t *testing.T) {
	tests := []struct {
		name        string
		payloadVars map[string]any
		expected    string
	}{
		{name: "payload value overrides config", payloadVars: map[string]any{"companyName": "Acme Security"}, expected: "Acme Security"},
		{name: "empty payload value falls back to config", payloadVars: map[string]any{"companyName": ""}, expected: "MITB Company"},
		{name: "missing payload value falls back to config", payloadVars: map[string]any{}, expected: "MITB Company"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			vars, err := buildTemplateVars(*MockRuntimeConfig(), tc.payloadVars, nil)
			assert.NilError(t, err)

			assert.Check(t, is.Equal(vars["companyName"], tc.expected))
		})
	}
}
