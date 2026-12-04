package enrichment

import (
	"slices"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"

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

// listener runs one enricher for the ingest completed envelopes of its schema
type listener[Row, Record any] struct {
	// opts carries the enricher's name, schema and limits
	opts Options
	// build creates the enricher from the runtime services
	build func(services types.RuntimeServices) Enricher[Row, Record]
	// enricher is built when the listener registers
	enricher Enricher[Row, Record]
}

// register builds the enricher and subscribes it to ingest completed envelopes
func (l *listener[Row, Record]) register(g *gala.Gala, services types.RuntimeServices) ([]gala.ListenerID, error) {
	l.enricher = l.build(services)

	return gala.Register(g, gala.Definition[operations.IngestCompletedEnvelope]{
		Topic:  operations.IngestCompletedTopic,
		Handle: l.handle,
	})
}

// handle enriches the installation's rows when the completed run ingests the enricher's schema
func (l *listener[Row, Record]) handle(hc gala.HandlerContext, envelope operations.IngestCompletedEnvelope) error {
	if !slices.Contains(envelope.Schemas, l.opts.Schema) {
		return nil
	}

	integrationID := types.IntegrationSourceFrom(envelope.OperationContext).IntegrationID
	if integrationID == "" {
		return nil
	}

	ctx := auth.EnsureIntegrationCaller(hc.Context, envelope.OwnerID)

	result, err := Run(ctx, l.enricher, l.opts, integrationID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("enricher", l.opts.Name).Msg("enrichment: run failed")

		return err
	}

	logx.FromContext(ctx).Info().Str("enricher", l.opts.Name).Int("considered", result.Considered).Int("updated", result.Updated).Int("lookups", result.Lookups).Int("deferred", result.Deferred).Msg("enrichment: run completed")

	return nil
}
