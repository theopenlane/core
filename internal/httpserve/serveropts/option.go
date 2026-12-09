package serveropts

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/rs/zerolog/log"
	echoprometheus "github.com/theopenlane/echo-prometheus"
	echo "github.com/theopenlane/echox"

	"github.com/theopenlane/entx"
	"github.com/theopenlane/iam/fgax"
	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/iam/providers/webauthn"
	"github.com/theopenlane/iam/sessions"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/iam/totp"
	"github.com/theopenlane/riverboat/pkg/riverqueue"
	"github.com/theopenlane/utils/cache"
	"github.com/theopenlane/utils/ulids"

	"github.com/theopenlane/echox/middleware/echocontext"

	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/historygenerated"
	"github.com/theopenlane/core/v2/internal/graphapi"
	graphapihistory "github.com/theopenlane/core/v2/internal/graphapi/history"
	"github.com/theopenlane/core/v2/internal/httpserve/config"
	"github.com/theopenlane/core/v2/internal/httpserve/server"
	"github.com/theopenlane/core/v2/internal/objects/resolver"
	"github.com/theopenlane/core/v2/internal/objects/validators"
	"github.com/theopenlane/core/v2/internal/workflows/engine"
	"github.com/theopenlane/core/v2/pkg/entitlements"
	authmw "github.com/theopenlane/core/v2/pkg/middleware/auth"
	"github.com/theopenlane/core/v2/pkg/middleware/cachecontrol"
	"github.com/theopenlane/core/v2/pkg/middleware/cors"
	"github.com/theopenlane/core/v2/pkg/middleware/csrf"
	"github.com/theopenlane/core/v2/pkg/middleware/impersonation"
	"github.com/theopenlane/core/v2/pkg/middleware/ratelimit"
	"github.com/theopenlane/core/v2/pkg/middleware/secure"
	"github.com/theopenlane/core/v2/pkg/objects/storage"
	"github.com/theopenlane/core/v2/pkg/shortlinks"
	"github.com/theopenlane/core/v2/pkg/summarizer"
	"github.com/theopenlane/core/v2/pkg/urlx"
)

type ServerOption interface {
	apply(*ServerOptions)
}

type applyFunc struct {
	applyInternal func(*ServerOptions)
}

func (fso *applyFunc) apply(s *ServerOptions) {
	fso.applyInternal(s)
}

func newApplyFunc(apply func(option *ServerOptions)) *applyFunc {
	return &applyFunc{
		applyInternal: apply,
	}
}

// WithConfigProvider supplies the config for the server
func WithConfigProvider(cfgProvider config.Provider) ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		s.ConfigProvider = cfgProvider
	})
}

// WithHTTPS sets up TLS config settings for the server
func WithHTTPS() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if !s.Config.Settings.Server.TLS.Enabled {
			// this is set to enabled by WithServer
			// if TLS is not enabled, move on
			return
		}

		s.Config.WithTLSDefaults()

		if !s.Config.Settings.Server.TLS.AutoCert {
			s.Config.WithTLSCerts(s.Config.Settings.Server.TLS.CertFile, s.Config.Settings.Server.TLS.CertKey)
		}
	})
}

