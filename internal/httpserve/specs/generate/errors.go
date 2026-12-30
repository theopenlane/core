package main

import "errors"

// ErrExpressionTooLong is returned when the route inventory expression exceeds the Cloudflare rule expression limit
var ErrExpressionTooLong = errors.New("route inventory expression exceeds the cloudflare rule expression limit")
