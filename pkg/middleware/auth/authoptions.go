package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/jwx-go/jwkfetch/v4"
	"github.com/lestrrat-go/httprc/v3"
	"github.com/redis/go-redis/v9"
	"github.com/theopenlane/echox/middleware"

	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/iam/sessions"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/logx"

	api "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
)

// workerTrustSecretHeader carries the secret a worker presents to prove a request was sent by it
const workerTrustSecretHeader = "X-Openlane-Worker-Trust-Secret" //nolint:gosec // header name, not a credential

// WorkerTrustSecretPresented reports whether the request carries the worker secret, true when the check is not enabled
func WorkerTrustSecretPresented(req *http.Request, enabled bool, secret string) bool {
	if !enabled {
		return true
	}

	if secret != "" && subtle.ConstantTimeCompare([]byte(req.Header.Get(workerTrustSecretHeader)), []byte(secret)) == 1 {
		return true
	}

	logx.FromContext(req.Context()).Warn().Msg("worker trust secret mismatch")

	return false
}

// Option allows users to optionally supply configuration to the Authorization middleware.
type Option func(opts *Options)

// Options is constructed from variadic AuthOption arguments with reasonable defaults.
type Options struct {
	// KeysURL endpoint to the JWKS public keys on the server
	KeysURL string `default:"http://localhost:17608/.well-known/jwks.json"`
	// Audience to verify on tokens
	Audience string `default:"http://localhost:17608"`
	// Issuer to verify on tokens
	Issuer string `default:"http://localhost:17608"`
	// MinRefreshInterval to cache the JWKS public keys
	MinRefreshInterval time.Duration `default:"5m"`
	// Context to control the lifecycle of the background fetch routine
	Context context.Context

	// CookieConfig to set the cookie configuration for the auth middleware
	CookieConfig *sessions.CookieConfig

	//  validator constructed by the auth options (can be directly supplied by the user).
	validator tokens.Validator
	// validatorMu serializes the lazy construction of validator so concurrent first requests share one JWKS cache
	validatorMu *sync.Mutex
	// reauth constructed by the auth options (can be directly supplied by the user).
	reauth Reauthenticator

	// Skipper defines a function to skip middleware
	Skipper middleware.Skipper
	// BeforeFunc  defines a function which is executed just before the middleware
	BeforeFunc     middleware.BeforeFunc
	AllowAnonymous bool

	// Used to check other auth types like personal access tokens
	DBClient *ent.Client
	// RedisClient is used to set the permission cache in the context
	RedisClient *redis.Client
	// blacklist is consulted by the constructed validator to honor token and user revocation
	blacklist tokens.TokenBlacklist
	// supportSubjectID is the configured subject id of the virtual support identity.
	supportSubjectID string
	// supportName is the configured display name of the virtual support identity.
	supportName string
	// supportEmail is the configured email of the virtual support identity.
	supportEmail string
	// oauthTokens verifies OAuth access tokens, nil when the OAuth authorization server is disabled
	oauthTokens *iamoauth.TokenIssuer
	// oauthResource is the resource URL OAuth access tokens must be issued for to be accepted
	oauthResource string
	// trustCenterWorkerTrustEnabled requires the worker secret alongside trust center credentials
	trustCenterWorkerTrustEnabled bool
	// trustCenterWorkerTrustSecret is the secret the trust center worker presents
	trustCenterWorkerTrustSecret string
}

// Reauthenticator generates new access and refresh pair given a valid refresh token.
type Reauthenticator interface {
	Refresh(context.Context, *api.RefreshRequest) (*api.LoginResponse, error)
}

// DefaultAuthOptions is the default auth options used by the middleware.
var DefaultAuthOptions = Options{
	KeysURL:            "http://localhost:17608/.well-known/jwks.json",
	Audience:           "http://localhost:17608",
	Issuer:             "http://localhost:17608",
	MinRefreshInterval: 5 * time.Minute, //nolint:mnd
	Skipper:            middleware.DefaultSkipper,
	CookieConfig:       sessions.DefaultCookieConfig,
}

// NewAuthOptions creates an AuthOptions object with reasonable defaults and any user
// supplied input from the AuthOption variadic arguments.
func NewAuthOptions(opts ...Option) (conf Options) {
	conf = DefaultAuthOptions
	conf.validatorMu = &sync.Mutex{}

	for _, opt := range opts {
		opt(&conf)
	}

	// Create a context if one has not been supplied by the user.
	if conf.Context == nil && conf.validator == nil {
		conf.Context = context.Background()
	}

	return conf
}

// Validator returns the user supplied validator or constructs a new JWKS Cache
// Validator from the supplied options. If the options are invalid or the validator
// cannot be created an error is returned
func (conf *Options) Validator() (tokens.Validator, error) {
	conf.validatorMu.Lock()
	defer conf.validatorMu.Unlock()

	if conf.validator != nil {
		return conf.validator, nil
	}

	httprcclient := httprc.NewClient()

	cache, err := jwkfetch.NewCache(conf.Context, httprcclient)
	if err != nil {
		return nil, err
	}

	if err := cache.Register(context.Background(), conf.KeysURL, jwkfetch.WithMinInterval(conf.MinRefreshInterval)); err != nil {
		return nil, errors.Join(ErrUnableToConstructValidator, cache.Shutdown(context.Background()))
	}

	validator, err := tokens.NewCachedJWKSValidator(cache, conf.KeysURL, conf.Audience, conf.Issuer)
	if err != nil {
		return nil, err
	}

	if conf.blacklist != nil {
		validator.WithBlacklist(conf.blacklist)
	}

	conf.validator = validator

	return conf.validator, nil
}

