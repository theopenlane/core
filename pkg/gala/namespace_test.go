package gala

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"
)

// registerUniqueTopic registers a topic deriving its unique key from the payload message
func registerUniqueTopic(t *testing.T, runtime *Gala, name string) Topic[runtimeTestPayload] {
	t.Helper()

	topic := Topic[runtimeTestPayload]{
		Name:      TopicName(name),
		UniqueKey: func(p runtimeTestPayload) string { return "key:" + p.Message },
	}

	if err := registerTopic(runtime.registry, topic); err != nil {
		t.Fatalf("failed to register topic: %v", err)
	}

	return topic
}

func TestEmitDerivesTopicUniqueKey(t *testing.T) {
	dispatcher := &runtimeTestDispatcher{}
	runtime := newTestGala(t, dispatcher)
	topic := registerUniqueTopic(t, runtime, "runtime.test.unique")

	if _, err := runtime.EmitWithHeaders(context.Background(), topic.Name, runtimeTestPayload{Message: "loop-a"}, Headers{Kind: System.Kind()}); err != nil {
		t.Fatalf("unexpected emit error: %v", err)
	}

	if got := dispatcher.envelopes[0].Headers.UniqueKey; got != "key:loop-a" {
		t.Fatalf("UniqueKey = %q, want derived key", got)
	}
}

// TestEmitRawPayloadDerivesTopicUniqueKey proves raw and typed emits derive the same unique key
func TestEmitRawPayloadDerivesTopicUniqueKey(t *testing.T) {
	dispatcher := &runtimeTestDispatcher{}
	runtime := newTestGala(t, dispatcher)
	topic := registerUniqueTopic(t, runtime, "runtime.test.unique.raw")

	if _, err := runtime.EmitWithHeaders(context.Background(), topic.Name, runtimeTestPayload{Message: "loop-a"}, Headers{Kind: System.Kind()}); err != nil {
		t.Fatalf("unexpected typed emit error: %v", err)
	}

	encodedPayload, err := json.Marshal(runtimeTestPayload{Message: "loop-a"})
	if err != nil {
		t.Fatalf("failed to encode payload: %v", err)
	}

	if _, err := runtime.EmitWithHeaders(context.Background(), topic.Name, nil, Headers{Kind: System.Kind()}, WithRawPayload(encodedPayload)); err != nil {
		t.Fatalf("unexpected raw emit error: %v", err)
	}

	typedKey := dispatcher.envelopes[0].Headers.UniqueKey
	rawKey := dispatcher.envelopes[1].Headers.UniqueKey

	if typedKey != "key:loop-a" {
		t.Fatalf("typed UniqueKey = %q, want derived key", typedKey)
	}

	if rawKey != typedKey {
		t.Fatalf("raw UniqueKey = %q, want same key as typed emit %q", rawKey, typedKey)
	}
}

func TestEmitSkipUniqueKeySuppressesDerivation(t *testing.T) {
	dispatcher := &runtimeTestDispatcher{}
	runtime := newTestGala(t, dispatcher)
	topic := registerUniqueTopic(t, runtime, "runtime.test.unique.skip")

	if _, err := runtime.EmitWithHeaders(context.Background(), topic.Name, runtimeTestPayload{Message: "loop-a"}, Headers{SkipUniqueKey: true, Kind: System.Kind()}); err != nil {
		t.Fatalf("unexpected emit error: %v", err)
	}

	if got := dispatcher.envelopes[0].Headers.UniqueKey; got != "" {
		t.Fatalf("UniqueKey = %q, want empty for skipped derivation", got)
	}
}

func TestEmitExplicitUniqueKeyWins(t *testing.T) {
	dispatcher := &runtimeTestDispatcher{}
	runtime := newTestGala(t, dispatcher)
	topic := registerUniqueTopic(t, runtime, "runtime.test.unique.explicit")

	if _, err := runtime.EmitWithHeaders(context.Background(), topic.Name, runtimeTestPayload{Message: "loop-a"}, Headers{UniqueKey: "explicit", Kind: System.Kind()}); err != nil {
		t.Fatalf("unexpected emit error: %v", err)
	}

	if got := dispatcher.envelopes[0].Headers.UniqueKey; got != "explicit" {
		t.Fatalf("UniqueKey = %q, want explicit key preserved", got)
	}
}

