package gala

import (
	"context"
	"errors"

	"github.com/samber/lo"
	"github.com/theopenlane/logx"
)

// inMemoryLastAttempt is true because in-process dispatch never retries
const inMemoryLastAttempt = true

func newInMemoryGala(config Config) (*Gala, error) {
	g := &Gala{}
	if err := g.initialize(DispatchModeInMemory); err != nil {
		return nil, err
	}

	g.inMemoryPool = NewPool(
		WithWorkers(config.WorkerCount),
		WithPoolName("gala-in-memory-dispatch"),
	)

	return g, nil
}

// dispatchInMemory submits the envelope to the in-memory pool, dispatching inline when no
// pool is configured
func (g *Gala) dispatchInMemory(ctx context.Context, envelope Envelope) error {
	run := func() error {
		ended, err := g.dispatchEnvelope(ctx, envelope, inMemoryLastAttempt)

		return errors.Join(append([]error{err}, lo.Map(ended, func(next Envelope, _ int) error {
			return g.dispatchInMemory(ctx, next)
		})...)...)
	}

	if g.inMemoryPool == nil {
		return run()
	}

	g.inMemoryPool.Submit(func() {
		if err := run(); err != nil {
			logx.FromContext(ctx).Warn().Err(err).Str("event_id", string(envelope.ID)).Str("topic", string(envelope.Topic)).Msg("gala in-memory listener dispatch failed")
		}
	})

	return nil
}