// WithGeneratedKeys will generate a public/private key pair
// that can be used for jwt signing.
// This should only be used in a development environment
func WithGeneratedKeys() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		privFileName := "private_key.pem"

		// generate a new private key if one doesn't exist
		if _, err := os.Stat(privFileName); err != nil {
			// Generate a new Ed25519 key pair
			publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
			if err != nil {
				log.Panic().Err(err).Msg("Error generating Ed25519 key pair")
			}

			// Marshal private key to PKCS#8 format expected by token loader
			privateKeyDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
			if err != nil {
				log.Panic().Err(err).Msg("Error marshaling Ed25519 private key")
			}

			// Marshal public key to PKIX format so both key blocks are available
			publicKeyDER, err := x509.MarshalPKIXPublicKey(publicKey)
			if err != nil {
				log.Panic().Err(err).Msg("Error marshaling Ed25519 public key")
			}

			privateKeyPEM := &pem.Block{
				Type:  "PRIVATE KEY",
				Bytes: privateKeyDER,
			}

			publicKeyPEM := &pem.Block{
				Type:  "PUBLIC KEY",
				Bytes: publicKeyDER,
			}

			privateKeyFile, err := os.Create(privFileName)
			if err != nil {
				log.Panic().Err(err).Msg("Error creating private key file")
			}

			if err := pem.Encode(privateKeyFile, privateKeyPEM); err != nil {
				log.Panic().Err(err).Msg("unable to encode private key pem on startup")
			}

			if err := pem.Encode(privateKeyFile, publicKeyPEM); err != nil {
				log.Panic().Err(err).Msg("unable to encode public key pem on startup")
			}

			privateKeyFile.Close()
		}

		keys := map[string]string{}

		// check if kid was passed in
		kidPriv := s.Config.Settings.Auth.Token.KID

		// if we didn't get a kid in the settings, assign one
		if kidPriv == "" {
			kidPriv = ulids.New().String()
		}

		keys[kidPriv] = fmt.Sprintf("%v", privFileName)

		s.Config.Settings.Auth.Token.Keys = keys
	})
}

// WithTokenManager sets up the token manager for the server
func WithTokenManager() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		// Setup token manager
		tm, err := tokens.New(s.Config.Settings.Auth.Token)
		if err != nil {
			log.Panic().Err(err).Msg("Error creating token manager")
		}

		s.Config.Handler.TokenManager = tm
	})
}

// WithAuth supplies the authn and jwt config for the server
func WithAuth() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		// add oauth providers for social login and integrations
		s.Config.Handler.OauthProvider = s.Config.Settings.Auth.Providers
		s.Config.Handler.ConsoleURL = s.Config.Settings.EntConfig.Notifications.ConsoleURL

		// add auth middleware
		opts := getAuthOptions(s)

		if !s.Config.Handler.TokenManager.RevocationEnabled() {
			log.Warn().Msg("token revocation is inoperative: no Redis blacklist configured; logout and token or user revocation will not invalidate issued JWTs")
		}

		conf := authmw.NewAuthOptions(opts...)
		s.Config.Handler.AuthOptions = &conf

		s.Config.Handler.WebAuthn = webauthn.NewWithConfig(s.Config.Settings.Auth.Providers.Webauthn)

		impersonationMW := impersonation.New(s.Config.Handler.TokenManager, s.Config.Handler.SupportAccessConfig.SubjectID, s.Config.Handler.SupportAccessConfig.DisplayName)
		s.Config.GraphMiddleware = append(s.Config.GraphMiddleware, impersonationMW.Process, authmw.Authenticate(&conf), impersonation.SystemAdminUserContextMiddleware(), authmw.BlockNonTrustCenterAnonymous())
		s.Config.Handler.AuthMiddleware = append(s.Config.Handler.AuthMiddleware, authmw.Authenticate(&conf))
	})
}

