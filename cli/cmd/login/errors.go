//go:build cli

package login

import "errors"

// ErrNoSessionIssued is returned when 2FA validation succeeds but the server did not issue a session
var ErrNoSessionIssued = errors.New("2FA validation succeeded but the server did not issue a session")

// ErrAuthorizationDenied is returned when the user denies the login request in the browser
var ErrAuthorizationDenied = errors.New("login was denied in the browser")

// ErrAuthorizationTimeout is returned when the browser login is not completed in time
var ErrAuthorizationTimeout = errors.New("timed out waiting for the login to be approved in the browser")

// ErrAuthorizationFailed is returned when the browser login could not be completed
var ErrAuthorizationFailed = errors.New("browser login failed")

// ErrStateMismatch is returned when the state returned by the browser does not match the login request
var ErrStateMismatch = errors.New("state returned by the browser does not match the login request")
