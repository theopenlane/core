package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/riverqueue/river/rivertype"
	"github.com/samber/do/v2"
	"github.com/theopenlane/iam/auth"
	"gotest.tools/v3/assert"

	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/integrations/operations"
	"github.com/theopenlane/core/v2/internal/integrations/registry"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// errTestCycle is the provider failure used by cycle classification tests
var errTestCycle = errors.New("provider request failed")

// reconcileEnvelope builds an installation-bound envelope for classification tests
func reconcileEnvelope(t *testing.T, integrationID string) operations.ReconcileEnvelope {
	t.Helper()

	oc := types.NewOperationContext("org-1", "DirectorySync", types.IntegrationSource{
		IntegrationID: integrationID,
		DefinitionID:  "test-def",
	})

	return operations.ReconcileEnvelope{OperationContext: oc}
}

func TestRegisterListenersRequiresGala(t *testing.T) {
	t.Parallel()

	err := NewForTesting(registry.New()).registerListeners()
	if !errors.Is(err, operations.ErrGalaRequired) {
		t.Fatalf("expected ErrGalaRequired, got %v", err)
	}
}

func TestOperationCancel(t *testing.T) {
	t.Parallel()

	envelope := operations.Envelope{OperationContext: types.NewOperationContext("org-1", "SeedDemoData", types.IntegrationSource{DefinitionID: "test-def", Runtime: true})}

	if !operationCancel(types.ExecutionPolicy{NoRetry: true})(context.Background(), envelope, errTestCycle) {
		t.Fatalf("expected a no-retry operation to cancel on any error")
	}

	if operationCancel(types.ExecutionPolicy{})(context.Background(), envelope, errTestCycle) {
		t.Fatalf("expected a retryable operation to retry a provider error")
	}

	if !operationCancel(types.ExecutionPolicy{})(context.Background(), envelope, &ent.NotFoundError{}) {
		t.Fatalf("expected a missing integration to cancel")
	}

	if !operationCancel(types.ExecutionPolicy{})(context.Background(), envelope, fmt.Errorf("send: %w", types.Terminal(errTestCycle, "recipient rejected"))) {
		t.Fatalf("expected a terminal failure to cancel")
	}

	if operationCancel(types.ExecutionPolicy{})(context.Background(), envelope, types.Degraded(errTestCycle, "scope missing")) {
		t.Fatalf("expected a degraded failure to retry")
	}
}