// getAuthOptions builds the auth options for the server based on the config so it can be used for both the auth middleware as well as websocket init payloads
func getAuthOptions(s *ServerOptions) []authmw.Option {
	skipperFunc := func(c echo.Context) bool {
		return authmw.AuthenticateSkipperFuncForImpersonation(c)
	}

	if s.Config.Settings.Server.EnableGraphSubscriptions {
		skipperFunc = func(c echo.Context) bool {
			return authmw.AuthenticateSkipperFuncForImpersonation(c) ||
				authmw.AuthenticateSkipperFuncForWebsockets(c)
		}
	}

	opts := []authmw.Option{
		authmw.WithAudience(s.Config.Settings.Auth.Token.Audience),
		authmw.WithIssuer(s.Config.Settings.Auth.Token.Issuer),
		authmw.WithJWKSEndpoint(s.Config.Settings.Auth.Token.JWKSEndpoint),
		authmw.WithDBClient(s.Config.Handler.DBClient),
		authmw.WithCookieConfig(s.Config.SessionConfig.CookieConfig),
		authmw.WithAllowAnonymous(true),
		authmw.WithSkipperFunc(skipperFunc),
		authmw.WithSupportIdentity(s.Config.Handler.SupportAccessConfig.SubjectID, s.Config.Handler.SupportAccessConfig.DisplayName, s.Config.Handler.SupportAccessConfig.Email),
	}

	opts = append(opts, authmw.WithOAuthTokenIssuer(s.Config.Handler.OAuthTokens, s.Config.Handler.OAuthServerConfig.APIResource()))

	if s.Config.Handler.RedisClient != nil {
		opts = append(opts, authmw.WithRedisClient(s.Config.Handler.RedisClient))
		// share a single Redis-backed blacklist between the token manager (used for refresh
		// verification and impersonation) and the request-path JWKS validator, so revocations
		// written on logout are honored on every subsequent request
		blacklist := tokens.NewRedisTokenBlacklist(s.Config.Handler.RedisClient, s.Config.Settings.Auth.Token.Redis.BlacklistPrefix)
		s.Config.Handler.TokenManager.WithBlacklist(blacklist)
		opts = append(opts, authmw.WithBlacklist(blacklist))
	}

	return opts
}

// WithReadyChecks adds readiness checks to the server
func WithReadyChecks(c *entx.EntClientConfig, f *fgax.Client, r *redis.Client, j riverqueue.JobClient) ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		// Always add a check to the primary db connection
		s.Config.Handler.AddReadinessCheck("db_primary", entx.Healthcheck(c.GetPrimaryDB()))

		// Check the connection to the job queue
		jc := j.(*riverqueue.Client)
		s.Config.Handler.AddReadinessCheck(("job_queue"), riverqueue.Healthcheck(jc))

		// Check the secondary db, if enabled
		if s.Config.Settings.DB.MultiWrite {
			s.Config.Handler.AddReadinessCheck("db_secondary", entx.Healthcheck(c.GetSecondaryDB()))
		}

		// Check the connection to openFGA, if enabled
		if s.Config.Settings.Authz.Enabled {
			s.Config.Handler.AddReadinessCheck("fga", fgax.Healthcheck(*f))
		}

		// Check the connection to redis, if enabled
		if s.Config.Settings.Redis.Enabled {
			s.Config.Handler.AddReadinessCheck("redis", cache.Healthcheck(r))
		}
	})
}

// WithGraphRoute adds the graph handler to the server
func WithGraphRoute(srv *server.Server, c *ent.Client) ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		// only pass the redis client through to subscriptions when redis itself is enabled
		var subscriptionRedisClient *redis.Client
		if s.Config.Settings.Redis.Enabled {
			subscriptionRedisClient = s.Config.Handler.RedisClient
		}

		log.Debug().
			Bool("subscriptions_enabled", s.Config.Settings.Server.EnableGraphSubscriptions).
			Bool("redis_enabled", s.Config.Settings.Redis.Enabled).
			Bool("redis_client_set", subscriptionRedisClient != nil).
			Msg("graphsubscriptions: server bootstrap config")

		// Setup Graph API Handlers
		r := graphapi.NewResolver(c, s.Config.StorageService).
			WithExtensions(s.Config.Settings.Server.EnableGraphExtensions).
			WithDevelopment(s.Config.Settings.Server.Dev).
			WithComplexityLimitConfig(s.Config.Settings.Server.ComplexityLimit).
			WithMaxResultLimit(s.Config.Settings.Server.MaxResultLimit).
			WithWorkflowsConfig(s.Config.Settings.Workflows).
			WithTrustCenterCnameTarget(s.Config.Settings.Server.TrustCenterCnameTarget).
			WithTrustCenterPreviewZoneID(s.Config.Settings.Server.TrustCenterPreviewZoneID).
			WithAssessmentCnameTarget(s.Config.Settings.Server.AssessmentCnameTarget).
			WithTrustCenterDefaultDomain(s.Config.Settings.Server.DefaultTrustCenterDomain).
			WithSubscriptions(s.Config.Settings.Server.EnableGraphSubscriptions, subscriptionRedisClient).
			WithAllowedOrigins(s.Config.Settings.Server.CORS.AllowOrigins).
			WithAuthOptions(s.Config.Handler.AuthOptions).
			WithNotificationLookbackDays(s.Config.Settings.Server.NotificationLookbackDays)

		if rt := s.Config.Handler.IntegrationsRuntime; rt != nil {
			r = r.WithIntegrationsRuntime(rt)
		}

		// add pool to the resolver to manage the number of goroutines
		r.WithPool(
			s.Config.Settings.Server.GraphPool.MaxWorkers,
		)

		handler := r.Handler()

		// Add Graph Handler
		srv.AddHandler(handler)
	})
}

