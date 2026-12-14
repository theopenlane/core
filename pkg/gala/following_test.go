package gala

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/riverqueue/river/rivertype"
)

// followingTestTimeout bounds how long a test waits for a following event to be handled
const followingTestTimeout = 30 * time.Second

// errFollowingTestFailure is the failure the failing listener returns
var errFollowingTestFailure = errors.New("first event failed")

// awaitOperationContext waits for a listener to report the operation context it ran with
func awaitOperationContext(t *testing.T, received <-chan OperationContext) OperationContext {
	t.Helper()

	select {
	case oc := <-received:
		return oc
	case <-time.After(followingTestTimeout):
		t.Fatal("following event was never handled")

		return OperationContext{}
	}
}

// reportOperationContext builds a listener that reports the operation context it ran with
func reportOperationContext(topic Topic[runtimeTestPayload], received chan<- OperationContext) Definition[runtimeTestPayload] {
	return Definition[runtimeTestPayload]{
		Topic: topic,
		Handle: func(handlerContext HandlerContext, _ runtimeTestPayload) error {
			oc, _ := OperationContextFromContext(handlerContext.Context)
			received <- oc

			return nil
		},
	}
}

// TestFollowingEventsRunInOrderWithThePreviousOutcome verifies each following event is emitted once
// the one before it completes and carries how that one ended
func TestFollowingEventsRunInOrderWithThePreviousOutcome(t *testing.T) {
	fixture := NewTestGala(t)

	first := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingFirst")
	second := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingSecond")
	third := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingThird")

	firstContext := make(chan OperationContext, 1)
	secondContext := make(chan OperationContext, 1)
	thirdContext := make(chan OperationContext, 1)

	if _, err := Register(fixture.Gala,
		Definition[runtimeTestPayload]{
			Topic: first,
			HandleOutput: func(handlerContext HandlerContext, payload runtimeTestPayload) (json.RawMessage, error) {
				oc, _ := OperationContextFromContext(handlerContext.Context)
				firstContext <- oc

				return json.Marshal(payload.Message)
			},
		},
		reportOperationContext(second, secondContext),
		reportOperationContext(third, thirdContext),
	); err != nil {
		t.Fatalf("failed to register listeners: %v", err)
	}

	secondEnvelope, err := second.Envelope(runtimeTestPayload{Message: "second"}, Headers{})
	if err != nil {
		t.Fatalf("failed to build second envelope: %v", err)
	}

	thirdEnvelope, err := third.Envelope(runtimeTestPayload{Message: "third"}, Headers{})
	if err != nil {
		t.Fatalf("failed to build third envelope: %v", err)
	}

	ctx := WithFollowing(context.Background(), secondEnvelope, thirdEnvelope)

	firstID, err := fixture.Gala.EmitWithHeaders(ctx, first.Name, runtimeTestPayload{Message: "first"}, Headers{})
	if err != nil {
		t.Fatalf("failed to emit first event: %v", err)
	}

	if got := awaitOperationContext(t, firstContext); len(got.Following) != 0 || got.Previous != nil {
		t.Fatalf("first listener saw following %d and previous %v, want none", len(got.Following), got.Previous)
	}

	afterFirst := awaitOperationContext(t, secondContext)
	if afterFirst.Previous == nil {
		t.Fatal("second event carried no previous outcome")
	}

	if afterFirst.Previous.EventID != firstID || afterFirst.Previous.Topic != first.Name || afterFirst.Previous.State != rivertype.JobStateCompleted {
		t.Fatalf("unexpected outcome on second event: %+v", afterFirst.Previous)
	}

	if string(afterFirst.Previous.Output) != `"first"` {
		t.Fatalf("second event output = %s, want %q", afterFirst.Previous.Output, `"first"`)
	}

	afterSecond := awaitOperationContext(t, thirdContext)
	if afterSecond.Previous == nil || afterSecond.Previous.EventID != secondEnvelope.ID || afterSecond.Previous.State != rivertype.JobStateCompleted {
		t.Fatalf("unexpected outcome on third event: %+v", afterSecond.Previous)
	}
}

