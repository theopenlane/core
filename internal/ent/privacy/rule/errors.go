package rule

import (
	"errors"
	"fmt"
)

var (
	ErrRequiredScopeNotSet = errors.New("the provided token does not have the required scopes for the request")
	// ErrFeaturesNotEnabled is returned when a mutation targets a schema whose modules the organization does not have
	ErrFeaturesNotEnabled = errors.New("features are not enabled")
	// ErrOAuthAppReadOnly is returned when an application with read-only access attempts a mutation
	ErrOAuthAppReadOnly = fmt.Errorf("%w: this application has read-only access", ErrRequiredScopeNotSet)
	// ErrOAuthAppNotAllowed is returned when an application attempts to access an object its schema protects from applications
	ErrOAuthAppNotAllowed = errors.New("applications are not allowed to access this object")
	// ErrOAuthAppScopeMissing is returned when a personal connection's scopes don't cover the object type
	ErrOAuthAppScopeMissing = fmt.Errorf("%w: this application was not granted access to this object", ErrRequiredScopeNotSet)
)