// WithGraphRoute adds the graph handler to the server
func WithHistoryGraphRoute(srv *server.Server, c *historygenerated.Client) ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		// Setup Graph API Handlers
		r := graphapihistory.NewResolver(c).
			WithExtensions(s.Config.Settings.Server.EnableGraphExtensions).
			WithDevelopment(s.Config.Settings.Server.Dev).
			WithComplexityLimitConfig(s.Config.Settings.Server.ComplexityLimit).
			WithMaxResultLimit(s.Config.Settings.Server.MaxResultLimit)

		// add pool to the resolver to manage the number of goroutines
		r.WithPool(
			s.Config.Settings.Server.GraphPool.MaxWorkers,
		)

		handler := r.Handler()

		// Add Graph Handler
		srv.AddHandler(handler)
	})
}

// WithMiddleware adds the middleware to the server
func WithMiddleware() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		// Initialize middleware if null
		if s.Config.DefaultMiddleware == nil {
			s.Config.DefaultMiddleware = []echo.MiddlewareFunc{}
		}

		// default middleware
		s.Config.DefaultMiddleware = append(s.Config.DefaultMiddleware,
			echoprometheus.MetricsMiddleware(),           // add prometheus metrics
			echocontext.EchoContextToContextMiddleware(), // adds echo context to parent
		)
	})
}

// WithDefaultTrustCenterDomain sets up the default trust center domain for the server
func WithDefaultTrustCenterDomain() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		s.Config.Handler.DefaultTrustCenterDomain = s.Config.Settings.Server.DefaultTrustCenterDomain
	})
}

// WithSessionManager sets up the default session manager with a 10 minute ttl
// with persistence to redis
func WithSessionManager(rc *redis.Client) ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		cc := sessions.DefaultCookieConfig

		// In order for things to work in dev mode with localhost
		// we need to se the debug cookie config
		if s.Config.Settings.Server.Dev {
			cc = sessions.DebugOnlyCookieConfig
		} else {
			cc.Name = sessions.DefaultCookieName
		}

		if s.Config.Settings.Sessions.MaxAge > 0 {
			cc.MaxAge = s.Config.Settings.Sessions.MaxAge
		}

		if s.Config.Settings.Sessions.Domain != "" {
			cc.Domain = s.Config.Settings.Sessions.Domain
		}

		cc.HTTPOnly = s.Config.Settings.Sessions.HTTPOnly
		cc.Secure = s.Config.Settings.Sessions.Secure

		if s.Config.Settings.Sessions.SameSite != "" {
			switch strings.ToLower(s.Config.Settings.Sessions.SameSite) {
			case "lax":
				cc.SameSite = http.SameSiteLaxMode
			case "strict":
				cc.SameSite = http.SameSiteStrictMode
			case "none":
				cc.SameSite = http.SameSiteNoneMode
			default:
				cc.SameSite = http.SameSiteDefaultMode
			}
		}

		sm := sessions.NewCookieStore[map[string]any](cc,
			[]byte(s.Config.Settings.Sessions.SigningKey),
			[]byte(s.Config.Settings.Sessions.EncryptionKey),
		)

		// add session middleware, this has to be added after the authMiddleware so we have the user id
		// when we get to the session. this is also added here so its only added to the graph routes
		// REST routes are expected to add the session middleware, as required
		sessionConfig := sessions.NewSessionConfig(
			sm,
			sessions.WithPersistence(rc),
			sessions.WithSkipperFunc(authmw.SessionSkipperFunc),
			sessions.WithFallbackUserID(authmw.SessionFallbackUserID),
			sessions.WithAbsoluteTimeout(s.Config.Settings.Sessions.AbsoluteTimeout),
			sessions.WithRenewalInterval(s.Config.Settings.Sessions.RenewalInterval),
			sessions.WithRenewalGrace(s.Config.Settings.Sessions.RenewalGrace),
		)

		// set cookie config to be used
		sessionConfig.CookieConfig = cc

		// Add redis client to Handlers Config
		s.Config.Handler.RedisClient = rc

		// Make the cookie session store available
		// to graph and REST endpoints
		s.Config.Handler.SessionConfig = &sessionConfig
		s.Config.SessionConfig = &sessionConfig
	})
}

