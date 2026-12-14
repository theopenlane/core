package tx

import (
	"context"
	"fmt"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/pkg/middleware/transaction"
	"github.com/theopenlane/logx"
)

// AfterCommit runs fn after the transaction in ctx commits, or immediately when there is none
func AfterCommit(ctx context.Context, fn func()) {
	current := FromContext(ctx)
	if current == nil {
		fn()

		return
	}

	current.OnCommit(func(next generated.Committer) generated.Committer {
		return generated.CommitFunc(func(commitCtx context.Context, committed *generated.Tx) error {
			err := next.Commit(commitCtx, committed)
			if err == nil {
				fn()
			}

			return err
		})
	})
}

// FromContext returns the graphql or REST transaction in ctx, or nil
func FromContext(ctx context.Context) *generated.Tx {
	if current := generated.TxFromContext(ctx); current != nil {
		return current
	}

	return transaction.FromContext(ctx)
}

// TxError wraps a transaction error with a stage marker
type TxError struct { //nolint:revive
	// Stage represents the stage within the transaction the error occurs
	Stage error
	// Err is the error related to the stage
	Err error
}

// Error implements error
func (e *TxError) Error() string {
	return fmt.Sprintf("%s: %v", e.Stage, e.Err)
}

// Unwrap returns the underlying error
func (e *TxError) Unwrap() error {
	return e.Err
}

// Is reports whether the error matches the stage sentinel
func (e *TxError) Is(target error) bool {
	return target == e.Stage
}

// WithTx runs fn inside a transaction and ensures rollback on error
// fn receives a context carrying the transaction so mutation events are emitted after commit
func WithTx[T any](ctx context.Context, client *generated.Client, fn func(ctx context.Context, tx *generated.Tx) (T, error)) (T, error) {
	var zero T

	if existingTx := generated.TxFromContext(ctx); existingTx != nil {
		return fn(ctx, existingTx)
	}

	if client == nil {
		logx.FromContext(ctx).Error().Err(ErrNilClient).Msg("cannot begin transaction without ent client available")

		return zero, &TxError{Stage: ErrTxBegin, Err: ErrNilClient}
	}

	tx, err := client.Tx(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to create transactional client")

		return zero, &TxError{Stage: ErrTxBegin, Err: err}
	}

	committed := false
	defer func() {
		if committed {
			return
		}

		if rollbackErr := tx.Rollback(); rollbackErr != nil {
			logx.FromContext(ctx).Error().Err(rollbackErr).Msg("failed to rollback transaction")

		}
	}()

	result, err := fn(generated.NewTxContext(ctx, tx), tx)
	if err != nil {
		return zero, err
	}

	if err := tx.Commit(); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to commit transaction inside of WithTx helper")

		return zero, &TxError{Stage: ErrTxCommit, Err: err}
	}

	committed = true

	return result, nil
}
