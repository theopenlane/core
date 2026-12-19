//go:build test

package testutils

import (
	"context"
	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/domains"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/lru"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/labstack/gommon/log"
	"github.com/theopenlane/core/v2/internal/graphapi"
	"github.com/theopenlane/core/v2/internal/graphapi/common"
	gqlgenerated "github.com/theopenlane/core/v2/internal/graphapi/generated"
	"github.com/theopenlane/core/v2/internal/graphapi/gqlerrors"
	"github.com/theopenlane/core/v2/internal/graphapi/testclient"
	"github.com/theopenlane/core/v2/internal/integrations/runtime"
	"github.com/theopenlane/core/v2/internal/objects"
	"github.com/theopenlane/core/v2/pkg/middleware/auth"
	mock_shared "github.com/theopenlane/core/v2/pkg/objects/mocks"
	"github.com/theopenlane/core/v2/pkg/objects/storage"
	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/echox/middleware/echocontext"
	"github.com/theopenlane/eddy"
	"github.com/theopenlane/eddy/helpers"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/logx"
	"github.com/vektah/gqlparser/v2/ast"

	ent "github.com/theopenlane/core/v2/internal/ent/generated"
)

var (
	MaxResultLimit           = 10
	TrustCenterCnameTarget   = "cname.test.net"
	AssessmentCnameTarget    = "assessment-cname.test.net"
	ShareLinkCnameTarget     = "sharelink-cname.test.net"
	TrustCenterDefaultDomain = "trust.test.net"
	TrustCenterPreviewZoneID = "mappable-domain-zone-id"
	// MockStorageLinksBaseURL is the base URL the mock storage service mints download and share URLs under
	MockStorageLinksBaseURL = "https://files.test.net/v1/storage"
)

// localRoundTripper is an http.RoundTripper that executes HTTP transactions
// by using handler directly, instead of going over an HTTP connection.
type localRoundTripper struct {
	server *echo.Echo
}

func (l localRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	l.server.ServeHTTP(w, req)

	return w.Result(), nil
}

// TestClient creates a new OpenlaneClient for testing
func TestClient(c *ent.Client, objectStore *objects.Service, opts ...testclient.ClientOption) (*testclient.TestClient, error) {
	var service *objects.Service
	var err error

	if objectStore != nil {
		service = objectStore
	} else {
		service, err = MockStorageService(nil, nil)
		if err != nil {
			return nil, err
		}
	}

	e := testEchoServer(c, service, false)

	// setup interceptors
	if opts == nil {
		opts = []testclient.ClientOption{}
	}

	opts = append(opts, testclient.WithTransport(localRoundTripper{server: e}))

	config := testclient.NewDefaultConfig()

	return testclient.New(config, opts...)
}

// TestClientWithAuth creates a new OpenlaneClient for testing that includes the auth middleware
func TestClientWithAuth(c *ent.Client, objectStore *objects.Service, opts ...testclient.ClientOption) (*testclient.TestClient, error) {
	var service *objects.Service
	var err error

	if objectStore != nil {
		service = objectStore
	} else {
		service, err = MockStorageService(nil, nil)
		if err != nil {
			return nil, err
		}
	}

	e := testEchoServer(c, service, true)

	// setup interceptors
	if opts == nil {
		opts = []testclient.ClientOption{}
	}

	opts = append(opts, testclient.WithTransport(localRoundTripper{server: e}))

	config := testclient.NewDefaultConfig()

	return testclient.New(config, opts...)
}

// testEchoServer creates a new echo server for testing the graph api
// and optionally includes the middleware for authentication testing
func testEchoServer(c *ent.Client, u *objects.Service, includeMiddleware bool) *echo.Echo {
	srv := testGraphServer(c, u)

	e := echo.New()

	zLvl, _ := logx.MatchEchoLevel(log.ERROR)
	loggers := logx.Configure(logx.LoggerConfig{
		Level:         zLvl,
		Pretty:        true,
		IncludeCaller: true,
		WithEcho:      true,
	})
	e.Logger = loggers.Echo

	// per-request echo context so request-scoped values like the revision bump don't leak across tests
	e.Use(echocontext.EchoContextToContextMiddleware())

	if includeMiddleware {
		e.Use(auth.Authenticate(createAuthConfig(c)))
		e.Use(logx.LoggingMiddleware(logx.Config{
			Logger:          loggers.Echo,
			RequestIDHeader: "X-Request-ID",
			RequestIDKey:    "request_id",
			HandleError:     true,
		}))

	}

	e.POST("/query", func(c echo.Context) error {
		req := c.Request()
		res := c.Response()

		srv.ServeHTTP(res, req)

		return nil
	})

	return e
}