// WithSessionMiddleware sets up the session middleware for the server
func WithSessionMiddleware() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		// add session middleware, this has to be added after the authMiddleware
		s.Config.GraphMiddleware = append(s.Config.GraphMiddleware,
			sessions.LoadAndSaveWithConfig(*s.Config.SessionConfig),
		)
	})
}

// WithOTP sets up the OTP provider
func WithOTP() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if s.Config.Settings.TOTP.Enabled {
			if s.Config.Settings.TOTP.Secret == "" {
				s.Config.Settings.TOTP.Secret = ulids.New().String()
			}

			opts := []totp.ConfigOption{
				totp.WithCodeLength(s.Config.Settings.TOTP.CodeLength),
				totp.WithIssuer(s.Config.Settings.TOTP.Issuer),
				totp.WithSecret(totp.Secret{
					Version: 0,
					Key:     s.Config.Settings.TOTP.Secret,
				}),
				totp.WithRecoveryCodeLength(s.Config.Settings.TOTP.RecoveryCodeLength),
				totp.WithRecoveryCodeCount(s.Config.Settings.TOTP.RecoveryCodeCount),
				totp.WithMaxFailedAttempts(s.Config.Settings.TOTP.MaxFailedAttempts),
				totp.WithFailureWindow(s.Config.Settings.TOTP.FailureWindow),
			}

			// append redis client if enabled
			if s.Config.Settings.TOTP.WithRedis {
				opts = append(opts, totp.WithRedis(s.Config.Handler.RedisClient))
			}

			// setup new opt manager
			otpMan := totp.NewOTP(
				opts...,
			)

			s.Config.Handler.OTPManager = &totp.Client{
				Manager: otpMan,
			}
		}
	})
}

// WithRateLimiter sets up the global and unmatched-route rate limiters for the server
func WithRateLimiter() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if s.Config.Settings.Ratelimit.Enabled || s.Config.Settings.Ratelimit.DryRun {
			s.Config.DefaultMiddleware = append(s.Config.DefaultMiddleware, ratelimit.RateLimiterWithConfig(&s.Config.Settings.Ratelimit))
		}

		if s.Config.Settings.RatelimitUnmatched.Enabled || s.Config.Settings.RatelimitUnmatched.DryRun {
			s.Config.DefaultMiddleware = append(s.Config.DefaultMiddleware, ratelimit.UnmatchedRouteLimiterWithConfig(&s.Config.Settings.RatelimitUnmatched))
		}
	})
}

const (
	// graphRateLimitRequests caps GraphQL API requests per window; sized generously since a single UI interaction fans out across many queries
	graphRateLimitRequests = int64(1200)
	// graphRateLimitWindow is the sliding window applied to the GraphQL rate limiter
	graphRateLimitWindow = time.Minute
)

// graphRateLimitConfig builds the dedicated limiter applied to the GraphQL endpoints, keyed on the real client IP
// (Cloudflare's CF-Connecting-IP, falling back to the socket peer) to match the other per-route limiters
func graphRateLimitConfig(cfg ratelimit.Config) *ratelimit.Config {
	return &ratelimit.Config{
		Enabled:              cfg.Enabled,
		Headers:              ratelimit.DefaultClientIPHeaders,
		ForwarderSecret:      cfg.ForwarderSecret,
		Options:              []ratelimit.RateOption{{Requests: graphRateLimitRequests, Window: graphRateLimitWindow}},
		SendRetryAfterHeader: cfg.SendRetryAfterHeader,
		DryRun:               cfg.DryRun,
	}
}

