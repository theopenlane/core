package config

import "github.com/theopenlane/core/v2/pkg/middleware/ratelimit"

const (
	// authRatelimitRequests caps requests per window to sensitive credential endpoints that are brute-force targets
	authRatelimitRequests = int64(10)
	// emailRatelimitRequests caps requests per window to endpoints that trigger outbound email
	emailRatelimitRequests = int64(5)
	// authFlowRatelimitRequests caps requests per window to OAuth/SSO/WebAuthn and token-mint flows a legitimate client only hits a handful of times
	authFlowRatelimitRequests = int64(30)
	// publicStaticRatelimitRequests caps requests per window to public, cheap, cacheable endpoints (static assets, well-known, discovery)
	publicStaticRatelimitRequests = int64(120)
	// anonymousRatelimitRequests caps requests per window to unauthenticated endpoints reached with a link or token; sized to match
	// the public static budget because share link downloads fan out across these endpoints
	anonymousRatelimitRequests = int64(120)
	// webhookRatelimitRequests caps inbound provider webhook requests per window; sized generously since providers deliver
	// bursts of events from a small set of addresses
	webhookRatelimitRequests = int64(600)
	// graphRatelimitRequests caps GraphQL API requests per window; sized generously since a single UI interaction fans out across many queries
	graphRatelimitRequests = int64(1200)
)

// RatelimitTiers contains the rate limiter settings for each group of routes; every group is toggled and sized independently
type RatelimitTiers struct {
	// Auth is the strict tier for credential endpoints that are common brute-force targets (login, register, TOTP)
	Auth ratelimit.Tier `json:"auth" koanf:"auth"`
	// Email is the tier for endpoints that trigger outbound email, limiting mailbox-flooding abuse
	Email ratelimit.Tier `json:"email" koanf:"email"`
	// AuthFlow is the tier for OAuth/SSO/WebAuthn and token-mint flows that legitimate clients hit only a few times, including
	// the authenticated consent and approval steps of those flows
	AuthFlow ratelimit.Tier `json:"authflow" koanf:"authflow"`
	// PublicStatic is the generous tier for public, cheap, cacheable endpoints (static assets, well-known, discovery)
	PublicStatic ratelimit.Tier `json:"publicstatic" koanf:"publicstatic"`
	// Anonymous is the tier for unauthenticated endpoints that serve visitors holding a link or token rather than a login
	// (share links, email subscriptions, trust center sessions)
	Anonymous ratelimit.Tier `json:"anonymous" koanf:"anonymous"`
	// Webhook is the tier for inbound provider webhooks, which arrive in bursts from a small set of provider addresses
	Webhook ratelimit.Tier `json:"webhook" koanf:"webhook"`
	// Graph is the tier for the GraphQL endpoints, applied ahead of authentication and resolver work
	Graph ratelimit.Tier `json:"graph" koanf:"graph"`
}

// applyDefaultRequests sets the request budget of each tier; the budgets differ per tier so they cannot be
// expressed as a default struct tag on the shared tier type
func (t *RatelimitTiers) applyDefaultRequests() {
	t.Auth.Requests = authRatelimitRequests
	t.Email.Requests = emailRatelimitRequests
	t.AuthFlow.Requests = authFlowRatelimitRequests
	t.PublicStatic.Requests = publicStaticRatelimitRequests
	t.Anonymous.Requests = anonymousRatelimitRequests
	t.Webhook.Requests = webhookRatelimitRequests
	t.Graph.Requests = graphRatelimitRequests
}
