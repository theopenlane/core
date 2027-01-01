package config

import (
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"reflect"

	"strings"
	"time"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env/v2"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
	"github.com/mcuadros/go-defaults"
	"github.com/rs/zerolog/log"

	"github.com/theopenlane/entx"
	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/iam/sessions"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/iam/totp"
	"github.com/theopenlane/riverboat/pkg/riverqueue"
	"github.com/theopenlane/utils/cache"

	"github.com/theopenlane/core/v2/internal/ent/entconfig"
	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/catalog"
	"github.com/theopenlane/core/v2/internal/oauthserver"
	"github.com/theopenlane/core/v2/internal/workflows"
	"github.com/theopenlane/core/v2/pkg/entitlements"
	"github.com/theopenlane/core/v2/pkg/middleware/cachecontrol"
	"github.com/theopenlane/core/v2/pkg/middleware/cors"
	"github.com/theopenlane/core/v2/pkg/middleware/csrf"
	"github.com/theopenlane/core/v2/pkg/middleware/mime"
	"github.com/theopenlane/core/v2/pkg/middleware/ratelimit"
	"github.com/theopenlane/core/v2/pkg/middleware/secure"
	"github.com/theopenlane/core/v2/pkg/objects/storage"
	"github.com/theopenlane/core/v2/pkg/shortlinks"
)

const (
	stripeWebhookSecretSegmentLimit = 3
	envVarPrefix                    = "CORE_"
)

// Config contains the configuration for the core server
type Config struct {
	// Domain provides a global domain value for other modules to inherit
	Domain string `json:"domain" koanf:"domain" default:""`
	// RefreshInterval determines how often to reload the config
	RefreshInterval time.Duration `json:"refreshinterval" koanf:"refreshinterval" default:"10m"`
	// Server contains the echo server settings
	Server Server `json:"server" koanf:"server"`
	// EntConfig contains the ent configuration used by the ent middleware
	EntConfig entconfig.Config `json:"entconfig" koanf:"entconfig"`
	// Auth contains the authentication token settings and provider(s)
	Auth Auth `json:"auth" koanf:"auth"`
	// Authz contains the authorization settings for fine grained access control
	Authz fgax.Config `json:"authz" koanf:"authz"`
	// DB contains the database configuration for the ent client
	DB entx.Config `json:"db" koanf:"db"`
	// JobQueue contains the configuration for the job queue (river) client
	JobQueue riverqueue.Config `json:"jobqueue" koanf:"jobqueue"`
	// Redis contains the redis configuration for the key-value store
	Redis cache.Config `json:"redis" koanf:"redis"`
	// Sessions config for user sessions and cookies
	Sessions sessions.Config `json:"sessions" koanf:"sessions"`
	// TOTP contains the configuration for the TOTP provider
	TOTP totp.Config `json:"totp" koanf:"totp"`
	// Ratelimit contains the configuration for the default rate limiter applied to routes that do not belong to a rate limit tier
	Ratelimit ratelimit.Config `json:"ratelimit" koanf:"ratelimit"`
	// RatelimitUnmatched contains the rate limiter configuration applied only to requests that do not match a registered route
	RatelimitUnmatched ratelimit.Config `json:"ratelimitunmatched" koanf:"ratelimitunmatched"`
	// RatelimitTiers contains the rate limiter settings applied to each group of routes
	RatelimitTiers RatelimitTiers `json:"ratelimittiers" koanf:"ratelimittiers"`
	// ObjectStorage contains the configuration for the object storage backend
	ObjectStorage storage.ProviderConfig `json:"objectstorage" koanf:"objectstorage"`
	// Entitlements contains the configuration for the entitlements service
	Entitlements entitlements.Config `json:"subscription" koanf:"subscription"`
	// Keywatcher contains the configuration for the key watcher that manages JWT signing keys
	Keywatcher KeyWatcher `json:"keywatcher" koanf:"keywatcher"`
	// Integrations contains operator-level credentials for all v2 integration definitions
	Integrations catalog.Config `json:"integrations" koanf:"integrations"`
	// Workflows contains the configuration for the workflows engine
	Workflows workflows.Config `json:"workflows" koanf:"workflows"`
	// Gala contains the configuration for the durable event runtime
	Gala Gala `json:"gala" koanf:"gala"`
	// Cloudflare contains configuration for Cloudflare integration
	Cloudflare handlers.CloudflareConfig `json:"cloudflare" koanf:"cloudflare"`
	// Shortlinks contains configuration for the URL shortening service
	Shortlinks shortlinks.Config `json:"shortlinks" koanf:"shortlinks"`
	// StorageLinks contains configuration for signed download and share link URLs served by the storage worker
	StorageLinks storage.LinksConfig `json:"storagelinks" koanf:"storagelinks"`
	// Backfill contains configuration for one-time startup data backfill routines
	Backfill Backfill `json:"backfill" koanf:"backfill"`
}