// WithGraphRateLimiter prepends a dedicated rate limiter to the GraphQL middleware chain so the primary API surface is
// throttled ahead of authentication and resolver work
func WithGraphRateLimiter() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if s.Config.Settings.Ratelimit.Enabled || s.Config.Settings.Ratelimit.DryRun {
			limiter := ratelimit.RateLimiterWithConfig(graphRateLimitConfig(s.Config.Settings.Ratelimit))
			s.Config.GraphMiddleware = append([]echo.MiddlewareFunc{limiter}, s.Config.GraphMiddleware...)
		}
	})
}

// WithSecureMW sets up the secure middleware for the server
func WithSecureMW() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if s.Config.Settings.Server.Secure.Enabled {
			s.Config.DefaultMiddleware = append(s.Config.DefaultMiddleware, secure.Secure(&s.Config.Settings.Server.Secure))
		}
	})
}

// WithCacheHeaders sets up the cache control headers for the server
func WithCacheHeaders() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if s.Config.Settings.Server.CacheControl.Enabled {
			cacheConfig := s.Config.Settings.Server.CacheControl
			s.Config.DefaultMiddleware = append(s.Config.DefaultMiddleware, cachecontrol.NewWithConfig(cacheConfig))
		}
	})
}

// WithCORS sets up the CORS middleware for the server
func WithCORS() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if s.Config.Settings.Server.CORS.Enabled {
			s.Config.DefaultMiddleware = append(s.Config.DefaultMiddleware, cors.MustNew(s.Config.Settings.Server.CORS.AllowOrigins))
		}
	})
}

// WithObjectStorage sets up the object storage for the server
func WithObjectStorage() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		cfg := s.Config.Settings.ObjectStorage
		authTokenCfg := s.Config.Settings.Auth.Token

		// Create StorageService with resolver and cp using runtime config
		storageService, err := resolver.NewServiceFromConfig(cfg,
			resolver.WithPresignConfig(func() *tokens.TokenManager {
				return s.Config.Handler.TokenManager
			}, authTokenCfg.Issuer, authTokenCfg.Audience),
			resolver.WithLinksConfig(s.Config.Settings.StorageLinks),
		)
		if err != nil {
			log.Fatal().Err(err).Msg("failed to initialize object storage")
		}

		s.Config.Handler.ForwarderSecret = s.Config.Settings.StorageLinks.ForwarderSecret

		// Store in config for access
		s.Config.StorageService = storageService
		s.Config.Handler.ObjectStore = storageService

		// Strict availability check for providers with ensureAvailable=true
		strictErrs := validators.ValidateAvailabilityByProvider(context.Background(), cfg, true)
		if len(strictErrs) > 0 {
			log.Fatal().Err(errors.Join(strictErrs...)).Msg("object storage availability check failed")
		}

		// expose readiness check so storage availability can be monitored continuously
		s.Config.Handler.AddReadinessCheck("object_storage", validators.StorageAvailabilityCheck(func() storage.ProviderConfig {
			return s.Config.Settings.ObjectStorage
		}))

		log.Info().Msg("Object storage initialized")
	})
}

// WithEntitlements sets up the entitlements client for the server which currently only supports stripe
func WithEntitlements() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		// ensure we have a struct to be able to check the enabled flag
		// on the config
		client := &entitlements.StripeClient{
			Config: &s.Config.Settings.Entitlements,
		}

		if s.Config.Settings.Entitlements.Enabled {
			var err error

			client, err = entitlements.NewStripeClient(
				entitlements.WithAPIKey(s.Config.Settings.Entitlements.PrivateStripeKey),
				entitlements.WithConfig(s.Config.Settings.Entitlements))
			if err != nil {
				log.Panic().Err(err).Msg("Error creating entitlements client")
			}
		}

		s.Config.Handler.Entitlements = client
	})
}