// createAuthConfig creates a new auth config for testing with the provided client
// and local validator
func createAuthConfig(c *ent.Client) *auth.Options {
	// get keys from the token manager
	keys, err := c.TokenManager.Keys()
	if err != nil {
		panic("failed to get keys from token manager: " + err.Error())
	}

	validator := tokens.NewJWKSValidator(keys, "http://localhost:17608", "http://localhost:17608")

	opts := []auth.Option{
		auth.WithDBClient(c),
		auth.WithValidator(validator),
	}

	authConfig := auth.NewAuthOptions(opts...)

	return &authConfig
}

// testGraphServer creates a new graphql server for testing the graph api
func testGraphServer(c *ent.Client, u *objects.Service) *handler.Server {
	r := graphapi.NewResolver(c, u).
		WithMaxResultLimit(MaxResultLimit).
		WithDomainTargets(domains.Targets{
			enums.DomainPurposeTrustcenter: TrustCenterCnameTarget,
			enums.DomainPurposeAssessment:  AssessmentCnameTarget,
			enums.DomainPurposeSharelink:   ShareLinkCnameTarget,
		}).
		WithTrustCenterPreviewZoneID(TrustCenterPreviewZoneID).
		WithTrustCenterDefaultDomain(TrustCenterDefaultDomain).
		WithSubscriptions(true, nil).
		WithIntegrationsRuntime(runtime.Default())

	// add the pool to the resolver
	r.WithPool(100) //nolint:mnd

	conf := gqlgenerated.Config{Resolvers: r}

	graphapi.ImplementAllDirectives(&conf)

	srv := handler.New(
		gqlgenerated.NewExecutableSchema(
			conf,
		))

	// add all the transports to the server
	srv.AddTransport(transport.Options{})
	srv.AddTransport(transport.GET{})
	srv.AddTransport(transport.POST{})
	srv.AddTransport(transport.MultipartForm{})

	// lower the cache size for testing
	srv.SetQueryCache(lru.New[*ast.QueryDocument](1000))

	srv.Use(extension.AutomaticPersistedQuery{
		Cache: lru.New[string](100), //nolint:mnd
	})

	// add all extension to the server
	common.AddAllExtensions(srv)

	graphapi.WithTransactions(srv, c)

	// add metrics middleware to the server
	common.WithMetrics(srv)

	// add the file uploader middleware to the server
	if u != nil {
		common.WithFileUploader(srv, u)
	}

	// if you do not want sleeps (the writer prefers naps anyways), skip cache
	common.WithSkipCache(srv)

	common.WithResultLimit(srv, &MaxResultLimit)

	// restrict what support and anonymous callers can do, same as the server
	graphapi.WithCallerExtensions(srv)

	// Set the error presenter to use the custom error presenter
	srv.SetErrorPresenter(gqlerrors.ErrorPresenter)

	return srv
}

// MockStorageService creates a new storage service for testing with a mock storage backend
func MockStorageService(t *testing.T, uploader storage.UploaderFunc) (*objects.Service, error) {
	return MockStorageServiceWithValidation(t, uploader, nil)
}

// MockStorageServiceWithValidation creates a new storage service for testing with custom validation
func MockStorageServiceWithValidation(t *testing.T, uploader storage.UploaderFunc, validationFunc storage.ValidationFunc) (*objects.Service, error) {
	storageService, _, err := MockStorageServiceWithValidationAndProvider(t, uploader, validationFunc)
	return storageService, err
}

// MockStorageServiceWithBackup creates a storage service whose source provider replicates to a
// backup provider, returning the service and both mock providers
func MockStorageServiceWithBackup(t *testing.T, source storage.ProviderType, readFromBackup bool) (*objects.Service, *mock_shared.MockProvider, *mock_shared.MockProvider, error) {
	sourceProvider := mock_shared.NewMockProvider(t)
	backupProvider := mock_shared.NewMockProvider(t)

	pool := eddy.NewClientPool[storage.Provider](time.Minute)
	clientService := eddy.NewClientService(pool, eddy.WithConfigClone[
		storage.Provider,
		storage.ProviderCredentials](func(in *storage.ProviderOptions) *storage.ProviderOptions {
		if in == nil {
			return nil
		}

		return in.Clone()
	}))

	resolver := eddy.NewResolver[storage.Provider, storage.ProviderCredentials, *storage.ProviderOptions]()
	resolver.AddRule(&helpers.ConditionalRule[storage.Provider, storage.ProviderCredentials, *storage.ProviderOptions]{
		Predicate: func(_ context.Context) bool {
			return true
		},
		Resolver: func(_ context.Context) (*eddy.ResolvedProvider[storage.Provider, storage.ProviderCredentials, *storage.ProviderOptions], error) {
			return &eddy.ResolvedProvider[storage.Provider, storage.ProviderCredentials, *storage.ProviderOptions]{
				Builder: &testProviderBuilder{provider: sourceProvider},
				Output:  storage.ProviderCredentials{},
				Config:  storage.NewProviderOptions(),
			}, nil
		},
	})

	service := objects.NewService(objects.Config{
		Resolver:      resolver,
		ClientService: clientService,
		Backups: map[storage.ProviderType]objects.BackupTarget{
			source: {Provider: backupProvider, ReadFromBackup: readFromBackup},
		},
	})

	return service, sourceProvider, backupProvider, nil
}