// TestFollowingEventAfterFailureSkipsTheOnesWaitingOnCompletion verifies a cancelled event emits the
// first following event that lists its end state, skipping the ones that wait on completion
func TestFollowingEventAfterFailureSkipsTheOnesWaitingOnCompletion(t *testing.T) {
	fixture := NewTestGala(t)

	first := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingFailed")
	onCompleted := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingOnCompleted")
	onEnded := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingOnEnded")

	completedContext := make(chan OperationContext, 1)
	endedContext := make(chan OperationContext, 1)

	if _, err := Register(fixture.Gala,
		Definition[runtimeTestPayload]{
			Topic:  first,
			Cancel: func(context.Context, runtimeTestPayload, error) bool { return true },
			Handle: func(HandlerContext, runtimeTestPayload) error { return errFollowingTestFailure },
		},
		reportOperationContext(onCompleted, completedContext),
		reportOperationContext(onEnded, endedContext),
	); err != nil {
		t.Fatalf("failed to register listeners: %v", err)
	}

	completedEnvelope, err := onCompleted.Envelope(runtimeTestPayload{Message: "completed"}, Headers{})
	if err != nil {
		t.Fatalf("failed to build completed envelope: %v", err)
	}

	endedEnvelope, err := onEnded.Envelope(runtimeTestPayload{Message: "ended"}, Headers{
		After: []rivertype.JobState{rivertype.JobStateCompleted, rivertype.JobStateCancelled, rivertype.JobStateDiscarded},
	})
	if err != nil {
		t.Fatalf("failed to build ended envelope: %v", err)
	}

	ctx := WithFollowing(context.Background(), completedEnvelope, endedEnvelope)

	if _, err := fixture.Gala.EmitWithHeaders(ctx, first.Name, runtimeTestPayload{Message: "first"}, Headers{}); err != nil {
		t.Fatalf("failed to emit first event: %v", err)
	}

	afterFailure := awaitOperationContext(t, endedContext)
	if afterFailure.Previous == nil || afterFailure.Previous.State != rivertype.JobStateCancelled || afterFailure.Previous.Error == "" {
		t.Fatalf("unexpected outcome after failure: %+v", afterFailure.Previous)
	}

	select {
	case <-completedContext:
		t.Fatal("event waiting on completion ran after a cancelled event")
	default:
	}
}

// TestFollowingEventsRunInMemory verifies the in-memory transport emits following events too
func TestFollowingEventsRunInMemory(t *testing.T) {
	runtime, err := NewGala(context.Background(), Config{DispatchMode: DispatchModeInMemory})
	if err != nil {
		t.Fatalf("failed to build gala: %v", err)
	}

	t.Cleanup(func() { _ = runtime.Close() })

	first := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingMemoryFirst")
	second := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingMemorySecond")

	emitted := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingMemoryEmitted")

	secondContext := make(chan OperationContext, 1)
	emittedContext := make(chan OperationContext, 1)

	if _, err := Register(runtime,
		Definition[runtimeTestPayload]{
			Topic:  first,
			Handle: func(HandlerContext, runtimeTestPayload) error { return nil },
		},
		Definition[runtimeTestPayload]{
			Topic: second,
			Handle: func(handlerContext HandlerContext, payload runtimeTestPayload) error {
				oc, _ := OperationContextFromContext(handlerContext.Context)
				secondContext <- oc

				_, err := runtime.EmitWithHeaders(handlerContext.Context, emitted.Name, payload, Headers{})

				return err
			},
		},
		reportOperationContext(emitted, emittedContext),
	); err != nil {
		t.Fatalf("failed to register listeners: %v", err)
	}

	secondEnvelope, err := second.Envelope(runtimeTestPayload{Message: "second"}, Headers{})
	if err != nil {
		t.Fatalf("failed to build second envelope: %v", err)
	}

	ctx := WithFollowing(context.Background(), secondEnvelope)

	if _, err := runtime.EmitWithHeaders(ctx, first.Name, runtimeTestPayload{Message: "first"}, Headers{}); err != nil {
		t.Fatalf("failed to emit first event: %v", err)
	}

	if got := awaitOperationContext(t, secondContext); got.Previous == nil || got.Previous.State != rivertype.JobStateCompleted {
		t.Fatalf("unexpected outcome on second event: %+v", got.Previous)
	}

	if got := awaitOperationContext(t, emittedContext); got.Previous != nil {
		t.Fatalf("event emitted by a handler inherited the outcome %+v", got.Previous)
	}
}

// TestEmitRejectsFollowingEventOnUnregisteredTopic verifies an emit fails up front when an event
// following it has no registered topic
func TestEmitRejectsFollowingEventOnUnregisteredTopic(t *testing.T) {
	runtime := newTestGala(t, &runtimeTestDispatcher{})

	first := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingRegistered")
	if err := registerTopic(runtime.registry, first); err != nil {
		t.Fatalf("failed to register topic: %v", err)
	}

	unregistered, err := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingUnregistered").Envelope(runtimeTestPayload{}, Headers{})
	if err != nil {
		t.Fatalf("failed to build envelope: %v", err)
	}

	ctx := WithFollowing(context.Background(), unregistered)

	if _, err := runtime.EmitWithHeaders(ctx, first.Name, runtimeTestPayload{}, Headers{}); !errors.Is(err, ErrTopicNotRegistered) {
		t.Fatalf("emit error = %v, want %v", err, ErrTopicNotRegistered)
	}
}

