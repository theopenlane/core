package cmd

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"github.com/theopenlane/riverboat/pkg/riverqueue"

	"github.com/theopenlane/iam/fgax"

	"github.com/theopenlane/core/v2/fga/modelversion"

	"github.com/theopenlane/utils/cache"

	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/historygenerated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/entdb"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	"github.com/theopenlane/core/v2/internal/httpserve/config"
	"github.com/theopenlane/core/v2/internal/httpserve/server"
	"github.com/theopenlane/core/v2/internal/httpserve/serveropts"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	"github.com/theopenlane/core/v2/internal/workflows/engine"
	"github.com/theopenlane/core/v2/pkg/gala"
	pkgobjects "github.com/theopenlane/core/v2/pkg/objects"
)

// galaShutdownTimeout is the maximum time to wait for gala workers to stop gracefully.
const galaShutdownTimeout = 10 * time.Second

// authShutdownTimeout is the maximum time to wait for the JWKS refresh workers to stop
const authShutdownTimeout = 5 * time.Second

// uploadShutdownTimeout is the maximum time to wait for in-flight uploads to complete
const uploadShutdownTimeout = 15 * time.Second

// dbShutdownTimeout is the maximum time to wait for in-flight queries before the database is closed
const dbShutdownTimeout = 10 * time.Second

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "start the core api server",
	Run: func(cmd *cobra.Command, _ []string) {
		err := serve(cmd.Context())
		cobra.CheckErr(err)
	},
}

// init registers the serve command and its flags on the root command.
func init() {
	rootCmd.AddCommand(serveCmd)

	serveCmd.PersistentFlags().String("config", "./config/.config.yaml", "config file location")
}

