package main

import "errors"

// ErrUnexpectedStatus is returned when an upstream list does not respond with 200
var ErrUnexpectedStatus = errors.New("unexpected response status")