// WithSummarizer sets up the logic for summarizing long blurbs of texts
func WithSummarizer() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		client, err := summarizer.NewSummarizer(s.Config.Settings.EntConfig.Summarizer)
		if err != nil {
			log.Panic().Err(err).Msg("error creating Summarizer client")
		}

		s.Config.Handler.Summarizer = client
	})
}

// WithKeyDirConfig loads the keys in the configured key directory into the token config
// so the token manager can be built from them. It must run before WithTokenManager
func WithKeyDirConfig() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if !s.Config.Settings.Keywatcher.Enabled || s.Config.Settings.Keywatcher.KeyDir == "" {
			return
		}

		dir := s.Config.Settings.Keywatcher.KeyDir
		s.configuredTokenKeys = maps.Clone(s.Config.Settings.Auth.Token.Keys)

		conf, err := tokenConfigFromKeyDir(s.Config.Settings.Auth.Token, dir)
		if err != nil {
			log.Panic().Err(err).Str("dir", dir).Msg("unable to load signing keys from key directory")
		}

		s.Config.Settings.Auth.Token = conf
	})
}

// WithKeyDirKeyWatcher starts the key directory watcher against the running token manager.
// It must run after WithTokenManager, and after the redis client exists for the archive to
// outlive a single pod
func WithKeyDirKeyWatcher(rc *redis.Client) ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if !s.Config.Settings.Keywatcher.Enabled || s.Config.Settings.Keywatcher.KeyDir == "" {
			return
		}

		base := s.Config.Settings.Auth.Token

		// scanned kids are re-derived from disk on every reload; carrying them in base
		// would pin a stale kid to a path whose material has since rotated
		base.Keys = s.configuredTokenKeys

		// without redis the archive keeps nothing, leaving verification to depend on the
		// keys currently on disk
		archive := keyArchive(noopKeyArchive{})
		if rc != nil {
			archive = newRedisKeyArchive(rc, archiveRetentionFactor*signingMargin(base))
		}

		WithKeyDirWatcher(s.Config.Settings.Keywatcher.KeyDir, base, archive).apply(s)
	})
}

// WithCSRF sets up the CSRF middleware for the server
func WithCSRF() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if s.Config.Settings.Server.CSRFProtection.Enabled {
			cfg := &s.Config.Settings.Server.CSRFProtection

			// add the CSRF middleware for all requests, using the graph middleware and
			// additional middleware for REST requests
			// this ensures it can be applied after any auth middleware
			s.Config.GraphMiddleware = append(s.Config.GraphMiddleware, csrf.Middleware(cfg))
			s.Config.Handler.AdditionalMiddleware = append(s.Config.Handler.AdditionalMiddleware, csrf.Middleware(cfg))
		}
	})
}

// WithWorkflows sets up the workflows engine for the server
func WithWorkflows(wf *engine.WorkflowEngine) ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if s.Config.Settings.Workflows.Enabled {
			s.Config.Handler.WorkflowEngine = wf
		}
	})
}

// WithCloudflareConfig sets up the Cloudflare configuration for the server
func WithCloudflareConfig() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		s.Config.Handler.CloudflareConfig = s.Config.Settings.Cloudflare
	})
}

// WithSupportAccessConfig sets up the Openlane support access configuration for the server
func WithSupportAccessConfig() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		s.Config.Handler.SupportAccessConfig = s.Config.Settings.Auth.SupportAccess
	})
}

