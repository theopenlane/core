package config

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/theopenlane/core/v2/pkg/middleware/ratelimit"
)

func TestNewRatelimitTierDefaults(t *testing.T) {
	tiers := New().RatelimitTiers

	cases := []struct {
		name     string
		tier     ratelimit.Tier
		requests int64
	}{
		{name: "auth", tier: tiers.Auth, requests: authRatelimitRequests},
		{name: "email", tier: tiers.Email, requests: emailRatelimitRequests},
		{name: "authflow", tier: tiers.AuthFlow, requests: authFlowRatelimitRequests},
		{name: "publicstatic", tier: tiers.PublicStatic, requests: publicStaticRatelimitRequests},
		{name: "anonymous", tier: tiers.Anonymous, requests: anonymousRatelimitRequests},
		{name: "webhook", tier: tiers.Webhook, requests: webhookRatelimitRequests},
		{name: "graph", tier: tiers.Graph, requests: graphRatelimitRequests},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expected := ratelimit.Tier{Enabled: true, DryRun: true, Requests: tc.requests, Window: time.Minute, SendRetryAfterHeader: true}
			if tc.tier != expected {
				t.Fatalf("expected default tier %+v, got %+v", expected, tc.tier)
			}
		})
	}
}

func TestLoadRatelimitTierOverrides(t *testing.T) {
	t.Setenv("CORE_RATELIMITTIERS_AUTH_DRYRUN", "false")
	t.Setenv("CORE_RATELIMITTIERS_AUTH_REQUESTS", "25")
	t.Setenv("CORE_RATELIMITTIERS_PUBLICSTATIC_WINDOW", "30s")
	t.Setenv("CORE_RATELIMITTIERS_GRAPH_ENABLED", "false")
	t.Setenv("CORE_RATELIMITTIERS_GRAPH_FORWARDERSECRET", "graph-secret")
	t.Setenv("CORE_RATELIMITTIERS_GRAPH_SENDRETRYAFTERHEADER", "false")

	// point at a config file that does not exist so only defaults and the environment apply
	cfgFile := filepath.Join(t.TempDir(), "config.yaml")

	conf, err := Load(&cfgFile)
	if err != nil {
		t.Fatalf("unexpected error loading config: %v", err)
	}

	tiers := conf.RatelimitTiers

	if expected := (ratelimit.Tier{Enabled: true, DryRun: false, Requests: 25, Window: time.Minute, SendRetryAfterHeader: true}); tiers.Auth != expected {
		t.Fatalf("expected overridden auth tier %+v, got %+v", expected, tiers.Auth)
	}

	if expected := (ratelimit.Tier{Enabled: true, DryRun: true, Requests: publicStaticRatelimitRequests, Window: 30 * time.Second, SendRetryAfterHeader: true}); tiers.PublicStatic != expected {
		t.Fatalf("expected overridden publicstatic tier %+v, got %+v", expected, tiers.PublicStatic)
	}

	if expected := (ratelimit.Tier{Enabled: false, DryRun: true, Requests: graphRatelimitRequests, Window: time.Minute, ForwarderSecret: "graph-secret"}); tiers.Graph != expected {
		t.Fatalf("expected overridden graph tier %+v, got %+v", expected, tiers.Graph)
	}

	// tiers without overrides keep their defaults, including dry run
	if expected := (ratelimit.Tier{Enabled: true, DryRun: true, Requests: emailRatelimitRequests, Window: time.Minute, SendRetryAfterHeader: true}); tiers.Email != expected {
		t.Fatalf("expected default email tier %+v, got %+v", expected, tiers.Email)
	}
}
