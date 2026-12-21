package ratelimit

import "time"

// Tier defines a single-window rate limiter applied to a named group of routes
type Tier struct {
	// Enabled activates the limiter for the group; a group with both Enabled and DryRun set to false installs no limiter
	Enabled bool `json:"enabled" koanf:"enabled" default:"true"`
	// DryRun logs rate limit decisions for the group without blocking requests
	DryRun bool `json:"dryrun" koanf:"dryrun" default:"true"`
	// Requests is the number of requests allowed within the window
	Requests int64 `json:"requests" koanf:"requests"`
	// Window is the duration of the sliding window
	Window time.Duration `json:"window" koanf:"window" default:"1m"`
	// ForwarderSecret is the shared secret a trusted forwarding proxy presents in X-Openlane-Forwarder-Secret for the group
	ForwarderSecret string `json:"forwardersecret" koanf:"forwardersecret" default:"" sensitive:"true"`
	// SendRetryAfterHeader toggles whether the Retry-After header is added when the group denies a request
	SendRetryAfterHeader bool `json:"sendretryafterheader" koanf:"sendretryafterheader" default:"true"`
}

// Config builds the limiter configuration for the tier from its own settings, keyed on the default client IP header precedence
func (t Tier) Config() *Config {
	return &Config{
		Enabled:              t.Enabled,
		Headers:              DefaultClientIPHeaders,
		ForwarderSecret:      t.ForwarderSecret,
		Options:              []RateOption{{Requests: t.Requests, Window: t.Window}},
		SendRetryAfterHeader: t.SendRetryAfterHeader,
		DryRun:               t.DryRun,
	}
}
