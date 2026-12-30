package main

import "errors"

// ErrUnexpectedTypeName is returned when an analyzed type name has no package qualifier
var ErrUnexpectedTypeName = errors.New("unexpected type name")

// ErrExpressionTooLong is returned when the route inventory expression exceeds the Cloudflare rule expression limit
var ErrExpressionTooLong = errors.New("route inventory expression exceeds the cloudflare rule expression limit")