// MockStorageServiceWithValidationAndProvider creates a new storage service for testing with custom validation
// and returns both the StorageService and the mock provider for setting up expectations
func MockStorageServiceWithValidationAndProvider(t *testing.T, uploader storage.UploaderFunc, validationFunc storage.ValidationFunc) (*objects.Service, *mock_shared.MockProvider, error) {
	return newMockStorageService(t, validationFunc, asProvider, nil, nil)
}

// MockStorageServiceWithBuckets creates a storage service resolving the bucket and region configured for the hinted provider, with the mock wrapped by wrap
func MockStorageServiceWithBuckets(t *testing.T, buckets, regions map[storage.ProviderType]string, wrap func(*mock_shared.MockProvider) storage.Provider) (*objects.Service, *mock_shared.MockProvider, error) {
	return newMockStorageService(t, nil, wrap, buckets, regions)
}

// asProvider returns the mock provider unchanged
func asProvider(p *mock_shared.MockProvider) storage.Provider {
	return p
}

// newMockStorageService builds the mock-backed storage service
func newMockStorageService(t *testing.T, validationFunc storage.ValidationFunc, wrap func(*mock_shared.MockProvider) storage.Provider, buckets, regions map[storage.ProviderType]string) (*objects.Service, *mock_shared.MockProvider, error) {
	// Create mock provider - handle nil testing.T gracefully
	var mockProvider *mock_shared.MockProvider
	if t != nil {
		mockProvider = mock_shared.NewMockProvider(t)
	} else {
		// Create a basic mock without test cleanup for non-test contexts
		mockProvider = &mock_shared.MockProvider{}
	}

	// Create eddy components
	pool := eddy.NewClientPool[storage.Provider](time.Minute)
	clientService := eddy.NewClientService(pool, eddy.WithConfigClone[
		storage.Provider,
		storage.ProviderCredentials](func(in *storage.ProviderOptions) *storage.ProviderOptions {
		if in == nil {
			return nil
		}
		return in.Clone()
	}))

	// Create mock provider builder
	mockBuilder := &testProviderBuilder{
		provider: wrap(mockProvider),
	}

	// Create resolver with default rule that selects mock provider
	resolver := eddy.NewResolver[storage.Provider, storage.ProviderCredentials, *storage.ProviderOptions]()

	// Add default rule that always returns mock provider with builder
	defaultRule := &helpers.ConditionalRule[storage.Provider, storage.ProviderCredentials, *storage.ProviderOptions]{
		Predicate: func(_ context.Context) bool {
			return true
		},
		Resolver: func(ctx context.Context) (*eddy.ResolvedProvider[storage.Provider, storage.ProviderCredentials, *storage.ProviderOptions], error) {
			opts := []storage.ProviderOption{storage.WithExtra("validation", validationFunc != nil)}

			if known, ok := objects.KnownProviderHintFromContext(ctx); ok {
				if bucket, ok := buckets[storage.ProviderType(known)]; ok {
					opts = append(opts, storage.WithBucket(bucket))
				}

				if region, ok := regions[storage.ProviderType(known)]; ok {
					opts = append(opts, storage.WithRegion(region))
				}
			}

			return &eddy.ResolvedProvider[storage.Provider, storage.ProviderCredentials, *storage.ProviderOptions]{
				Builder: mockBuilder,
				Output:  storage.ProviderCredentials{},
				Config:  storage.NewProviderOptions(opts...),
			}, nil
		},
	}
	resolver.AddRule(defaultRule)

	// Create objects.Service - simplified for tests
	service := objects.NewService(objects.Config{
		Resolver:       resolver,
		ClientService:  clientService,
		ValidationFunc: validationFunc,
		Links:          storage.LinksConfig{Enabled: true, BaseURL: MockStorageLinksBaseURL},
	})

	// Return service and provider for test setup
	return service, mockProvider, nil
}

// testProviderBuilder implements eddy.Builder for mock providers
type testProviderBuilder struct {
	provider storage.Provider
}

func (b *testProviderBuilder) Build(ctx context.Context, creds storage.ProviderCredentials, config *storage.ProviderOptions) (storage.Provider, error) {
	return b.provider, nil
}

func (b *testProviderBuilder) ProviderType() string {
	return "mock"
}
