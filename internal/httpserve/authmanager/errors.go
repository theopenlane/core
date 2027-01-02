package authmanager

import "errors"

// ErrUserNotActive is returned when a session is requested for a user whose status is not active
var ErrUserNotActive = errors.New("user is not active")
