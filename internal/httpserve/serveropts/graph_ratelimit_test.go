package serveropts

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/echox/middleware/clientip"

	coreconfig "github.com/theopenlane/core/v2/config"
	serverconfig "github.com/theopenlane/core/v2/internal/httpserve/config"
	"github.com/theopenlane/core/v2/pkg/middleware/ratelimit"
)

// testGraphRequests is the request budget given to the graph tier under test
const testGraphRequests = int64(20)

func TestWithGraphRateLimiterEnforcesAheadOfGraphMiddleware(t *testing.T) {
	t.Parallel()

	// a downstream marker stands in for the real graph middleware (auth, etc.) so we can prove the limiter runs first
	var downstreamCalls int

	marker := func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			downstreamCalls++

			return next(c)
		}
	}

	so := &ServerOptions{Config: serverconfig.Config{Settings: coreconfig.Config{
		RatelimitTiers: coreconfig.RatelimitTiers{
			Graph: ratelimit.Tier{Enabled: true, Requests: testGraphRequests, Window: time.Minute, SendRetryAfterHeader: true},
		},
	}}}
	so.Config.GraphMiddleware = append(so.Config.GraphMiddleware, marker)

	WithGraphRateLimiter().apply(so)

	if len(so.Config.GraphMiddleware) != 2 {
		t.Fatalf("expected the limiter to be added ahead of existing graph middleware, got %d entries", len(so.Config.GraphMiddleware))
	}

	e := echo.New()
	grp := e.Group("", so.Config.GraphMiddleware...)
	grp.POST("/query", func(c echo.Context) error {
		return c.NoContent(http.StatusOK)
	})

	// vary RemoteAddr while holding CF-Connecting-IP constant: if the limiter keyed on RemoteAddr it would never trip,
	// so tripping here proves it keys on CF-Connecting-IP
	request := func(cfIP string, i int) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/query", nil)
		req.RemoteAddr = fmt.Sprintf("203.0.113.%d:5000", i%250)

		if cfIP != "" {
			req.Header.Set(clientip.HeaderCFConnectingIP, cfIP)
		}

		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)

		return rec
	}

	limit := int(testGraphRequests)

	for i := range limit {
		if code := request("198.51.100.7", i).Code; code != http.StatusOK {
			t.Fatalf("expected request %d under the limit to succeed, got %d", i+1, code)
		}
	}

	blocked := request("198.51.100.7", limit)
	if blocked.Code != http.StatusTooManyRequests {
		t.Fatalf("expected request over the limit to be rate limited, got %d", blocked.Code)
	}

	if blocked.Header().Get(echo.HeaderRetryAfter) == "" {
		t.Fatalf("expected Retry-After header on the rate limited graph response")
	}

	// the limiter must short-circuit ahead of the downstream graph middleware: it ran for every allowed request but not the blocked one
	if downstreamCalls != limit {
		t.Fatalf("expected downstream middleware to run %d times, got %d", limit, downstreamCalls)
	}

	// a distinct client (different CF-Connecting-IP) is its own bucket and unaffected
	if code := request("198.51.100.8", 0).Code; code != http.StatusOK {
		t.Fatalf("expected a distinct CF-Connecting-IP to be unaffected, got %d", code)
	}

	// with no CF-Connecting-IP header the limiter falls back to RemoteAddr, an independent bucket
	noCF := httptest.NewRequest(http.MethodPost, "/query", nil)
	noCF.RemoteAddr = "192.0.2.77:9000"
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, noCF)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected RemoteAddr-keyed fallback request to succeed, got %d", rec.Code)
	}
}

func TestWithGraphRateLimiterFollowsGraphTier(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		tier     ratelimit.Tier
		expected int
	}{
		{name: "inactive tier installs no limiter", tier: ratelimit.Tier{}, expected: 0},
		{name: "enabled tier installs a limiter", tier: ratelimit.Tier{Enabled: true}, expected: 1},
		{name: "dry-run tier installs a limiter", tier: ratelimit.Tier{DryRun: true}, expected: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			// the default limiter is enabled in every case to prove the graph limiter follows only its own tier
			so := &ServerOptions{Config: serverconfig.Config{Settings: coreconfig.Config{
				Ratelimit:      ratelimit.Config{Enabled: true},
				RatelimitTiers: coreconfig.RatelimitTiers{Graph: tc.tier},
			}}}

			WithGraphRateLimiter().apply(so)

			if len(so.Config.GraphMiddleware) != tc.expected {
				t.Fatalf("expected %d graph middleware, got %d", tc.expected, len(so.Config.GraphMiddleware))
			}
		})
	}
}

func TestWithRateLimiterKeepsDefaultOutOfGlobalMiddleware(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		conf     ratelimit.Config
		expected int
	}{
		{name: "inactive default installs no limiter", conf: ratelimit.Config{}, expected: 0},
		{name: "enabled default installs a limiter", conf: ratelimit.Config{Enabled: true}, expected: 1},
		{name: "dry-run default installs a limiter", conf: ratelimit.Config{DryRun: true}, expected: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			so := &ServerOptions{Config: serverconfig.Config{Settings: coreconfig.Config{Ratelimit: tc.conf}}}

			WithRateLimiter().apply(so)

			if len(so.Config.DefaultRateLimit) != tc.expected {
				t.Fatalf("expected %d default rate limiters, got %d", tc.expected, len(so.Config.DefaultRateLimit))
			}

			// the default limiter must never run on every request, or tiered routes would be checked twice
			if len(so.Config.DefaultMiddleware) != 0 {
				t.Fatalf("expected no server-wide middleware from the default limiter, got %d", len(so.Config.DefaultMiddleware))
			}
		})
	}
}
