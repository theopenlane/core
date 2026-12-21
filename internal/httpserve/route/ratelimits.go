package route

import (
	"github.com/theopenlane/core/v2/pkg/middleware/ratelimit"
)

// per-route limiter tiers, resolved from the router's configured rate limit settings when routes are registered
var (
	// authRateLimit is the strict tier for credential endpoints that are common brute-force targets (login, register, TOTP)
	authRateLimit *ratelimit.Config
	// emailRateLimit is the tier for endpoints that trigger outbound email, limiting mailbox-flooding abuse
	emailRateLimit *ratelimit.Config
	// authFlowRateLimit is the tier for OAuth/SSO/WebAuthn and token-mint flows that legitimate clients hit only a few times,
	// including the authenticated consent and approval steps of those flows
	authFlowRateLimit *ratelimit.Config
	// publicStaticRateLimit is the generous tier for public, cheap, cacheable endpoints (static assets, well-known, discovery)
	publicStaticRateLimit *ratelimit.Config
	// anonymousRateLimit is the tier for unauthenticated endpoints that serve visitors holding a link or token rather than a
	// login (share links, email subscriptions, trust center sessions)
	anonymousRateLimit *ratelimit.Config
	// webhookRateLimit is the tier for inbound provider webhooks, which arrive in bursts from a small set of provider addresses
	webhookRateLimit *ratelimit.Config
)