// TestAttachListenerAllowsOneOutputListenerPerTopic verifies a topic takes a single output listener
func TestAttachListenerAllowsOneOutputListenerPerTopic(t *testing.T) {
	runtime := newTestGala(t, nil)

	topic := NamespacedTopic[runtimeTestPayload](Mutation, "GalaFollowingOutput")

	definition := Definition[runtimeTestPayload]{
		Topic: topic,
		HandleOutput: func(HandlerContext, runtimeTestPayload) (json.RawMessage, error) {
			return nil, nil
		},
	}

	if _, err := Register(runtime, definition); err != nil {
		t.Fatalf("failed to register first output listener: %v", err)
	}

	if _, err := Register(runtime, definition); !errors.Is(err, ErrListenerOutputConflict) {
		t.Fatalf("second output listener error = %v, want %v", err, ErrListenerOutputConflict)
	}

	definition.Handle = func(HandlerContext, runtimeTestPayload) error { return nil }

	if _, err := Register(runtime, definition); !errors.Is(err, ErrListenerHandlerConflict) {
		t.Fatalf("two handlers error = %v, want %v", err, ErrListenerHandlerConflict)
	}
}

// awaitOutcome waits for an outcome listener to report the outcome it was handed
func awaitOutcome(t *testing.T, received <-chan Outcome) Outcome {
	t.Helper()

	select {
	case outcome := <-received:
		return outcome
	case <-time.After(followingTestTimeout):
		t.Fatal("outcome was never handled")

		return Outcome{}
	}
}

// reportOutcome builds a listener that reports the outcomes of events on topic
func reportOutcome(topic TopicName, received chan<- Outcome) Definition[Outcome] {
	return Definition[Outcome]{
		Topic: OutcomeOf(topic),
		Handle: func(_ HandlerContext, outcome Outcome) error {
			received <- outcome

			return nil
		},
	}
}

// TestOutcomeIsEmittedToItsListeners verifies a completed event's outcome reaches the listeners
// registered for it with the event's output and operation context
func TestOutcomeIsEmittedToItsListeners(t *testing.T) {
	fixture := NewTestGala(t)

	topic := NamespacedTopic[runtimeTestPayload](Mutation, "GalaOutcomeCompleted")
	outcomes := make(chan Outcome, 1)

	if _, err := Register(fixture.Gala,
		Definition[runtimeTestPayload]{
			Topic: topic,
			HandleOutput: func(_ HandlerContext, payload runtimeTestPayload) (json.RawMessage, error) {
				return json.Marshal(payload.Message)
			},
		},
		reportOutcome(topic.Name, outcomes),
	); err != nil {
		t.Fatalf("failed to register listeners: %v", err)
	}

	ctx := WithOperationContext(context.Background(), OperationContext{OwnerID: "org-origin", Operation: "sync"})

	eventID, err := fixture.Gala.EmitWithHeaders(ctx, topic.Name, runtimeTestPayload{Message: "done"}, Headers{})
	if err != nil {
		t.Fatalf("failed to emit event: %v", err)
	}

	outcome := awaitOutcome(t, outcomes)

	if outcome.EventID != eventID || outcome.Topic != topic.Name || outcome.State != rivertype.JobStateCompleted {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}

	if string(outcome.Output) != `"done"` {
		t.Fatalf("outcome output = %s, want %q", outcome.Output, `"done"`)
	}

	if outcome.OperationContext.OwnerID != "org-origin" || outcome.OperationContext.Operation != "sync" {
		t.Fatalf("outcome operation context = %+v", outcome.OperationContext)
	}
}

