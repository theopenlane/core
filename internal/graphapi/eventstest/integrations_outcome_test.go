//go:build test

package eventstest_test

import (
	"context"
	"sync"
	"testing"

	"github.com/riverqueue/river/rivertype"
	"github.com/samber/lo"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	th "github.com/theopenlane/core/v2/internal/graphapi/testharness"
	"github.com/theopenlane/core/v2/internal/integrations/operations"
	integrationtypes "github.com/theopenlane/core/v2/internal/integrations/types"
	testint "github.com/theopenlane/core/v2/internal/testutils/integrations"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// outcomeRecorder collects the outcomes an outcome listener is handed
type outcomeRecorder struct {
	// mu guards outcomes
	mu sync.Mutex
	// outcomes are the outcomes received so far
	outcomes []gala.Outcome
}

// handle records one outcome
func (r *outcomeRecorder) handle(_ gala.HandlerContext, outcome gala.Outcome) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.outcomes = append(r.outcomes, outcome)

	return nil
}

// forIntegration returns the recorded outcomes of one installation's operations
func (r *outcomeRecorder) forIntegration(integrationID string) []gala.Outcome {
	r.mu.Lock()
	defer r.mu.Unlock()

	return lo.Filter(r.outcomes, func(outcome gala.Outcome, _ int) bool {
		return integrationtypes.IntegrationSourceFrom(outcome.OperationContext).IntegrationID == integrationID
	})
}

// TestReconcileCycleOutcomeReachesItsListeners drives one reconcile cycle and asserts a listener
// registered for the reconcile topic's outcomes receives how the cycle ended and which operation ran
func TestReconcileCycleOutcomeReachesItsListeners(t *testing.T) {
	org := suite.UserBuilder(context.Background(), t)
	internalCtx := th.SetInternalContext(org.UserCtx, suite.Client.DB)

	recorder := &outcomeRecorder{}

	ids, err := gala.Register(suite.GalaRuntime, gala.Definition[gala.Outcome]{
		Topic:  gala.OutcomeOf(operations.ReconcileTopic.Name),
		Name:   "test.reconcile_outcome",
		Handle: recorder.handle,
	})
	assert.NilError(t, err)

	t.Cleanup(func() {
		assert.NilError(t, suite.GalaRuntime.RemoveListeners(context.Background(), ids...))
	})

	installation, _ := seedHarnessLoop(t, internalCtx)

	triggered, err := suite.IntegrationsRT.TriggerReconcile(internalCtx, installation.ID, testint.RecurringOp.Name())
	assert.NilError(t, err)
	assert.Assert(t, triggered)

	waitForCondition(t, func() bool {
		waitForEvents()

		return len(recorder.forIntegration(installation.ID)) > 0
	}, "reconcile cycle outcome was never announced")

	outcome := recorder.forIntegration(installation.ID)[0]

	assert.Check(t, is.Equal(rivertype.JobStateCompleted, outcome.State))
	assert.Check(t, is.Equal(operations.ReconcileTopic.Name, outcome.Topic))
	assert.Check(t, is.Equal(testint.RecurringOp.Name(), outcome.OperationContext.Operation))
	assert.Check(t, is.Equal(installation.OwnerID, outcome.OperationContext.OwnerID))
	assert.Check(t, is.Len(outcome.OperationContext.Following, 0))
}
