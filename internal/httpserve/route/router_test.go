package route

import (
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	echo "github.com/theopenlane/echox"

	"github.com/theopenlane/core/v2/pkg/middleware/ratelimit"
)

func newTestRouter() *Router {
	return &Router{
		Echo: echo.New(),
		OAS:  &openapi3.T{Paths: openapi3.NewPaths()},
	}
}

func TestRateLimitedMiddlewares(t *testing.T) {
	base := []echo.MiddlewareFunc{func(next echo.HandlerFunc) echo.HandlerFunc { return next }}

	enabled := &ratelimit.Config{
		Enabled: true,
		Options: []ratelimit.RateOption{{Requests: 1, Window: time.Minute}},
	}
	dryRun := &ratelimit.Config{
		DryRun:  true,
		Options: []ratelimit.RateOption{{Requests: 1, Window: time.Minute}},
	}
	inactive := &ratelimit.Config{
		Options: []ratelimit.RateOption{{Requests: 1, Window: time.Minute}},
	}

	defaultLimit := []echo.MiddlewareFunc{ratelimit.RateLimiterWithConfig(enabled)}

	cases := []struct {
		name         string
		defaultLimit []echo.MiddlewareFunc
		limit        *ratelimit.Config
		expected     int
	}{
		{name: "no tier and no default leaves middleware untouched", limit: nil, expected: len(base)},
		{name: "no tier falls back to the default limiter", defaultLimit: defaultLimit, limit: nil, expected: len(base) + 1},
		{name: "inactive tier installs no limiter", limit: inactive, expected: len(base)},
		{name: "inactive tier does not fall back to the default limiter", defaultLimit: defaultLimit, limit: inactive, expected: len(base)},
		{name: "enabled tier prepends a limiter", limit: enabled, expected: len(base) + 1},
		{name: "dry-run tier prepends a limiter", limit: dryRun, expected: len(base) + 1},
		{name: "tier replaces the default limiter", defaultLimit: defaultLimit, limit: enabled, expected: len(base) + 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			router := &Router{DefaultRateLimit: tc.defaultLimit}

			got := router.rateLimitedMiddlewares(Config{Middlewares: base, RateLimit: tc.limit})
			if len(got) != tc.expected {
				t.Fatalf("expected %d middleware, got %d", tc.expected, len(got))
			}
		})
	}
}
