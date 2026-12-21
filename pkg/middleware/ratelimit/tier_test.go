package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	echo "github.com/theopenlane/echox"
)

func TestTierConfig(t *testing.T) {
	t.Parallel()

	tier := Tier{Enabled: true, DryRun: true, Requests: 7, Window: time.Minute, ForwarderSecret: "forwarder-secret", SendRetryAfterHeader: true}

	conf := tier.Config()

	if conf.ForwarderSecret != tier.ForwarderSecret {
		t.Fatalf("expected ForwarderSecret to carry over from the tier, got %q", conf.ForwarderSecret)
	}

	if !conf.Enabled || !conf.DryRun {
		t.Fatalf("expected Enabled and DryRun to carry over from the tier, got enabled=%t dryrun=%t", conf.Enabled, conf.DryRun)
	}

	if len(conf.Options) != 1 || conf.Options[0].Requests != tier.Requests || conf.Options[0].Window != tier.Window {
		t.Fatalf("unexpected tier window: %+v", conf.Options)
	}

	if !slices.Equal(conf.Headers, DefaultClientIPHeaders) {
		t.Fatalf("expected the default client IP header precedence, got %v", conf.Headers)
	}

	if !conf.SendRetryAfterHeader {
		t.Fatalf("expected the tier config to send Retry-After")
	}

	tier.SendRetryAfterHeader = false

	if tier.Config().SendRetryAfterHeader {
		t.Fatalf("expected the tier config to follow the tier's Retry-After setting")
	}
}

func TestTierConfigDryRunToggle(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		dryRun   bool
		expected int
	}{
		{name: "dry run logs without blocking", dryRun: true, expected: http.StatusOK},
		{name: "enforcing blocks over the budget", dryRun: false, expected: http.StatusTooManyRequests},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tier := Tier{Enabled: true, DryRun: tc.dryRun, Requests: 1, Window: time.Minute}

			e := echo.New()
			e.GET("/", func(c echo.Context) error {
				return c.NoContent(http.StatusOK)
			}, RateLimiterWithConfig(tier.Config()))

			var rec *httptest.ResponseRecorder

			// the second request exceeds the single-request budget
			for range 2 {
				req := httptest.NewRequest(http.MethodGet, "/", nil)
				req.RemoteAddr = "192.0.2.10:4000"
				rec = httptest.NewRecorder()
				e.ServeHTTP(rec, req)
			}

			if rec.Code != tc.expected {
				t.Fatalf("expected status %d for the request over the budget, got %d", tc.expected, rec.Code)
			}
		})
	}
}