// Backfill configures one-time startup data backfill routines that populate fields introduced by recent
// migrations for organizations and memberships that pre-date them
type Backfill struct {
	// Enabled runs the backfill routines on server startup, this only setups up the main job, all configured backfills will run based on their settings
	Enabled bool `json:"enabled" koanf:"enabled" default:"false"`
}

// Gala configures the durable event runtime that carries mutation events and integration operations
type Gala struct {
	// Enabled starts the gala runtime and its queue workers
	Enabled bool `json:"enabled" koanf:"enabled" default:"false"`
	// WorkerCount sets the queue worker concurrency
	WorkerCount int `json:"workercount" koanf:"workercount" default:"10"`
	// MaxRetries sets the max attempts for a gala dispatch job
	MaxRetries int `json:"maxretries" koanf:"maxretries" default:"5"`
	// QueueName is the queue used for durable gala dispatch jobs
	QueueName string `json:"queuename" koanf:"queuename" default:"events"`
}

// Server settings for the echo server
type Server struct {
	// Debug enables debug mode for the server, set via the command line flag
	Debug bool `json:"-" koanf:"-" default:"false"`
	// Pretty enables pretty logging output, defaults to json format, set via the command line flag
	Pretty bool `json:"-" koanf:"-" default:"false"`
	// Dev enables echo's dev mode options
	Dev bool `json:"dev" koanf:"dev" default:"false"`
	// Listen sets the listen address to serve the echo server on
	Listen string `json:"listen" koanf:"listen" jsonschema:"required" default:":17608"`
	// MetricsPort sets the port for the metrics endpoint
	MetricsPort string `json:"metricsport" koanf:"metricsport" default:":17609"`
	// ShutdownDelay sets how long the server keeps serving after a shutdown signal before draining
	ShutdownDelay time.Duration `json:"shutdowndelay" koanf:"shutdowndelay" default:"0s"`
	// ShutdownGracePeriod sets the grace period for in flight requests before shutting down
	ShutdownGracePeriod time.Duration `json:"shutdowngraceperiod" koanf:"shutdowngraceperiod" default:"10s"`
	// ReadTimeout sets the maximum duration for reading the entire request including the body
	ReadTimeout time.Duration `json:"readtimeout" koanf:"readtimeout" default:"0s"`
	// WriteTimeout sets the maximum duration before timing out writes of the response
	WriteTimeout time.Duration `json:"writetimeout" koanf:"writetimeout" default:"0s"`
	// IdleTimeout sets the maximum amount of time to wait for the next request when keep-alives are enabled
	IdleTimeout time.Duration `json:"idletimeout" koanf:"idletimeout" default:"620s"`
	// ReadHeaderTimeout sets the amount of time allowed to read request headers
	ReadHeaderTimeout time.Duration `json:"readheadertimeout" koanf:"readheadertimeout" default:"2s"`
	// TLS contains the tls configuration settings
	TLS TLS `json:"tls" koanf:"tls"`
	// CORS contains settings to allow cross origin settings and insecure cookies
	CORS cors.Config `json:"cors" koanf:"cors"`
	// Secure contains settings for the secure middleware
	Secure secure.Config `json:"secure" koanf:"secure"`
	// CacheControl contains settings for the cache control middleware
	CacheControl cachecontrol.Config `json:"cachecontrol" koanf:"cachecontrol"`
	// Mime contains settings for the mime middleware
	Mime mime.Config `json:"mime" koanf:"mime"`
	// GraphPool contains settings for the goroutine pool used by the graph resolvers
	GraphPool PoolConfig `json:"graphpool" koanf:"graphpool"`
	// EnableGraphExtensions enables the graph extensions for the graph resolvers
	EnableGraphExtensions bool `json:"enablegraphextensions" koanf:"enablegraphextensions" default:"true"`
	// EnableGraphSubscriptions enables graphql subscriptions to the server using websockets or sse
	EnableGraphSubscriptions bool `json:"enablegraphsubscriptions" koanf:"enablegraphsubscriptions" default:"false"`
	// ComplexityLimit sets the maximum complexity allowed for a query
	ComplexityLimit int `json:"complexitylimit" koanf:"complexitylimit" default:"100"`
	// MaxResultLimit sets the maximum number of results allowed for a query
	MaxResultLimit int `json:"maxresultlimit" koanf:"maxresultlimit" default:"100"`
	// CSRFProtection enables CSRF protection for the server
	CSRFProtection csrf.Config `json:"csrfprotection" koanf:"csrfprotection"`
	// SecretManagerSecret is the name of the GCP Secret Manager secret containing the JWT signing key
	SecretManagerSecret string `json:"secretmanager" koanf:"secretmanager" default:"" sensitive:"true"`
	// DefaultTrustCenterDomain is the default domain to use for the trust center if no custom domain is set
	DefaultTrustCenterDomain string `json:"defaulttrustcenterdomain" koanf:"defaulttrustcenterdomain" default:"trust.theopenlane.net"`
	// TrustCenterCnameTarget is the cname target for the trust center
	// Used for mapping the vanity domains to the trust centers
	TrustCenterCnameTarget string `json:"trustcentercnametarget" koanf:"trustcentercnametarget" default:"cname.openlane-dns.com"`
	// AssessmentCnameTarget is the cname target for the assessment domains.
	// Used for mapping vanity domains for questionnaires
	AssessmentCnameTarget string `json:"assessmentcnametarget" koanf:"assessmentcnametarget" default:""`
	// ShareLinkCnameTarget is the cname target for the share link domains
	ShareLinkCnameTarget string `json:"sharelinkcnametarget" koanf:"sharelinkcnametarget" default:"cname.openlane-dns.com"`
	// TrustCenterPreviewDomain is the domain trust center preview hostnames are created under
	TrustCenterPreviewDomain string `json:"trustcenterpreviewdomain" koanf:"trustcenterpreviewdomain" default:""`
	// TrustCenterCacheRefreshSecret is the shared secret sent in the X-Openlane-Cache-Refresh header on trust center
	// cache refresh requests so the trust center frontend can authenticate forced-fresh renders; no header is sent when empty
	TrustCenterCacheRefreshSecret string `json:"trustcentercacherefreshsecret" koanf:"trustcentercacherefreshsecret" default:"" sensitive:"true"`
	// TrustCenterWorkerTrustEnabled requires the trust center worker secret alongside trust center credentials
	TrustCenterWorkerTrustEnabled bool `json:"trustcenterworkertrustenabled" koanf:"trustcenterworkertrustenabled" default:"false"`
	// TrustCenterWorkerTrustSecret is the secret the trust center worker presents with trust center credentials
	TrustCenterWorkerTrustSecret string `json:"trustcenterworkertrustsecret" koanf:"trustcenterworkertrustsecret" default:"" sensitive:"true"`
	// TrustCenterAllowlistBucket is the cloudflare R2 bucket the trust center allowlist is written to; not written when empty
	TrustCenterAllowlistBucket string `json:"trustcenterallowlistbucket" koanf:"trustcenterallowlistbucket" default:""`
	// TrustCenterAccessEventsQueueID is the cloudflare queue id for access events, unset disables recording
	TrustCenterAccessEventsQueueID string `json:"trustcenteraccesseventsqueueid" koanf:"trustcenteraccesseventsqueueid" default:""`
	// NotificationLookbackDays is the number of days of read notifications to pull when starting a notification subscription
	// Unread notifications are always pulled regardless of this setting
	NotificationLookbackDays int `json:"notificationlookbackdays" koanf:"notificationlookbackdays" default:"30"`
}