// TestUniqueKeyEnforcedByRiver proves uniqueness at the database level with a real River
// backend: duplicate emits with the same derived key collapse to one live job, SkipUniqueKey
// bypasses the constraint, and a distinct key inserts freely
func TestUniqueKeyEnforcedByRiver(t *testing.T) {
	fixture := NewTestGala(t, WithTestStartWorkers(false))
	runtime := fixture.Gala

	topic := registerUniqueTopic(t, runtime, "runtime.test.unique.river")
	ctx := context.Background()

	countJobs := func(t *testing.T) int {
		t.Helper()

		count, err := runtime.CountActiveJobsWithMetadata(ctx, `{"topic":"runtime.test.unique.river"}`)
		if err != nil {
			t.Fatalf("counting jobs: %v", err)
		}

		return count
	}

	for range 2 {
		if _, err := runtime.EmitWithHeaders(ctx, topic.Name, runtimeTestPayload{Message: "loop-a"}, Headers{Kind: System.Kind()}); err != nil {
			t.Fatalf("unexpected emit error: %v", err)
		}
	}

	if got := countJobs(t); got != 1 {
		t.Fatalf("live jobs = %d, want duplicate emit collapsed to 1", got)
	}

	if _, err := runtime.EmitWithHeaders(ctx, topic.Name, runtimeTestPayload{Message: "loop-a"}, Headers{SkipUniqueKey: true, Kind: System.Kind()}); err != nil {
		t.Fatalf("unexpected emit error: %v", err)
	}

	if got := countJobs(t); got != 2 {
		t.Fatalf("live jobs = %d, want skip-key emit inserted alongside", got)
	}

	if _, err := runtime.EmitWithHeaders(ctx, topic.Name, runtimeTestPayload{Message: "loop-b"}, Headers{Kind: System.Kind()}); err != nil {
		t.Fatalf("unexpected emit error: %v", err)
	}

	if got := countJobs(t); got != 3 {
		t.Fatalf("live jobs = %d, want distinct key inserted", got)
	}
}

func TestDispatchArgsCarryUniqueKey(t *testing.T) {
	t.Parallel()

	args, err := newRiverDispatchArgs(Envelope{Headers: Headers{UniqueKey: "key:loop-a"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if args.UniqueKey != "key:loop-a" {
		t.Fatalf("UniqueKey = %q, want header key on args", args.UniqueKey)
	}
}

// capturingInsertClient records the insert opts passed to River
type capturingInsertClient struct {
	opts *river.InsertOpts
}

func (c *capturingInsertClient) InsertTx(ctx context.Context, _ pgx.Tx, args river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	return c.Insert(ctx, args, opts)
}

func (c *capturingInsertClient) Insert(_ context.Context, _ river.JobArgs, opts *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	c.opts = opts

	return &rivertype.JobInsertResult{Job: &rivertype.JobRow{ID: 1, State: rivertype.JobStateAvailable}}, nil
}

func TestUniqueOnceExtendsByStateToTerminal(t *testing.T) {
	t.Parallel()

	client := &capturingInsertClient{}
	runtime := newDispatchTestGala(client)

	if err := runtime.dispatchDurable(context.Background(), Envelope{Headers: Headers{Kind: System.Kind(), UniqueKey: "once", UniqueOnce: true}}); err != nil {
		t.Fatalf("unexpected dispatch error: %v", err)
	}

	states := map[rivertype.JobState]bool{}
	for _, state := range client.opts.UniqueOpts.ByState {
		states[state] = true
	}

	for _, want := range []rivertype.JobState{rivertype.JobStateCompleted, rivertype.JobStateCancelled, rivertype.JobStateDiscarded, rivertype.JobStateRunning} {
		if !states[want] {
			t.Fatalf("ByState missing %s with UniqueOnce set", want)
		}
	}

	if err := runtime.dispatchDurable(context.Background(), Envelope{Headers: Headers{Kind: System.Kind(), UniqueKey: "live-only"}}); err != nil {
		t.Fatalf("unexpected dispatch error: %v", err)
	}

	for _, state := range client.opts.UniqueOpts.ByState {
		if state == rivertype.JobStateCompleted {
			t.Fatal("ByState includes completed without UniqueOnce")
		}
	}
}

// TestListenedSuffixes covers the lookup of a namespace's listened topics
func TestListenedSuffixes(t *testing.T) {
	runtime, err := NewGala(context.Background(), Config{DispatchMode: DispatchModeInMemory})
	if err != nil {
		t.Fatalf("unexpected in-memory gala initialization error: %v", err)
	}

	t.Cleanup(func() {
		_ = runtime.Close()
	})

	namespace := NewKind("listened").Child("queues")
	handle := func(HandlerContext, runtimeTestPayload) error { return nil }

	if _, err := Register(runtime,
		Definition[runtimeTestPayload]{Topic: NamespacedTopic[runtimeTestPayload](namespace, "b"), Handle: handle},
		Definition[runtimeTestPayload]{Topic: NamespacedTopic[runtimeTestPayload](namespace, "a"), Handle: handle},
		Definition[runtimeTestPayload]{Topic: NamespacedTopic[runtimeTestPayload](NewKind("listened").Child("other"), "c"), Handle: handle},
	); err != nil {
		t.Fatalf("unexpected listener registration error: %v", err)
	}

	suffixes := runtime.ListenedSuffixes(namespace)
	if len(suffixes) != 2 || suffixes[0] != "a" || suffixes[1] != "b" {
		t.Fatalf("expected the namespace's listened suffixes in order, got %v", suffixes)
	}
}
