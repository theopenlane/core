//go:build test

package testharness

import (
	"context"
	"testing"

	"github.com/theopenlane/entx/history"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

// CheckHistoryOrgAccess checks that history of an object is only visible within the organization of its owner
func CheckHistoryOrgAccess(t *testing.T, owner TestUserDetails, exists func(ctx context.Context) (bool, error)) {
	t.Helper()

	testCases := []struct {
		name     string
		ctx      context.Context
		expected bool
	}{
		{
			name:     "org owner sees history",
			ctx:      owner.UserCtx,
			expected: true,
		},
		{
			name: "org owner signed into another organization does not see history",
			ctx:  owner.PersonalOrgCtx,
		},
		{
			name: "owner of another organization does not see history",
			ctx:  SharedTestUser2.UserCtx,
		},
		{
			name:     "support session for the organization sees history",
			ctx:      NewSupportCtx(owner.UserCtx, owner.OrganizationID),
			expected: true,
		},
		{
			name: "support session for another organization does not see history",
			ctx:  NewSupportCtx(SharedTestUser2.UserCtx, SharedTestUser2.OrganizationID),
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := exists(history.WithContext(tc.ctx))
			assert.NilError(t, err)
			assert.Check(t, is.Equal(tc.expected, got))
		})
	}
}