// KeyWatcher contains settings for the key watcher that manages JWT signing keys
type KeyWatcher struct {
	// Enabled indicates whether the key watcher is enabled
	Enabled bool `json:"enabled" koanf:"enabled" default:"false"`
	// KeyDir is the path to the directory containing PEM keys for JWT signing
	KeyDir string `json:"keydir" koanf:"keydir" default:"./keys"`
}

// Auth settings including oauth2 providers and token configuration
type Auth struct {
	// Enabled authentication on the server, not recommended to disable
	Enabled bool `json:"enabled" koanf:"enabled" default:"true"`
	// Token contains the token config settings for the issued tokens
	Token tokens.Config `json:"token" koanf:"token" jsonschema:"required" alias:"tokenconfig"`
	// SupportedProviders are the supported oauth providers that have been configured
	SupportedProviders []string `json:"supportedproviders" koanf:"supportedproviders"`
	// Providers contains supported oauth2 providers configuration
	Providers handlers.OauthProviderConfig `json:"providers" koanf:"providers"`
	// SupportAccess contains the configuration for the Openlane support access flow
	SupportAccess handlers.SupportAccessConfig `json:"supportaccess" koanf:"supportaccess"`
	// OAuthServer contains the configuration for the OAuth authorization server third-party apps connect through
	OAuthServer oauthserver.Config `json:"oauthserver" koanf:"oauthserver"`
}

