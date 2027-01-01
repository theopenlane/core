package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"gotest.tools/v3/assert"
)

func TestWorkerTrustSecretPresented(t *testing.T) {
	testCases := []struct {
		name      string
		enabled   bool
		secret    string
		presented string
		expected  bool
	}{
		{name: "not enabled", secret: "worker-secret", presented: "", expected: true},
		{name: "secret matches", enabled: true, secret: "worker-secret", presented: "worker-secret", expected: true},
		{name: "secret missing", enabled: true, secret: "worker-secret", presented: "", expected: false},
		{name: "secret differs", enabled: true, secret: "worker-secret", presented: "other-secret", expected: false},
		{name: "enabled with no secret configured", enabled: true, secret: "", presented: "", expected: false},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/query", nil)
			if tc.presented != "" {
				req.Header.Set(workerTrustSecretHeader, tc.presented)
			}

			assert.Equal(t, tc.expected, WorkerTrustSecretPresented(req, tc.enabled, tc.secret))
		})
	}
}
