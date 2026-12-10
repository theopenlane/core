package store_test

import (
	"errors"
	"fmt"
	"testing"

	iamoauth "github.com/theopenlane/iam/oauthserver"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/oauthserver/store"
)

func TestRejected(t *testing.T) {
	testCases := []struct {
		name     string
		err      error
		expected bool
	}{
		{name: "invalid token", err: iamoauth.ErrTokenInvalid, expected: true},
		{name: "consumed token", err: store.ErrTokenConsumed, expected: true},
		{name: "expired token", err: store.ErrTokenExpired, expected: true},
		{name: "revoked grant", err: store.ErrGrantRevoked, expected: true},
		{name: "wrapped rejection", err: fmt.Errorf("redeem: %w", store.ErrTokenExpired), expected: true},
		{name: "database failure", err: errors.New("connection refused")},
		{name: "no error"},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Check(t, is.Equal(tc.expected, store.Rejected(tc.err)))
		})
	}
}
