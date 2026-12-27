package hooks

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/theopenlane/core/common/enums"
)

func TestValidateEnumValues(t *testing.T) {
	tests := []struct {
		name    string
		values  []enums.TrustCenterUpdateType
		wantErr bool
	}{
		{
			name: "no values",
		},
		{
			name:   "defined values",
			values: []enums.TrustCenterUpdateType{enums.TrustCenterUpdateTypeSecurity, enums.TrustCenterUpdateTypeSubprocessor},
		},
		{
			name:    "value the enum does not define",
			values:  []enums.TrustCenterUpdateType{enums.TrustCenterUpdateTypeGeneral, "NEWSLETTER"},
			wantErr: true,
		},
		{
			name:    "invalid marker value",
			values:  []enums.TrustCenterUpdateType{enums.TrustCenterUpdateTypeInvalid},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateEnumValues(tc.values)

			if tc.wantErr {
				assert.ErrorIs(t, err, ErrInvalidEnumValue)

				return
			}

			assert.NoError(t, err)
		})
	}
}