// TLS settings for the server for secure connections
type TLS struct {
	// Config contains the tls.Config settings
	Config *tls.Config `json:"-" koanf:"-" jsonschema:"-"`
	// Enabled turns on TLS settings for the server
	Enabled bool `json:"enabled" koanf:"enabled" default:"false"`
	// CertFile location for the TLS server
	CertFile string `json:"certfile" koanf:"certfile" default:"server.crt"`
	// CertKey file location for the TLS server
	CertKey string `json:"certkey" koanf:"certkey" default:"server.key"`
	// AutoCert generates the cert with letsencrypt, this does not work on localhost
	AutoCert bool `json:"autocert" koanf:"autocert" default:"false"`
}

// PoolConfig contains the settings for the goroutine pool
type PoolConfig struct {
	// MaxWorkers is the maximum number of workers in the pool
	MaxWorkers int `json:"maxworkers" koanf:"maxworkers" default:"100"`
}

var (
	defaultConfigFilePath         = "./config/.config.yaml"
	ErrStripeWebhookVersionsMatch = errors.New("subscription.stripewebhookapiversion must differ from subscription.stripewebhookdiscardapiversion")
	// ErrWorkflowsRequireGala is returned when workflows are enabled without the gala runtime
	ErrWorkflowsRequireGala = errors.New("workflows enabled without gala runtime: enable gala or disable workflows")
)

// Option configures the Config
type Option func(*Config)

// New creates a Config with the supplied options applied
func New(opts ...Option) *Config {
	cfg := &Config{}
	defaults.SetDefaults(cfg)
	cfg.RatelimitTiers.applyDefaultRequests()

	for _, opt := range opts {
		opt(cfg)
	}

	return cfg
}

// WithDomain sets a global domain value
func WithDomain(domain string) Option {
	return func(c *Config) {
		c.Domain = domain
	}
}

// applyDomainOverrides sets related domain values when unset
func (c *Config) applyDomainOverrides() {
	if c.Domain == "" {
		return
	}

	applyDomain(reflect.ValueOf(c).Elem(), c.Domain)
}

