package enrichment

import (
	"context"
	"slices"

	"github.com/riverqueue/river/rivertype"
	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/jsonx"

	"github.com/theopenlane/core/v2/internal/integrations/operations"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/gala"
)

// Listener registers an enricher to run after any definition's run ingests its schema, building the enricher from the
// runtime services once the listener registers
func Listener[Row, Record any](opts Options, build func(services types.RuntimeServices) Enricher[Row, Record]) types.GalaListenerRegistration {
	l := &listener[Row, Record]{opts: opts.withDefaults(), build: build}

	return types.GalaListenerRegistration{
		Name:     l.opts.Name,
		Register: l.register,
	}
}

// Request asks for one installation's rows to be enriched
type Request struct {
	// IntegrationID is the installation whose rows are enriched
	IntegrationID string `json:"integrationId"`
	// OwnerID is the organization that owns the installation
	OwnerID string `json:"ownerId"`
}

// requestTopics namespaces the enrichment requests, one topic per enricher
var requestTopics = gala.IntegrationRun.At("integration.enrichment")

// listener runs one enricher for the installations whose operations ingested its schema
type listener[Row, Record any] struct {
	// opts carries the enricher's name, schema and limits
	opts Options
	// build creates the enricher from the runtime services
	build func(services types.RuntimeServices) Enricher[Row, Record]
	// enricher is built when the listener registers
	enricher Enricher[Row, Record]
	// gala emits the enrichment requests
	gala *gala.Gala
}

// requestTopic is the topic the enricher's requests are handled on; a request for an installation that already has one
// waiting or running is skipped, since one run covers all of the installation's rows
func (l *listener[Row, Record]) requestTopic() gala.Topic[Request] {
	return gala.NamespacedTopic(requestTopics, l.opts.Name, gala.WithUniqueKey(func(request Request) string {
		return requestTopics.Key(l.opts.Name, request.IntegrationID)
	}))
}

// register builds the enricher, subscribes it to the outcomes that call for a run on the topics of the operations
// ingesting its schema, and handles its own requests
func (l *listener[Row, Record]) register(g *gala.Gala, services types.RuntimeServices) ([]gala.ListenerID, error) {
	l.enricher = l.build(services)
	l.gala = g

	definitions := lo.Map(services.OperationTopics(l.opts.Schema), func(topic gala.TopicName, _ int) gala.Registration {
		return gala.Definition[gala.Outcome]{
			Topic: gala.OutcomeOf(topic),
			Name:  l.opts.Name,
			Gate: func(_ context.Context, outcome gala.Outcome) bool {
				_, ok := l.requestFor(outcome)

				return ok
			},
			Handle: l.handleOutcome,
		}
	})

	definitions = append(definitions, gala.Definition[Request]{
		Topic:  l.requestTopic(),
		Name:   l.opts.Name,
		Handle: l.handleRequest,
	})

	return gala.Register(g, definitions...)
}

// requestFor is the enrichment request an outcome calls for, none unless a completed operation of an installation
// ingested the enricher's schema and persisted records
func (l *listener[Row, Record]) requestFor(outcome gala.Outcome) (Request, bool) {
	if outcome.State != rivertype.JobStateCompleted || jsonx.IsEmptyRawMessage(outcome.Output) {
		return Request{}, false
	}

	ingested, err := jsonx.Decode[operations.IngestResult](outcome.Output)
	if err != nil || !slices.Contains(ingested.Schemas, l.opts.Schema) || ingested.Persisted == 0 {
		return Request{}, false
	}

	integrationID := types.IntegrationSourceFrom(outcome.OperationContext).IntegrationID

	return Request{IntegrationID: integrationID, OwnerID: outcome.OperationContext.OwnerID}, integrationID != ""
}

// handleOutcome requests an enrichment run when the outcome calls for one
func (l *listener[Row, Record]) handleOutcome(hc gala.HandlerContext, outcome gala.Outcome) error {
	request, ok := l.requestFor(outcome)
	if !ok {
		return nil
	}

	_, err := l.gala.EmitWithHeaders(hc.Context, l.requestTopic().Name, request, gala.Headers{})

	return err
}

// handleRequest enriches the installation's rows
func (l *listener[Row, Record]) handleRequest(hc gala.HandlerContext, request Request) error {
	ctx := auth.EnsureIntegrationCaller(hc.Context, request.OwnerID)

	logx.FromContext(ctx).Warn().Str("enricher", l.opts.Name).Str("integration_id", request.IntegrationID).Msg("enrichment: run started")

	result, err := Run(ctx, l.enricher, l.opts, request.IntegrationID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("enricher", l.opts.Name).Msg("enrichment: run failed")

		return err
	}

	logx.FromContext(ctx).Warn().Str("enricher", l.opts.Name).Str("integration_id", request.IntegrationID).Int("considered", result.Considered).Int("updated", result.Updated).Int("lookups", result.Lookups).Int("deferred", result.Deferred).Msg("enrichment: run completed")

	return nil
}
