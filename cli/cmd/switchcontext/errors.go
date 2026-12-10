//go:build cli

package switchcontext

import "errors"

// ErrNoSessionIssued is returned when the switch succeeds but the server did not issue a session for the target organization
var ErrNoSessionIssued = errors.New("the server did not issue a session for the target organization")
