package handlers

import (
	"testing"

	"github.com/theopenlane/iam/auth"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
)

func TestAccessRecordCaller(t *testing.T) {
	tests := []struct {
		name      string
		subjectID string
		email     string
		expected  bool
	}{
		{
			name:      "link sent for the record",
			subjectID: authmanager.AnonAccessRecordJWTPrefix + "01J0000000000000000000000",
			email:     "holder@example.com",
			expected:  true,
		},
		{
			name:      "access grant credential of a federal agency address",
			subjectID: authmanager.AnonAccessGrantJWTPrefix + "01J0000000000000000000000",
			email:     "holder@gsa.gov",
			expected:  true,
		},
		{
			name:      "access grant credential of any other address",
			subjectID: authmanager.AnonAccessGrantJWTPrefix + "01J0000000000000000000000",
			email:     "holder@example.com",
		},
		{
			name:      "browsing session",
			subjectID: authmanager.AnonTrustCenterJWTPrefix + "01J0000000000000000000000",
			email:     "holder@gsa.gov",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			caller := auth.NewTrustCenterCaller("01J0000000000000000000001", tc.subjectID, "Holder", tc.email)

			assert.Check(t, is.Equal(tc.expected, accessRecordCaller(caller)))
		})
	}
}
