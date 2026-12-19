package utils

import (
	"context"
	"errors"
	"testing"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestResolveOwnerID(t *testing.T) {
	ownerID, err := ResolveOwnerID(context.Background(), "owner-1")
	assert.NilError(t, err)
	assert.Check(t, ownerID == "owner-1")

	orgID := ulids.New().String()
	ctx := auth.NewTestContextWithOrgID(ulids.New().String(), orgID)
	ownerID, err = ResolveOwnerID(ctx, "")
	assert.NilError(t, err)
	assert.Check(t, ownerID == orgID)

	_, err = ResolveOwnerID(context.Background(), "")
	assert.Check(t, errors.Is(err, auth.ErrNoAuthUser))
}

func TestWithOrgInternalReadCaller(t *testing.T) {
	orgID := ulids.New().String()
	ctx := auth.WithOrgInternalReadCaller(auth.NewTestContextWithOrgID(ulids.New().String(), ulids.New().String()), orgID)

	caller, ok := auth.CallerFromContext(ctx)
	assert.Assert(t, ok)
	assert.Check(t, is.Equal(orgID, caller.OrganizationID))
	assert.Check(t, is.Equal(auth.CapInternalRead, caller.Capabilities))
	assert.Check(t, is.Equal("", caller.SubjectID))
}

func TestPlural(t *testing.T) {
	tests := map[string]string{
		"control":      "controls",
		"policy":       "policies",
		"hush":         "hushes",
		"action_plan":  "action_plans",
		"organization": "organizations",
	}

	for word, expected := range tests {
		assert.Check(t, is.Equal(expected, Plural(word)))
		assert.Check(t, is.Equal(expected, Plural(word)))
	}
}