// TestOutcomeOfFailedEventCarriesTheFailure verifies an event that fails for good announces its failure
func TestOutcomeOfFailedEventCarriesTheFailure(t *testing.T) {
	runtime, err := NewGala(context.Background(), Config{DispatchMode: DispatchModeInMemory})
	if err != nil {
		t.Fatalf("failed to build gala: %v", err)
	}

	t.Cleanup(func() { _ = runtime.Close() })

	topic := NamespacedTopic[runtimeTestPayload](Mutation, "GalaOutcomeFailed")
	outcomes := make(chan Outcome, 1)

	if _, err := Register(runtime,
		Definition[runtimeTestPayload]{
			Topic:  topic,
			Handle: func(HandlerContext, runtimeTestPayload) error { return errFollowingTestFailure },
		},
		reportOutcome(topic.Name, outcomes),
	); err != nil {
		t.Fatalf("failed to register listeners: %v", err)
	}

	if _, err := runtime.EmitWithHeaders(context.Background(), topic.Name, runtimeTestPayload{}, Headers{}); err != nil {
		t.Fatalf("failed to emit event: %v", err)
	}

	outcome := awaitOutcome(t, outcomes)
	if outcome.State != rivertype.JobStateDiscarded || outcome.Error == "" {
		t.Fatalf("unexpected outcome: %+v", outcome)
	}
}

// TestOutcomeIsNotEmittedWithoutAListener verifies an event nobody listens to the outcome of ends with nothing to emit
func TestOutcomeIsNotEmittedWithoutAListener(t *testing.T) {
	runtime := newTestGala(t, nil)

	topic := NamespacedTopic[runtimeTestPayload](Mutation, "GalaOutcomeUnheard")

	if _, err := Register(runtime, Definition[runtimeTestPayload]{
		Topic:  topic,
		Handle: func(HandlerContext, runtimeTestPayload) error { return nil },
	}); err != nil {
		t.Fatalf("failed to register listener: %v", err)
	}

	envelope, err := runtime.buildEnvelope(context.Background(), topic.Name, runtimeTestPayload{}, Headers{})
	if err != nil {
		t.Fatalf("failed to build envelope: %v", err)
	}

	ended, err := runtime.dispatchEnvelope(context.Background(), envelope, true)
	if err != nil {
		t.Fatalf("dispatch failed: %v", err)
	}

	if len(ended) != 0 {
		t.Fatalf("event ended with %d envelopes to emit, want none", len(ended))
	}
}

// TestFollowingEventInheritsContextUnlessItCapturedItsOwn verifies a following event runs with the
// context of the event before it, replaced by the values captured on it when it was built
func TestFollowingEventInheritsContextUnlessItCapturedItsOwn(t *testing.T) {
	runtime, err := NewGala(context.Background(), Config{DispatchMode: DispatchModeInMemory})
	if err != nil {
		t.Fatalf("failed to build gala: %v", err)
	}

	t.Cleanup(func() { _ = runtime.Close() })

	first := NamespacedTopic[runtimeTestPayload](Mutation, "GalaContextFirst")
	inheriting := NamespacedTopic[runtimeTestPayload](Mutation, "GalaContextInheriting")
	overriding := NamespacedTopic[runtimeTestPayload](Mutation, "GalaContextOverriding")

	inheritingContext := make(chan OperationContext, 1)
	overridingContext := make(chan OperationContext, 1)

	if _, err := Register(runtime,
		Definition[runtimeTestPayload]{
			Topic:  first,
			Handle: func(HandlerContext, runtimeTestPayload) error { return nil },
		},
		reportOperationContext(inheriting, inheritingContext),
		reportOperationContext(overriding, overridingContext),
	); err != nil {
		t.Fatalf("failed to register listeners: %v", err)
	}

	inheritingEnvelope, err := inheriting.Envelope(runtimeTestPayload{}, Headers{})
	if err != nil {
		t.Fatalf("failed to build inheriting envelope: %v", err)
	}

	overridingEnvelope, err := overriding.Envelope(runtimeTestPayload{}, Headers{})
	if err != nil {
		t.Fatalf("failed to build overriding envelope: %v", err)
	}

	overridingEnvelope, err = runtime.CaptureContext(WithOperationContext(context.Background(), OperationContext{OwnerID: "org-override"}), overridingEnvelope)
	if err != nil {
		t.Fatalf("failed to capture context: %v", err)
	}

	ctx := WithOperationContext(context.Background(), OperationContext{OwnerID: "org-origin"})
	ctx = WithFollowing(ctx, inheritingEnvelope, overridingEnvelope)

	if _, err := runtime.EmitWithHeaders(ctx, first.Name, runtimeTestPayload{}, Headers{}); err != nil {
		t.Fatalf("failed to emit first event: %v", err)
	}

	inherited := awaitOperationContext(t, inheritingContext)
	if inherited.OwnerID != "org-origin" {
		t.Fatalf("inheriting event owner = %q, want the origin's", inherited.OwnerID)
	}

	overridden := awaitOperationContext(t, overridingContext)
	if overridden.OwnerID != "org-override" {
		t.Fatalf("overriding event owner = %q, want its own", overridden.OwnerID)
	}

	if overridden.Previous == nil || overridden.Previous.OperationContext.OwnerID != "org-origin" {
		t.Fatalf("overriding event lost the context of the event before it: %+v", overridden.Previous)
	}
}

