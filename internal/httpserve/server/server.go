package server

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/getkin/kin-openapi/openapi3gen"
	"github.com/rs/zerolog/log"
	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/echox/middleware"
	"github.com/theopenlane/echox/middleware/clientip"

	echo_log "github.com/labstack/gommon/log"

	coreconfig "github.com/theopenlane/core/v2/config"
	"github.com/theopenlane/core/v2/internal/entdb"
	"github.com/theopenlane/core/v2/internal/httpserve/config"
	"github.com/theopenlane/core/v2/internal/httpserve/route"
	"github.com/theopenlane/core/v2/internal/httpserve/specs"
	"github.com/theopenlane/core/v2/internal/objects"
	"github.com/theopenlane/core/v2/pkg/metrics"
	echodebug "github.com/theopenlane/core/v2/pkg/middleware/debug"
	"github.com/theopenlane/core/v2/pkg/objects/storage"
	"github.com/theopenlane/logx"
)

// connectionClose is the Connection header value that disables connection reuse
const connectionClose = "close"

// Server is a struct that holds the configuration for the server
type Server struct {
	// config contains the base server settings
	config config.Config
	// handlers contains additional handlers to register with the echo server
	handlers []handler
	// Router makes the router directly accessible on the Server struct
	Router *route.Router
}

// LogConfig is a struct that holds the configuration for logging in the echo server
type LogConfig struct {
	// PrettyLog enables pretty logging output, defaults to json format
	PrettyLog bool
	// LogLevel sets the log level for the server, defaults to INFO
	LogLevel echo_log.Lvl
	// ClientIP configures how the request's real IP is resolved; it mirrors the rate limiter's settings so
	// request logs, audit records, and limiter keys agree
	ClientIP clientip.Options
}

// ConfigureEcho sets up the echo server with the default middleware and logging
func ConfigureEcho(c LogConfig) *echo.Echo {
	e := echo.New()
	e.HTTPErrorHandler = CustomHTTPErrorHandler
	e.IPExtractor = clientip.Extractor(c.ClientIP)

	zLvl, _ := logx.MatchEchoLevel(c.LogLevel)
	loggers := logx.Configure(logx.LoggerConfig{
		Level:         zLvl,
		Pretty:        c.PrettyLog,
		Writer:        os.Stdout,
		IncludeCaller: true,
		WithEcho:      true,
	})

	e.Logger = loggers.Echo

	e.Use(middleware.RequestIDWithConfig(middleware.RequestIDConfig{
		TargetHeader: "X-Request-ID",
	}))

	e.Use(logx.LoggingMiddleware(logx.Config{
		Logger:                loggers.Echo,
		RequestIDHeader:       "X-Request-ID",
		RequestIDKey:          "request_id",
		HandleError:           true,
		AttachRequestMetadata: true,
	}))

	// placing recover to be after logging so we can get the benefit of the logger in context
	// the main risk is that if the logging middleware itself panics it won't be recovered
	// but that is highly unlikely
	e.Use(middleware.RecoverWithConfig(middleware.RecoverConfig{
		LogErrorFunc: func(c echo.Context, err error, stack []byte) error {
			logx.FromContext(c.Request().Context()).Error().Err(err).Str("stack", string(stack)).Str("path", c.Request().URL.Path).Msg("panic recovered")

			return echo.NewHTTPError(http.StatusInternalServerError, "internal server error")
		},
	}))

	return e
}

type handler interface {
	Routes(*echo.Group)
}

// NewRouter creates the runtime router; it carries no OpenAPI state, the published
// spec is generated ahead of time and served from the embedded artifact
func NewRouter(c LogConfig) *route.Router {
	return &route.Router{
		Echo: ConfigureEcho(c),
	}
}

// NewSpecRouter creates a router in spec-build mode: route registration derives the OpenAPI
// document from the handler sources, reflecting schemas from the generated model instances.
// Only spec generation uses this
func NewSpecRouter(c LogConfig) (*route.Router, error) {
	oas, err := NewOpenAPISpec()
	if err != nil {
		return nil, err
	}

	return &route.Router{
		Echo:           ConfigureEcho(c),
		OAS:            oas,
		SchemaRegistry: NewSchemaRegistry(oas, openapi3gen.UseAllExportedFields(), customizer),
		RateLimits:     coreconfig.New().RatelimitTiers,
		SpecInstances:  specs.SpecInstances,
		SpecTypes:      make(map[string]bool),
	}, nil
}

// AddHandler provides the ability to add additional HTTP handlers that process
// requests. The handler that is provided should have a Routes(*echo.Group)
// function, which allows the routes to be added to the server.
func (s *Server) AddHandler(r handler) {
	s.handlers = append(s.handlers, r)
}

// NewServer returns a new Server configuration
func NewServer(c config.Config) (*Server, error) {
	logConfig := LogConfig{
		PrettyLog: c.Settings.Server.Pretty,
		ClientIP: clientip.Options{
			ForwarderSecret:          c.Settings.Ratelimit.ForwarderSecret,
			Headers:                  c.Settings.Ratelimit.Headers,
			ForwardedIndexFromBehind: c.Settings.Ratelimit.ForwardedIndexFromBehind,
		},
	}

	if c.Settings.Server.Debug {
		logConfig.LogLevel = echo_log.DEBUG
	} else {
		logConfig.LogLevel = echo_log.INFO
	}

	return &Server{
		config: c,
		Router: NewRouter(logConfig),
	}, nil
}

