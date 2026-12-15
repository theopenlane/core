//go:build test

package eventstest_test

import (
	"context"
	"testing"
	"time"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	testint "github.com/theopenlane/core/v2/internal/testutils/integrations"
)

// waitForInstallationErrored polls until the installation is marked unhealthy; the exhausting
// loop reschedules through River's scheduler across several cycles, so it needs a longer window
// than the shared waitForCondition helper allows
func waitForInstallationErrored(t *testing.T, ctx context.Context, id string) {
	t.Helper()

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		inst, err := suite.Client.DB.Integration.Get(ctx, id)
		if err == nil && inst.Status == enums.IntegrationStatusErrored {
			return
		}

		time.Sleep(200 * time.Millisecond)
	}

	t.Fatal("timed out waiting for exhausting loop to mark the installation unhealthy")
}

// TestReconcileLoopExhaustsToUnhealthy drives a loop whose every cycle fails and asserts the
// runtime stops rescheduling after the error budget and marks the installation unhealthy
func TestReconcileLoopExhaustsToUnhealthy(t *testing.T) {
	org := suite.UserBuilder(context.Background(), t)
	internalCtx := th.SetInternalContext(org.UserCtx, suite.Client.DB)
	ownerCtx := th.SetInternalContext(org.UserCtx, suite.Client.DB)

	installation, fragment := newHarnessInstallation(t, internalCtx, testint.ModeExhausting)

	assert.NilError(t, suite.IntegrationsRT.ResetReconcileLoops(internalCtx, installation))

	waitForInstallationErrored(t, internalCtx, installation.ID)

	waitForEvents()

	assert.Assert(t, is.Equal(0, activeReconcileJobs(t, fragment)))
	assert.Assert(t, is.Equal(1, integrationNotificationCount(t, ownerCtx, installation.OwnerID, integrationReconfigurationRequiredObjectType)))
}

// TestReconcileLoopUnresolvableClientMarksUnhealthy asserts a loop whose client cannot be built
// is never seeded and the installation is marked unhealthy at seed time
func TestReconcileLoopUnresolvableClientMarksUnhealthy(t *testing.T) {
	org := suite.UserBuilder(context.Background(), t)
	internalCtx := th.SetInternalContext(org.UserCtx, suite.Client.DB)
	ownerCtx := th.SetInternalContext(org.UserCtx, suite.Client.DB)

	installation, fragment := newHarnessInstallation(t, internalCtx, testint.ModeUnresolvable)

	waitForEvents()

	_, err := suite.IntegrationsRT.PurgeInstallationJobs(internalCtx, installation.ID)
	assert.NilError(t, err)

	assert.NilError(t, suite.IntegrationsRT.ResetReconcileLoops(internalCtx, installation))

	waitForEvents()

	assert.Assert(t, is.Equal(0, activeReconcileJobs(t, fragment)))

	reloaded := reloadIntegration(t, internalCtx, installation.ID)
	assert.Assert(t, is.Equal(enums.IntegrationStatusErrored, reloaded.Status))
	assert.Assert(t, is.Equal(1, integrationNotificationCount(t, ownerCtx, installation.OwnerID, integrationReconfigurationRequiredObjectType)))
}