// applyDomain recursively applies the domain to all fields that are tagged with `domain:"inherit"`
// It also handles domain prefixes and suffixes if specified in the struct tags
func applyDomain(v reflect.Value, domain string) {
	if !v.IsValid() {
		return
	}

	switch v.Kind() {
	case reflect.Pointer:
		// If it's a pointer, dereference and recurse
		if !v.IsNil() {
			applyDomain(v.Elem(), domain)
		}
	case reflect.Struct:
		// Iterate over all struct fields
		for i := 0; i < v.NumField(); i++ {
			f := v.Field(i)
			sf := v.Type().Field(i)

			// Skip unexported fields
			if sf.PkgPath != "" {
				continue
			}

			// Handle domain inheritance with prefix and suffix support
			if sf.Tag.Get("domain") == "inherit" && f.CanSet() && f.String() == "" {
				domainValue := domain

				// Apply domain prefix if specified
				if prefix := sf.Tag.Get("domainPrefix"); prefix != "" {
					// Handle multiple prefixes for slices of strings
					if f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.String {
						prefixes := strings.Split(prefix, ",")

						var values []reflect.Value

						// Build slice values with prefix + domain
						for _, p := range prefixes {
							values = append(values, reflect.ValueOf(strings.TrimSpace(p)+"."+domain))
						}

						slice := reflect.MakeSlice(f.Type(), len(values), len(values))

						for i, val := range values {
							slice.Index(i).Set(val)
						}

						f.Set(slice)

						continue
					}
					// For string fields, just prepend prefix
					domainValue = prefix + "." + domain
				}

				// Apply domain suffix if specified
				if suffix := sf.Tag.Get("domainSuffix"); suffix != "" {
					domainValue += suffix
				}

				// Set the string field value
				if f.Kind() == reflect.String {
					f.SetString(domainValue)
				}

				continue
			}
			// Recurse into nested structs and pointers
			applyDomain(f, domain)
		}
	}
}

// Load is responsible for loading the configuration from a YAML file and environment variables.
// If the `cfgFile` is empty or nil, it sets the default configuration file path.
// Config settings are taken from default values, then from the config file, and finally from environment
// the later overwriting the former.
func Load(cfgFile *string) (*Config, error) {
	k := koanf.New(".")

	if cfgFile == nil || *cfgFile == "" {
		*cfgFile = defaultConfigFilePath
	}

	if _, err := os.Stat(*cfgFile); err != nil {
		if os.IsNotExist(err) {
			log.Warn().Err(err).Msg("config file not found, proceeding with default configuration")
		}
	}

	// parse yaml config
	if err := k.Load(file.Provider(*cfgFile), yaml.Parser()); err != nil {
		// if it's an  unmarshal errors, panic now instead of continuing
		if strings.Contains(err.Error(), "yaml: unmarshal errors") {
			log.Fatal().Err(err).Msg("failed to unmarshal config file - ensure the .config.yaml is valid")
		} else {
			log.Warn().Err(err).Msg("failed to load config file - ensure the .config.yaml is present and valid or use environment variables to set the configuration")
		}
	}

	// load env vars
	if err := k.Load(env.Provider(".", env.Opt{
		Prefix: envVarPrefix,
		TransformFunc: func(key, v string) (string, any) {
			key = strings.ToLower(strings.TrimPrefix(key, envVarPrefix))
			key = strings.ReplaceAll(key, "_", ".")

			if strings.HasPrefix(key, "subscription.stripewebhooksecrets.") {
				segments := strings.Split(key, ".")
				if len(segments) > stripeWebhookSecretSegmentLimit {
					version := strings.Join(segments[2:], "-")
					key = strings.Join([]string{segments[0], segments[1], version}, ".")
				}
			}

			if strings.Contains(v, ",") {
				return key, strings.Split(v, ",")
			}

			return key, v
		},
	}), nil); err != nil {
		log.Warn().Err(err).Msg("failed to load env vars, some settings may not be applied")
	}

	// unmarshal the config with both yaml and env vars loaded
	conf := New()
	if err := k.Unmarshal("", &conf); err != nil {
		log.Fatal().Err(err).Msg("failed to unmarshal config")
	}

	conf.applyDomainOverrides()

	if err := conf.validate(); err != nil {
		return nil, err
	}

	return conf, nil
}

// validate performs cross-field validation on the loaded configuration
func (c *Config) validate() error {
	ent := c.Entitlements

	if ent.StripeWebhookAPIVersion != "" &&
		ent.StripeWebhookDiscardAPIVersion != "" &&
		ent.StripeWebhookAPIVersion == ent.StripeWebhookDiscardAPIVersion {
		return fmt.Errorf("subscription.stripewebhookapiversion (%s) must differ from subscription.stripewebhookdiscardapiversion: %w", ent.StripeWebhookAPIVersion, ErrStripeWebhookVersionsMatch)
	}

	if c.Workflows.Enabled && !c.Gala.Enabled {
		return ErrWorkflowsRequireGala
	}

	return nil
}