// TestOutcomeIsEmittedOnlyWhenAListenerAcceptsIt verifies an outcome every listener's Gate turns down is never
// emitted, and one any listener accepts is
func TestOutcomeIsEmittedOnlyWhenAListenerAcceptsIt(t *testing.T) {
	cases := []struct {
		name  string
		gates []func(context.Context, Outcome) bool
		want  int
	}{
		{
			name:  "the only listener turns it down",
			gates: []func(context.Context, Outcome) bool{func(context.Context, Outcome) bool { return false }},
			want:  0,
		},
		{
			name: "one of two listeners accepts it",
			gates: []func(context.Context, Outcome) bool{
				func(context.Context, Outcome) bool { return false },
				func(_ context.Context, outcome Outcome) bool { return outcome.State == rivertype.JobStateCompleted },
			},
			want: 1,
		},
		{
			name: "a listener without a gate accepts every outcome",
			gates: []func(context.Context, Outcome) bool{
				func(context.Context, Outcome) bool { return false },
				nil,
			},
			want: 1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runtime := newTestGala(t, nil)

			topic := NamespacedTopic[runtimeTestPayload](Mutation, "GalaOutcomeGated")

			if _, err := Register(runtime, Definition[runtimeTestPayload]{
				Topic:  topic,
				Handle: func(HandlerContext, runtimeTestPayload) error { return nil },
			}); err != nil {
				t.Fatalf("failed to register listener: %v", err)
			}

			for _, gate := range tc.gates {
				if _, err := Register(runtime, Definition[Outcome]{
					Topic:  OutcomeOf(topic.Name),
					Gate:   gate,
					Handle: func(HandlerContext, Outcome) error { return nil },
				}); err != nil {
					t.Fatalf("failed to register outcome listener: %v", err)
				}
			}

			envelope, err := runtime.buildEnvelope(context.Background(), topic.Name, runtimeTestPayload{}, Headers{})
			if err != nil {
				t.Fatalf("failed to build envelope: %v", err)
			}

			ended, err := runtime.dispatchEnvelope(context.Background(), envelope, true)
			if err != nil {
				t.Fatalf("dispatch failed: %v", err)
			}

			if len(ended) != tc.want {
				t.Fatalf("event ended with %d envelopes to emit, want %d", len(ended), tc.want)
			}
		})
	}
}

// TestOutcomeOfAJobWhoseContextEnded verifies a job whose context ended announces a discarded outcome on its last
// attempt, though its listeners returned nil, and announces nothing while River still retries it
func TestOutcomeOfAJobWhoseContextEnded(t *testing.T) {
	cases := []struct {
		name        string
		lastAttempt bool
		want        int
	}{
		{name: "last attempt", lastAttempt: true, want: 1},
		{name: "retried attempt", lastAttempt: false, want: 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			runtime := newTestGala(t, nil)

			topic := NamespacedTopic[runtimeTestPayload](Mutation, "GalaOutcomeContextEnded")

			if _, err := Register(runtime,
				Definition[runtimeTestPayload]{
					Topic:  topic,
					Handle: func(HandlerContext, runtimeTestPayload) error { return nil },
				},
				Definition[Outcome]{
					Topic:  OutcomeOf(topic.Name),
					Handle: func(HandlerContext, Outcome) error { return nil },
				},
			); err != nil {
				t.Fatalf("failed to register listeners: %v", err)
			}

			envelope, err := runtime.buildEnvelope(context.Background(), topic.Name, runtimeTestPayload{}, Headers{})
			if err != nil {
				t.Fatalf("failed to build envelope: %v", err)
			}

			ctx, cancel := context.WithCancel(context.Background())
			cancel()

			ended, err := runtime.dispatchEnvelope(ctx, envelope, tc.lastAttempt)
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("dispatch error = %v, want the context cancellation", err)
			}

			if len(ended) != tc.want {
				t.Fatalf("event ended with %d envelopes to emit, want %d", len(ended), tc.want)
			}

			if tc.want == 0 {
				return
			}

			var outcome Outcome
			if err := json.Unmarshal(ended[0].Payload, &outcome); err != nil {
				t.Fatalf("failed to decode outcome: %v", err)
			}

			if outcome.State != rivertype.JobStateDiscarded || outcome.Error == "" {
				t.Fatalf("unexpected outcome: %+v", outcome)
			}
		})
	}
}
