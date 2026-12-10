package enrichment

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/riverqueue/river/rivertype"
	"github.com/theopenlane/utils/jsonx"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/v2/internal/integrations/operations"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// errTestPage is the error the failing test enricher returns from Page
var errTestPage = errors.New("page unavailable")

// failingPageEnricher is a test enricher whose Page always fails
type failingPageEnricher struct {
	*testEnricher
}

// Page fails every call
func (e *failingPageEnricher) Page(context.Context, string, string, int) ([]*testRow, error) {
	return nil, errTestPage
}

// testListenerEnricher returns an enricher with one row the source can fill
func testListenerEnricher() *testEnricher {
	return &testEnricher{
		rows:   []*testRow{{ID: "1", Key: "A"}},
		source: map[string]string{"A": "alpha"},
	}
}

// testListener returns a listener running the enricher with the test options
func testListener(enricher Enricher[*testRow, string]) *listener[*testRow, string] {
	return &listener[*testRow, string]{opts: testOptions().withDefaults(), enricher: enricher}
}

// testIngestOutput encodes an ingest result that persisted a record of the schemas
func testIngestOutput(t *testing.T, schemas ...string) json.RawMessage {
	t.Helper()

	raw, err := jsonx.ToRawMessage(operations.IngestResult{Attempted: 1, Persisted: 1, Schemas: schemas})
	assert.NilError(t, err)

	return raw
}

// testOutcome returns a completed outcome for the integration with the output
func testOutcome(t *testing.T, integrationID string, output json.RawMessage) gala.Outcome {
	t.Helper()

	oc := gala.OperationContext{OwnerID: "org-1"}
	assert.NilError(t, gala.SetAttributes(&oc, types.IntegrationSource{IntegrationID: integrationID}))

	return gala.Outcome{
		Topic:            gala.TopicName("test.operation"),
		State:            rivertype.JobStateCompleted,
		Output:           output,
		OperationContext: oc,
	}
}

func TestRequestForSkipsOutcomes(t *testing.T) {
	cases := []struct {
		name    string
		outcome func(t *testing.T) gala.Outcome
	}{
		{
			name: "cancelled",
			outcome: func(t *testing.T) gala.Outcome {
				outcome := testOutcome(t, "int-1", testIngestOutput(t, "Test"))
				outcome.State = rivertype.JobStateCancelled

				return outcome
			},
		},
		{
			name: "discarded",
			outcome: func(t *testing.T) gala.Outcome {
				outcome := testOutcome(t, "int-1", testIngestOutput(t, "Test"))
				outcome.State = rivertype.JobStateDiscarded

				return outcome
			},
		},
		{
			name: "empty output",
			outcome: func(t *testing.T) gala.Outcome {
				return testOutcome(t, "int-1", nil)
			},
		},
		{
			name: "null output",
			outcome: func(t *testing.T) gala.Outcome {
				return testOutcome(t, "int-1", json.RawMessage(`null`))
			},
		},
		{
			name: "output is not an ingest result",
			outcome: func(t *testing.T) gala.Outcome {
				return testOutcome(t, "int-1", json.RawMessage(`["Test"]`))
			},
		},
		{
			name: "output is another operation's response",
			outcome: func(t *testing.T) gala.Outcome {
				return testOutcome(t, "int-1", json.RawMessage(`{"status":"ok"}`))
			},
		},
		{
			name: "other schema",
			outcome: func(t *testing.T) gala.Outcome {
				return testOutcome(t, "int-1", testIngestOutput(t, "Other"))
			},
		},
		{
			name: "no integration",
			outcome: func(t *testing.T) gala.Outcome {
				return testOutcome(t, "", testIngestOutput(t, "Test"))
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := testListener(testListenerEnricher()).requestFor(tc.outcome(t))

			assert.Check(t, !ok)
		})
	}
}

func TestRequestForIngestedSchema(t *testing.T) {
	request, ok := testListener(testListenerEnricher()).requestFor(testOutcome(t, "int-1", testIngestOutput(t, "Other", "Test")))

	assert.Assert(t, ok)
	assert.Check(t, is.DeepEqual(Request{IntegrationID: "int-1", OwnerID: "org-1"}, request))
}

func TestRequestForSkipsWhenNothingPersisted(t *testing.T) {
	output, err := jsonx.ToRawMessage(operations.IngestResult{Attempted: 1, Schemas: []string{"Test"}})
	assert.NilError(t, err)

	_, ok := testListener(testListenerEnricher()).requestFor(testOutcome(t, "int-1", output))

	assert.Check(t, !ok)
}

func TestHandleRequestEnriches(t *testing.T) {
	enricher := testListenerEnricher()

	err := testListener(enricher).handleRequest(gala.HandlerContext{Context: context.Background()}, Request{IntegrationID: "int-1", OwnerID: "org-1"})
	assert.NilError(t, err)

	assert.Check(t, is.DeepEqual([]string{"A"}, enricher.lookups))
	assert.Check(t, is.Equal("alpha", enricher.rows[0].Value))
}

func TestHandleRequestReturnsRunError(t *testing.T) {
	enricher := &failingPageEnricher{testEnricher: testListenerEnricher()}

	err := testListener(enricher).handleRequest(gala.HandlerContext{Context: context.Background()}, Request{IntegrationID: "int-1", OwnerID: "org-1"})
	assert.Check(t, is.ErrorIs(err, errTestPage))
}

// testServices is the runtime services a listener registers against, listing the operation topics
type testServices struct {
	types.RuntimeServices
	// topics are the topics the operations ingesting each schema are handled on
	topics map[string][]gala.TopicName
}

// OperationTopics returns the topics listed for the schema
func (s testServices) OperationTopics(schema string) []gala.TopicName {
	return s.topics[schema]
}

// testOperation is the payload of the operation event the registered listener test emits
type testOperation struct {
	// Name identifies the operation
	Name string `json:"name"`
}

func TestRegisteredListenerEnrichesAfterAnOperationIngestsItsSchema(t *testing.T) {
	g, err := gala.NewGala(context.Background(), gala.Config{DispatchMode: gala.DispatchModeInMemory})
	assert.NilError(t, err)

	t.Cleanup(func() { _ = g.Close() })

	operation := gala.NamespacedTopic[testOperation](gala.IntegrationRun, "test.enrichment.operation")
	output := testIngestOutput(t, "Test")

	_, err = gala.Register(g, gala.Definition[testOperation]{
		Topic: operation,
		HandleOutput: func(gala.HandlerContext, testOperation) (json.RawMessage, error) {
			return output, nil
		},
	})
	assert.NilError(t, err)

	enricher := testListenerEnricher()

	registration := Listener(testOptions(), func(types.RuntimeServices) Enricher[*testRow, string] { return enricher })

	_, err = registration.Register(g, testServices{topics: map[string][]gala.TopicName{testOptions().Schema: {operation.Name}}})
	assert.NilError(t, err)

	ctx := gala.WithOperationContext(context.Background(), testOutcome(t, "int-1", nil).OperationContext)

	_, err = g.EmitWithHeaders(ctx, operation.Name, testOperation{Name: "sync"}, gala.Headers{})
	assert.NilError(t, err)
	assert.NilError(t, g.WaitIdle(context.Background()))

	assert.Check(t, is.DeepEqual([]string{"A"}, enricher.lookups))
	assert.Check(t, is.Equal("alpha", enricher.rows[0].Value))
}