// WithLocalValidator returns a new JWKS Validator constructed from the supplied options using
// the local keys instead of fetching them from the server
func (conf *Options) WithLocalValidator() error {
	if conf.validator != nil {
		return nil
	}

	keys, err := conf.DBClient.TokenManager.Keys()
	if err != nil {
		return err
	}

	conf.validator = tokens.NewJWKSValidator(keys, conf.Audience, conf.Issuer)

	return nil
}

// Shutdown releases the background JWKS refresh workers behind the validator and waits for them
// to exit; it is a no-op unless the validator is a cached JWKS validator
func (conf *Options) Shutdown(ctx context.Context) error {
	conf.validatorMu.Lock()
	defer conf.validatorMu.Unlock()

	cached, ok := conf.validator.(*tokens.CachedJWKSValidator)
	if !ok {
		return nil
	}

	return cached.Shutdown(ctx)
}

// WithAuthOptions allows the user to update the default auth options with an auth
// options struct to set many options values at once. Zero values are ignored, so if
// using this option, the defaults will still be preserved if not set on the input.
func WithAuthOptions(opts Options) Option {
	return func(conf *Options) {
		if opts.KeysURL != "" {
			conf.KeysURL = opts.KeysURL
		}

		if opts.Audience != "" {
			conf.Audience = opts.Audience
		}

		if opts.Issuer != "" {
			conf.Issuer = opts.Issuer
		}

		if opts.MinRefreshInterval != 0 {
			conf.MinRefreshInterval = opts.MinRefreshInterval
		}

		if opts.Context != nil {
			conf.Context = opts.Context
		}
	}
}

// WithOAuthTokenIssuer lets the middleware accept OAuth access tokens verified by issuer and issued for resource
func WithOAuthTokenIssuer(issuer *iamoauth.TokenIssuer, resource string) Option {
	return func(opts *Options) {
		opts.oauthTokens = issuer
		opts.oauthResource = resource
	}
}

// WithAllowAnonymous allows anonymous access to the API.
func WithAllowAnonymous(allow bool) Option {
	return func(opts *Options) {
		opts.AllowAnonymous = allow
	}
}

// WithJWKSEndpoint allows the user to specify an alternative endpoint to fetch the JWKS
// public keys from. This is useful for testing or for different environments.
func WithJWKSEndpoint(url string) Option {
	return func(opts *Options) {
		opts.KeysURL = url
	}
}

// WithAudience allows the user to specify an alternative audience.
func WithAudience(audience string) Option {
	return func(opts *Options) {
		opts.Audience = audience
	}
}

// WithIssuer allows the user to specify an alternative issuer.
func WithIssuer(issuer string) Option {
	return func(opts *Options) {
		opts.Issuer = issuer
	}
}

// WithMinRefreshInterval allows the user to specify an alternative minimum duration
// between cache refreshes to control refresh behavior for the JWKS public keys.
func WithMinRefreshInterval(interval time.Duration) Option {
	return func(opts *Options) {
		opts.MinRefreshInterval = interval
	}
}

// WithContext allows the user to specify an external, cancelable context to control
// the background refresh behavior of the JWKS cache.
func WithContext(ctx context.Context) Option {
	return func(opts *Options) {
		opts.Context = ctx
	}
}

// WithValidator allows the user to specify an alternative validator to the auth
// middleware. This is particularly useful for testing authentication.
func WithValidator(validator tokens.Validator) Option {
	return func(opts *Options) {
		opts.validator = validator
	}
}

// WithReauthenticator allows the user to specify a reauthenticator to the auth
// middleware.
func WithReauthenticator(reauth Reauthenticator) Option {
	return func(opts *Options) {
		opts.reauth = reauth
	}
}

// WithSkipperFunc allows the user to specify a skipper function for the middleware
func WithSkipperFunc(skipper middleware.Skipper) Option {
	return func(opts *Options) {
		opts.Skipper = skipper
	}
}

// WithBeforeFunc allows the user to specify a function to happen before the auth middleware
func WithBeforeFunc(before middleware.BeforeFunc) Option {
	return func(opts *Options) {
		opts.BeforeFunc = before
	}
}

// WithDBClient is a function that returns an AuthOption function which sets the DBClient field of AuthOptions.
// The DBClient field is used to specify the database client to be to check authentication with personal access tokens.
func WithDBClient(client *ent.Client) Option {
	return func(opts *Options) {
		opts.DBClient = client
	}
}

// WithCookieConfig allows the user to specify a cookie configuration for the auth middleware
// in order to override the default cookie configuration.
func WithCookieConfig(cookieConfig *sessions.CookieConfig) Option {
	return func(opts *Options) {
		opts.CookieConfig = cookieConfig
	}
}

// WithRedisClient allows the user to specify a Redis client for the auth middleware
// in order to set the permission cache in the context.
func WithRedisClient(redisClient *redis.Client) Option {
	return func(opts *Options) {
		opts.RedisClient = redisClient
	}
}

// WithBlacklist supplies the token blacklist the constructed validator consults to honor token
// and user revocation on every request.
func WithBlacklist(blacklist tokens.TokenBlacklist) Option {
	return func(opts *Options) {
		opts.blacklist = blacklist
	}
}

// WithTrustCenterWorkerTrust sets whether the worker secret is required alongside trust center credentials, and the secret
func WithTrustCenterWorkerTrust(enabled bool, secret string) Option {
	return func(opts *Options) {
		opts.trustCenterWorkerTrustEnabled = enabled
		opts.trustCenterWorkerTrustSecret = secret
	}
}

// WithSupportIdentity sets the support virtual user config for websockets
func WithSupportIdentity(subjectID, name, email string) Option {
	return func(opts *Options) {
		opts.supportSubjectID = subjectID
		opts.supportName = name
		opts.supportEmail = email
	}
}
