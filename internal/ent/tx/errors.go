package tx

import "errors"

var (
	// ErrTxBegin indicates the transaction failed to start
	ErrTxBegin = errors.New("failed to begin transaction")
	// ErrTxCommit indicates the transaction failed to commit
	ErrTxCommit = errors.New("failed to commit transaction")
	// ErrNilClient is returned when no client is found
	ErrNilClient = errors.New("client is required")
)