// serve initializes dependencies and starts the core API server.
func serve(ctx context.Context) error {
	// setup db connection for server
	var (
		fgaClient *fgax.Client
		err       error
	)

	// create ent dependency injection
	entOpts := []ent.Option{}

	serverOpts := []serveropts.ServerOption{}
	serverOpts = append(serverOpts,
		serveropts.WithConfigProvider(&config.ProviderWithRefresh{}),
		serveropts.WithHTTPS(),
		serveropts.WithMiddleware(),
		serveropts.WithRateLimiter(),
		serveropts.WithGraphRateLimiter(),
		serveropts.WithSecureMW(),
		serveropts.WithCacheHeaders(),
		serveropts.WithCORS(),
		serveropts.WithObjectStorage(),
		serveropts.WithEntitlements(),
		serveropts.WithSummarizer(),
		serveropts.WithKeyDirConfig(),
		serveropts.WithShortlinks(),
	)

	so := serveropts.NewServerOptions(serverOpts, k.String("config"))

	// Create keys for development when no external keys are supplied
	if so.Config.Settings.Auth.Token.GenerateKeys && len(so.Config.Settings.Auth.Token.Keys) == 0 {
		so.AddServerOptions(serveropts.WithGeneratedKeys())
	}

	// setup token manager
	so.AddServerOptions(
		serveropts.WithTokenManager(),
	)

	// setup Authz connection
	// this must come before the database setup because the FGA Client
	// is used as an ent dependency
	so.Config.Settings.Authz.ModelMatcher, err = modelversion.Matcher(ctx)
	if err != nil {
		return err
	}

	fgaClient, err = fgax.CreateFGAClientWithStore(ctx, so.Config.Settings.Authz)
	if err != nil {
		return err
	}

	// Setup Redis connection
	redisClient := cache.New(so.Config.Settings.Redis)

	// deferred so redis outlives the HTTP drain; requests finishing during the grace period still refresh sessions
	defer func() {
		if err := redisClient.Close(); err != nil {
			log.Error().Err(err).Msg("error closing redis")
		}
	}()

	// Setup pool if max workers is greater than 0
	var pool *gala.Pool
	if so.Config.Settings.EntConfig.MaxPoolSize > 0 {
		pool = gala.NewPool(
			gala.WithWorkers(so.Config.Settings.EntConfig.MaxPoolSize),
			gala.WithPoolName("ent_client_pool"),
		)
	}

	// watch the key directory once the token manager exists to mutate and redis is
	// available to archive retired public keys
	so.AddServerOptions(
		serveropts.WithKeyDirKeyWatcher(redisClient),
	)

	// add session manager
	so.AddServerOptions(
		serveropts.WithSessionManager(redisClient),
	)

	// add otp manager, after redis is setup
	so.AddServerOptions(
		serveropts.WithOTP(),
	)

	// add email verifier
	verifier := so.Config.Settings.EntConfig.EmailValidation.NewVerifier()

	// Set trust center config for hooks and email integration
	hooks.SetTrustCenterConfig(hooks.TrustCenterConfig{
		CnameTarget:              so.Config.Settings.Server.TrustCenterCnameTarget,
		DefaultTrustCenterDomain: so.Config.Settings.Server.DefaultTrustCenterDomain,
		CacheRefreshSecret:       so.Config.Settings.Server.TrustCenterCacheRefreshSecret,
		AllowlistBucket:          so.Config.Settings.Server.TrustCenterAllowlistBucket,
	})

	email.SetDefaultTrustCenterDomain(so.Config.Settings.Server.DefaultTrustCenterDomain)
	so.Config.Settings.EntConfig.QuestionnaireProductURL = so.Config.Settings.Integrations.Email.ProductURL

	// create history client
	histOpts := []historygenerated.Option{
		historygenerated.Authz(*fgaClient),
		historygenerated.EntConfig(&so.Config.Settings.EntConfig),
	}

	historyClient, err := entdb.NewHistory(so.Config.Settings.DB, histOpts...)
	if err != nil {
		return err
	}

	// add additional ent dependencies
	entOpts = append(
		entOpts,
		ent.Authz(*fgaClient),
		ent.TOTP(so.Config.Handler.OTPManager),
		ent.TokenManager(so.Config.Handler.TokenManager),
		ent.SessionConfig(so.Config.Handler.SessionConfig),
		ent.EntConfig(&so.Config.Settings.EntConfig),
		ent.EntitlementManager(so.Config.Handler.Entitlements),
		ent.ObjectManager(so.Config.StorageService),
		ent.Summarizer(so.Config.Handler.Summarizer),
		ent.Shortlinks(so.Config.Handler.ShortlinksClient),
		ent.Pool(pool),
		ent.EmailVerifier(verifier),
		ent.HistoryClient(historyClient),
	)

	// Setup DB connection
	log.Info().Interface("db", so.Config.Settings.DB.DatabaseName).Msg("connecting to database")

	galaApp, notifGala, err := serveropts.NewGalaRuntimes(ctx, so)
	if err != nil {
		return err
	}

	jobOpts := []riverqueue.Option{
		riverqueue.WithConnectionURI(so.Config.Settings.JobQueue.ConnectionURI),
	}

	clientOpts := []entdb.Option{
		entdb.WithModules(),
		entdb.WithMetricsHook(),
	}

	dbClient, err := entdb.New(ctx, so.Config.Settings.DB, jobOpts, clientOpts, entOpts...)
	if err != nil {
		return err
	}

	var wfEngine *engine.WorkflowEngine

	if so.Config.Settings.Workflows.Enabled {
		wfEngine, err = engine.NewWorkflowEngineWithConfig(dbClient, galaApp, &so.Config.Settings.Workflows)
		if err != nil {
			return err
		}

		engine.SetDefault(wfEngine)
		so.AddServerOptions(serveropts.WithWorkflows(wfEngine))
		log.Info().Msg("workflow engine initialized")
	}

	if err := serveropts.ConfigureGala(galaApp, notifGala, dbClient, wfEngine); err != nil {
		return err
	}

	so.AddServerOptions(serveropts.WithCloudflareConfig())

	so.AddServerOptions(serveropts.WithSupportAccessConfig())

	// deferred so the database outlives the HTTP drain and the gala worker stop below
	defer func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), dbShutdownTimeout)
		defer closeCancel()

		if err := entdb.GracefulClose(closeCtx, dbClient, time.Second); err != nil {
			log.Error().Err(err).Msg("error closing database")
		}
	}()

	// add auth session manager
	so.Config.Handler.AuthManager = authmanager.New(dbClient)

	// Add Driver to the Handlers Config
	so.Config.Handler.DBClient = dbClient

	// Add redis client to Handlers Config
	so.Config.Handler.RedisClient = redisClient

	// set dev flag
	so.Config.Handler.IsDev = so.Config.Settings.Server.Dev

	// set the logging config options based on flags
	so.Config.Settings.Server.Debug = k.Bool("debug")
	so.Config.Settings.Server.Pretty = k.Bool("pretty")

	// add default trust center domain
	so.AddServerOptions(
		serveropts.WithDefaultTrustCenterDomain(),
	)

	// add ready checks
	so.AddServerOptions(
		serveropts.WithReadyChecks(dbClient.Config, fgaClient, redisClient, dbClient.Job),
	)

	// add auth and integration options, with the oauth server first so the auth middleware can verify its tokens
	so.AddServerOptions(
		serveropts.WithOAuthServer(),
		serveropts.WithAuth(),
		serveropts.WithIntegrationsRuntime(ctx, dbClient, galaApp),
	)

	// backfills run after the integrations runtime so they can use it
	so.AddServerOptions(serveropts.WithBackfill(ctx, galaApp))

	// reconcile the cloudflare route inventory rule before the listener starts, after the integrations runtime so failures can notify slack
	so.AddServerOptions(serveropts.WithRouteInventory(ctx))

	// start workers only after all injector provisioning above so a dequeued job never
	// resolves a missing dependency; earlier emissions wait in River
	if err := serveropts.StartGalaWorkers(ctx, galaApp); err != nil {
		return err
	}

	// add session manager
	so.AddServerOptions(
		serveropts.WithSessionMiddleware(),
	)

	// add csrf protection after auth and session middleware
	so.AddServerOptions(
		serveropts.WithCSRF(),
	)

	srv, err := server.NewServer(so.Config)
	if err != nil {
		return err
	}

	// Setup Graph API Handlers
	so.AddServerOptions(
		serveropts.WithGraphRoute(srv, dbClient),
		serveropts.WithHistoryGraphRoute(srv, historyClient),
	)

	if err := srv.StartEchoServer(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error().Err(err).Msg("failed to run server")
	}

	// the server has drained in-flight requests at this point; ctx is already cancelled so
	// the stop context below uses context.Background()
	log.Ctx(ctx).Info().Msg("waiting for in-flight uploads to complete")

	uploadCtx, uploadCancel := context.WithTimeout(context.Background(), uploadShutdownTimeout)
	defer uploadCancel()

	if err := pkgobjects.WaitForUploads(uploadCtx); err != nil {
		log.Ctx(ctx).Error().Err(err).Msg("in-flight uploads did not complete before the shutdown timeout")
	}

	if galaApp != nil {
		galaStopCtx, galaCancel := context.WithTimeout(context.Background(), galaShutdownTimeout)
		defer galaCancel()

		if stopErr := galaApp.StopWorkers(galaStopCtx); stopErr != nil {
			log.Error().Err(stopErr).Msg("error stopping gala worker client")
		}

		if closeErr := galaApp.Close(); closeErr != nil {
			log.Error().Err(closeErr).Msg("error closing gala runtime")
		}
	}

	if notifGala != nil {
		if closeErr := notifGala.Close(); closeErr != nil {
			log.Error().Err(closeErr).Msg("error closing notification gala runtime")
		}
	}

	// release the JWKS refresh workers only after the server has drained in-flight requests,
	// since token verification during the drain still looks keys up through the cache
	stopCtx, cancel := context.WithTimeout(context.Background(), authShutdownTimeout)
	defer cancel()

	if err := so.Config.Handler.AuthOptions.Shutdown(stopCtx); err != nil {
		log.Error().Err(err).Msg("error shutting down jwks cache")
	}

	return nil
}
