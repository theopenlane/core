//go:build cli

package sharelink

import "errors"

var (
	// ErrScenariosFailed is returned when at least one scenario check did not hold
	ErrScenariosFailed = errors.New("one or more share link scenarios failed")
	// ErrUnknownScenario is returned when a requested scenario does not exist
	ErrUnknownScenario = errors.New("unknown share link scenario")
	// ErrShareURLMissing is returned when a share link is created without its share url
	ErrShareURLMissing = errors.New("share link was created without a share url")
	// ErrFixtureNotUploaded is returned when the uploaded files do not line up with the generated test files
	ErrFixtureNotUploaded = errors.New("uploaded files do not match the generated test files")
)
