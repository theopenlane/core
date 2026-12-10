package validator_test

import (
	"testing"

	"gotest.tools/v3/assert"

	"github.com/theopenlane/core/v2/internal/ent/validator"
)

func TestValidateVAT(t *testing.T) {
	tests := []struct {
		name    string
		number  string
		isValid bool
	}{
		{
			name:    "valid germany vat",
			number:  "DE123456789",
			isValid: true,
		},
		{
			name:    "valid netherlands vat",
			number:  "NL123456789B01",
			isValid: true,
		},
		{
			name:    "valid france vat",
			number:  "frxx123456789",
			isValid: true,
		},
		{
			name:    "invalid vat",
			number:  "DE12345",
			isValid: false,
		},
		{
			name:    "empty vat",
			number:  "",
			isValid: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validator.ValidateVAT()(tt.number)
			assert.Equal(t, tt.isValid, err == nil)
		})
	}
}