func TestCancelsRetryMatchesOperationCancel(t *testing.T) {
	t.Parallel()

	envelope := operations.Envelope{OperationContext: types.NewOperationContext("org-1", "SeedDemoData", types.IntegrationSource{DefinitionID: "test-def", Runtime: true})}

	tests := []struct {
		name   string
		policy types.ExecutionPolicy
		err    error
		want   bool
	}{
		{name: "provider error retries", err: errTestCycle},
		{name: "no-retry policy cancels", policy: types.ExecutionPolicy{NoRetry: true}, err: errTestCycle, want: true},
		{name: "missing integration cancels", err: &ent.NotFoundError{}, want: true},
		{name: "terminal failure cancels", err: fmt.Errorf("send: %w", types.Terminal(errTestCycle, "recipient rejected")), want: true},
		{name: "unhealthy failure retries", err: types.Unhealthy(errTestCycle, "needs reauthorization")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := cancelsRetry(tc.policy, tc.err); got != tc.want {
				t.Fatalf("cancelsRetry() = %v, want %v", got, tc.want)
			}

			if got := operationCancel(tc.policy)(context.Background(), envelope, tc.err); got != tc.want {
				t.Fatalf("operationCancel() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestReconcileShouldCancelClassification(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "plain error keeps the loop running",
			err:  errTestCycle,
			want: false,
		},
		{
			name: "operation disabled stops the loop",
			err:  fmt.Errorf("cycle: %w", operations.ErrOperationDisabled),
			want: true,
		},
		{
			name: "unhealthy failure stops the loop",
			err:  fmt.Errorf("cycle: %w", types.Unhealthy(errTestCycle, "needs reauthorization")),
			want: true,
		},
		{
			name: "degraded failure stops the loop",
			err:  fmt.Errorf("cycle: %w", types.Degraded(errTestCycle, "missing operation permission")),
			want: true,
		},
		{
			name: "definition no longer registered stops the loop",
			err:  fmt.Errorf("cycle: %w", registry.ErrDefinitionNotFound),
			want: true,
		},
		{
			name: "operation no longer registered stops the loop",
			err:  fmt.Errorf("cycle: %w", registry.ErrOperationNotFound),
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := reconcileShouldCancel(t.Context(), registry.New(), reconcileEnvelope(t, "install-1"), tt.err)
			if got != tt.want {
				t.Fatalf("reconcileShouldCancel = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestReconcileShouldCancelNotFoundScoping(t *testing.T) {
	t.Parallel()

	notFound := &ent.NotFoundError{}

	if !reconcileShouldCancel(t.Context(), registry.New(), reconcileEnvelope(t, "install-1"), notFound) {
		t.Fatal("expected not-found to stop an installation-bound loop")
	}

	if reconcileShouldCancel(t.Context(), registry.New(), reconcileEnvelope(t, ""), notFound) {
		t.Fatal("expected not-found to keep a runtime-bound sweep running")
	}
}

// operationFollowed is the payload of the event the dispatch tests emit after an operation
type operationFollowed struct {
	// Note identifies the dispatch the event follows
	Note string `json:"note"`
}

func TestDispatchedOperationEmitsTheEventFollowingIt(t *testing.T) {
	t.Parallel()

	const (
		definitionID  = "following-def"
		operationName = "following-op"
	)

	tests := []struct {
		name       string
		handle     types.OperationHandler
		wantState  rivertype.JobState
		wantOutput string
		wantError  bool
	}{
		{
			name:       "a completed operation hands its response to the event following it",
			handle:     hookTestHandler(json.RawMessage(`{"ok":true}`), nil),
			wantState:  rivertype.JobStateCompleted,
			wantOutput: `{"ok":true}`,
		},
		{
			name:      "an operation that fails for good hands its failure to the event following it",
			handle:    hookTestHandler(nil, errTestOperationFailed),
			wantState: rivertype.JobStateDiscarded,
			wantError: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			reg := registry.New()
			assert.NilError(t, reg.Register(types.Definition{
				ID:         definitionID,
				Operations: []types.OperationRegistration{{Name: operationName, Handle: tc.handle}},
			}))

			g, err := gala.NewGala(context.Background(), gala.Config{DispatchMode: gala.DispatchModeInMemory})
			assert.NilError(t, err)

			rt := NewForTesting(reg)
			do.OverrideValue(rt.injector, g)

			assert.NilError(t, rt.registerListeners())

			followed := gala.NamespacedTopic[operationFollowed](gala.IntegrationRun, "test.operation_followed")
			outcomes := make(chan *gala.Outcome, 1)

			_, err = gala.Register(g, gala.Definition[operationFollowed]{
				Topic: followed,
				Handle: func(ctx gala.HandlerContext, _ operationFollowed) error {
					oc, _ := gala.OperationContextFromContext(ctx.Context)
					outcomes <- oc.Previous

					return nil
				},
			})
			assert.NilError(t, err)

			following, err := followed.Envelope(operationFollowed{Note: tc.name}, gala.Headers{
				After: []rivertype.JobState{rivertype.JobStateCompleted, rivertype.JobStateCancelled, rivertype.JobStateDiscarded},
			})
			assert.NilError(t, err)

			ctx := gala.WithFollowing(auth.WithCaller(context.Background(), &auth.Caller{SubjectID: "test_subject"}), following)

			_, err = rt.Dispatch(ctx, types.DispatchRequest{
				Runtime:      true,
				DefinitionID: definitionID,
				OwnerID:      "org-1",
				Operation:    operationName,
				Config:       json.RawMessage(`{}`),
			})
			assert.NilError(t, err)
			assert.NilError(t, g.WaitIdle(context.Background()))

			select {
			case outcome := <-outcomes:
				assert.Assert(t, outcome != nil, "the following event carried no outcome")
				assert.Equal(t, outcome.State, tc.wantState)
				assert.Equal(t, string(outcome.Output), tc.wantOutput)
				assert.Equal(t, outcome.Error != "", tc.wantError)
			default:
				t.Fatal("the event following the operation was never handled")
			}
		})
	}
}