// localFileRoot returns the filesystem root the local uploads handler serves for the disk provider,
// preferring the replica bucket when reads come from a backup that lands on disk
func localFileRoot(config storage.ProviderConfig) string {
	disk := config.Providers.Disk
	if !disk.Enabled {
		return ""
	}

	// any provider reading from a backup that lands on disk, including disk backing up to itself,
	// is served out of the suffixed sibling of the disk provider's own bucket
	for source, providerCfg := range config.Providers.ByType() {
		destination, ok := providerCfg.BackupDestination(source)
		if !ok || !providerCfg.Backup.ReadFromBackup || destination != storage.DiskProvider {
			continue
		}

		return storage.BackupBucket(disk.Bucket)
	}

	return disk.Bucket
}

// StartEchoServer creates and starts the echo server with configured middleware and handlers
func (s *Server) StartEchoServer(ctx context.Context) error {
	drained := make(chan struct{})

	sc := echo.StartConfig{
		HideBanner:      true,
		HidePort:        true,
		Address:         s.config.Settings.Server.Listen,
		BeforeServeFunc: s.shutdownOnCancel(ctx, drained),
	}

	if s.config.Settings.Server.Debug {
		s.Router.Echo.Use(echodebug.BodyDump())
	}

	for _, m := range s.config.DefaultMiddleware {
		s.Router.Echo.Use(m)
	}

	// set local file path for uploads if in dev mode
	if s.config.Settings.ObjectStorage.DevMode {
		s.Router.LocalFilePath = objects.DefaultDevStorageBucket
	} else {
		s.Router.LocalFilePath = localFileRoot(s.config.Settings.ObjectStorage)
	}

	s.Router.Handler = &s.config.Handler
	s.Router.RateLimits = s.config.Settings.RatelimitTiers
	s.Router.DefaultRateLimit = s.config.DefaultRateLimit

	// Add base routes to the server
	if err := route.RegisterRoutes(s.Router); err != nil {
		return err
	}

	// Registers additional routes for the graph endpoints with middleware defined
	for _, handler := range s.handlers {
		handler.Routes(s.Router.Echo.Group("", s.config.GraphMiddleware...))
	}

	// Print routes on startup
	routes := s.Router.Echo.Router().Routes()
	for _, r := range routes {
		log.Info().Str("route", r.Path()).Str("method", r.Method()).Msg("registered route")
	}

	log.Info().Msg(startBlock)

	// if TLS is enabled, start new echo server with TLS
	if s.config.Settings.Server.TLS.Enabled {
		log.Info().Msg("starting in https mode")

		return awaitDrain(sc.StartTLS(s.Router.Echo, s.config.Settings.Server.TLS.CertFile, s.config.Settings.Server.TLS.CertKey), drained)
	}

	newMetrics := metrics.New(s.config.Settings.Server.MetricsPort)

	if err := newMetrics.Register(metrics.APIMetrics); err != nil {
		log.Error().Err(err).Msg("failed to register metrics")
	}

	if s.config.Settings.Server.EnableGraphSubscriptions {
		if err := newMetrics.Register(metrics.SubscriptionMetrics); err != nil {
			log.Error().Err(err).Msg("failed to register subscription metrics")
		}
	}

	go func() {
		metricsCtx := logx.SeedContext(ctx)
		if err := newMetrics.Start(metricsCtx); err != nil {
			logx.FromContext(metricsCtx).Error().Err(err).Msg("metrics server failed to start")
		}
	}()
	// otherwise, start without TLS
	return awaitDrain(sc.Start(s.Router.Echo), drained)
}

// shutdownOnCancel returns the echo BeforeServeFunc that applies the configured timeouts and drains the http server once ctx is cancelled
func (s *Server) shutdownOnCancel(ctx context.Context, drained chan<- struct{}) func(*http.Server) error {
	return func(srv *http.Server) error {
		settings := s.config.Settings.Server
		next := srv.Handler

		srv.ReadTimeout = settings.ReadTimeout
		srv.ReadHeaderTimeout = settings.ReadHeaderTimeout
		srv.WriteTimeout = settings.WriteTimeout
		srv.IdleTimeout = settings.IdleTimeout
		srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if entdb.IsShuttingDown() {
				w.Header().Set(echo.HeaderConnection, connectionClose)
			}

			next.ServeHTTP(w, r)
		})

		go func() {
			defer close(drained)

			<-ctx.Done()

			entdb.BeginShutdown()

			logx.FromContext(ctx).Info().Dur("shutdown_delay", settings.ShutdownDelay).Msg("server draining, health endpoints report unavailable until shutdown")

			time.Sleep(settings.ShutdownDelay)

			shutdownCtx, cancel := context.WithTimeout(context.Background(), settings.ShutdownGracePeriod)

			defer cancel()

			if err := srv.Shutdown(shutdownCtx); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("server did not drain within the shutdown grace period")
			}
		}()

		return nil
	}
}

// awaitDrain blocks until the shutdown drain has finished when the server stopped because Shutdown was called
func awaitDrain(err error, drained <-chan struct{}) error {
	if errors.Is(err, http.ErrServerClosed) {
		<-drained
	}

	return err
}

var startBlock = `
┌────────────────────────────────────────────────────────────────────────────────────────┐
│      *******   *******  ******** ****     ** **           **     ****     ** ********  │
│     **/////** /**////**/**///// /**/**   /**/**          ****   /**/**   /**/**/////   │
│    **     //**/**   /**/**      /**//**  /**/**         **//**  /**//**  /**/**        │
│   /**      /**/******* /******* /** //** /**/**        **  //** /** //** /**/*******   │
│   /**      /**/**////  /**////  /**  //**/**/**       **********/**  //**/**/**////    │
│   //**     ** /**      /**      /**   //****/**      /**//////**/**   //****/**        │
│    //*******  /**      /********/**    //***/********/**     /**/**    //***/********  │
│     ///////   //       //////// //      /// //////// //      // //      /// ////////   │
└────────────────────────────────────────────────────────────────────────────────────────┘
`