// WithOAuthServer sets up the OAuth authorization server, failing startup when it is enabled without what it needs
func WithOAuthServer() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		cfg := s.Config.Settings.Auth.OAuthServer
		s.Config.Handler.OAuthServerConfig = cfg

		if !cfg.Enabled {
			return
		}

		if len(cfg.Apps) == 0 {
			log.Warn().Msg("auth.oauthserver.apps is empty, every authorization request will fail with invalid_target until an app is configured")
		}

		resources := make(map[string]string, len(cfg.Apps))
		secrets := make(map[string]string, len(cfg.Apps))

		for name, app := range cfg.Apps {
			if app.Resource == "" {
				log.Panic().Str("app", name).Msg("auth.oauthserver.apps entries need a resource URL")
			}

			// a resource maps to exactly one app, so its modules and introspection secret are never ambiguous
			if other, dup := resources[app.Resource]; dup {
				log.Panic().Str("app", name).Str("other_app", other).Str("resource", app.Resource).Msg("auth.oauthserver.apps entries need unique resource URLs")
			}

			resources[app.Resource] = name

			// a secret identifies the calling resource server, so two apps sharing one would make the match arbitrary
			if app.IntrospectionSecret != "" {
				if other, dup := secrets[app.IntrospectionSecret]; dup {
					log.Panic().Str("app", name).Str("other_app", other).Msg("auth.oauthserver.apps entries need unique introspection secrets")
				}

				secrets[app.IntrospectionSecret] = name
			}

			if len(app.ExchangeTo) > 0 && app.IntrospectionSecret == "" {
				log.Panic().Str("app", name).Msg("auth.oauthserver.apps entries with exchangeto need an introspectionsecret to authenticate the exchange")
			}

			for _, target := range app.ExchangeTo {
				if _, ok := cfg.Apps[target]; !ok {
					log.Panic().Str("app", name).Str("target", target).Msg("auth.oauthserver.apps exchangeto can only name apps under auth.oauthserver.apps")
				}
			}
		}

		// with apps configured, a missing api app means every token is rejected by the API, which is a config mistake
		if _, ok := cfg.Apps[cfg.APIApp]; !ok && len(cfg.Apps) > 0 {
			log.Panic().Str("apiapp", cfg.APIApp).Msg("auth.oauthserver.apiapp must name an app under auth.oauthserver.apps")
		}

		clientIDs := make(map[string]string, len(cfg.Clients))

		for name, client := range cfg.Clients {
			if client.ClientID == "" {
				log.Panic().Str("client", name).Msg("auth.oauthserver.clients entries need a clientid")
			}

			if other, dup := clientIDs[client.ClientID]; dup {
				log.Panic().Str("client", name).Str("other_client", other).Str("client_id", client.ClientID).Msg("auth.oauthserver.clients entries need unique clientids")
			}

			clientIDs[client.ClientID] = name

			if len(client.Apps) == 0 {
				log.Panic().Str("client", name).Msg("auth.oauthserver.clients entries need at least one app")
			}

			for _, app := range client.Apps {
				if _, ok := cfg.Apps[app]; !ok {
					log.Panic().Str("client", name).Str("app", app).Msg("auth.oauthserver.clients entries can only name apps under auth.oauthserver.apps")
				}
			}
		}

		issuer, err := iamoauth.NewTokenIssuer(s.Config.Handler.TokenManager)
		if err != nil {
			log.Panic().Err(err).Msg("the oauth server requires the api token keyring under auth.token.apitokens")
		}

		dial := iamoauth.DialContextFunc(urlx.PublicDialContext)

		var opts []iamoauth.ResolverOption

		// local development serves client metadata from private addresses over http
		if s.Config.Handler.IsDev {
			dial = (&net.Dialer{}).DialContext
			opts = append(opts, iamoauth.WithInsecureClientIDs())
		}

		clients, err := iamoauth.NewClientResolver(dial, opts...)
		if err != nil {
			log.Panic().Err(err).Msg("unable to create the oauth client resolver")
		}

		s.Config.Handler.OAuthTokens = issuer
		s.Config.Handler.OAuthClients = clients
	})
}

// WithShortlinks sets up the shortlinks client for URL shortening
func WithShortlinks() ServerOption {
	return newApplyFunc(func(s *ServerOptions) {
		if !s.Config.Settings.Shortlinks.Enabled {
			return
		}

		client, err := shortlinks.NewClientFromConfig(s.Config.Settings.Shortlinks)
		if err != nil {
			log.Warn().Err(err).Msg("failed to create shortlinks client, URL shortening will be disabled")
			return
		}

		s.Config.Handler.ShortlinksClient = client
	})
}
