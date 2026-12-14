//go:build cli

package login

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/pkg/browser"
	"github.com/theopenlane/httpsling"
	"golang.org/x/oauth2"

	"github.com/theopenlane/iam/auth"

	corecmd "github.com/theopenlane/core/cli/cmd"
	models "github.com/theopenlane/core/common/openapi"
	openlane "github.com/theopenlane/go-client"
)

const (
	authorizePath = "/v1/cli/authorize"
	tokenPath     = "/v1/cli/token"
	codeParam     = "code"
	stateParam    = "state"
	errorParam    = "error"
	// stateEntropyBytes is the entropy of the state value echoed back on the loopback redirect
	stateEntropyBytes = 32
	// readHeaderTimeout bounds how long the loopback listener waits for request headers
	readHeaderTimeout = 5 * time.Second
)

// ssoConfig configures the local SSO login server
type ssoConfig struct {
	listenAddr string
	timeout    time.Duration
}

// SSOOption configures ssoConfig
type SSOOption func(*ssoConfig)

// WithListenAddr sets the listening address for the local callback server
func WithListenAddr(addr string) SSOOption {
	return func(c *ssoConfig) {
		c.listenAddr = addr
	}
}

// WithTimeout sets the timeout for the SSO flow
func WithTimeout(d time.Duration) SSOOption {
	return func(c *ssoConfig) {
		c.timeout = d
	}
}

// newSSOConfig returns a new ssoConfig with the provided options
func newSSOConfig(opts ...SSOOption) *ssoConfig {
	cfg := &ssoConfig{
		listenAddr: "127.0.0.1:0",
		timeout:    2 * time.Minute,
	}

	for _, opt := range opts {
		opt(cfg)
	}

	return cfg
}

// fetchSSOStatus queries the webfinger endpoint for SSO enforcement status
func fetchSSOStatus(ctx context.Context, client *openlane.Client, email string) (models.SSOStatusResponse, error) {
	var out models.SSOStatusResponse
	resp, err := client.HTTPSlingRequester().ReceiveWithContext(ctx, &out,
		httpsling.Get("/.well-known/webfinger"),
		httpsling.QueryParam("resource", fmt.Sprintf("acct:%s", email)),
	)
	if err != nil {
		return out, err
	}

	if resp != nil {
		resp.Body.Close()
	}

	if !httpsling.IsSuccess(resp) {
		return out, fmt.Errorf("sso status error: %s", out.Error)
	}

	return out, nil
}

// loopbackResult is what the browser delivers to the local listener once the user has decided
type loopbackResult struct {
	code string
	err  error
}

// SSOAuth handles browser login: it registers a PKCE protected login request for the organization, opens the console
// for the user to sign in and approve it, receives the single use code on the loopback listener and exchanges it for tokens
func SSOAuth(ctx context.Context, client *openlane.Client, orgID string, opts ...SSOOption) (*oauth2.Token, error) {
	cfg := newSSOConfig(opts...)

	l, err := net.Listen("tcp", cfg.listenAddr)
	if err != nil {
		return nil, err
	}

	verifier := oauth2.GenerateVerifier()

	state, err := auth.GenerateOAuthState(stateEntropyBytes)
	if err != nil {
		return nil, err
	}

	resultCh := make(chan loopbackResult, 1)

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()

		var result loopbackResult

		switch {
		case !query.Has(codeParam) && !query.Has(errorParam):
			http.NotFound(w, r)

			return
		case query.Get(stateParam) != state:
			result.err = ErrStateMismatch
		case query.Get(errorParam) == models.CLIAuthorizeDenied:
			result.err = ErrAuthorizationDenied
		case query.Has(errorParam):
			result.err = fmt.Errorf("%w: %s", ErrAuthorizationFailed, query.Get(errorParam))
		default:
			result.code = query.Get(codeParam)
		}

		message := "Authentication Successful! You may close this window."
		if result.err != nil {
			message = "Authentication was not completed. You may close this window and return to the terminal."
		}

		fmt.Fprint(w, message)

		select {
		case resultCh <- result:
		default:
		}
	})

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: readHeaderTimeout}
	defer func() {
		if err := srv.Shutdown(context.WithoutCancel(ctx)); err != nil {
			fmt.Printf("login callback server shutdown error: %v\n", err)
		}
	}()

	go func() {
		if err := srv.Serve(l); err != nil && err != http.ErrServerClosed {
			fmt.Printf("login callback server error: %v\n", err)
		}
	}()

	var registered models.CLIAuthorizeResponse

	resp, err := client.HTTPSlingRequester().ReceiveWithContext(ctx, &registered,
		httpsling.Post(authorizePath),
		httpsling.Body(models.CLIAuthorizeRequest{
			CodeChallenge:       oauth2.S256ChallengeFromVerifier(verifier),
			CodeChallengeMethod: models.CodeChallengeMethodS256,
			RedirectURI:         fmt.Sprintf("http://%s", l.Addr().String()),
			State:               state,
			OrganizationID:      orgID,
		}),
	)
	if err != nil {
		return nil, err
	}

	resp.Body.Close()

	if !httpsling.IsSuccess(resp) {
		return nil, fmt.Errorf("%w: %s", ErrAuthorizationFailed, registered.Error)
	}

	if err := browser.OpenURL(registered.AuthorizeURL); err != nil {
		fmt.Printf("open the following URL to authenticate:\n%s\n", registered.AuthorizeURL)
	}

	var result loopbackResult

	select {
	case result = <-resultCh:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(cfg.timeout):
		return nil, ErrAuthorizationTimeout
	}

	if result.err != nil {
		return nil, result.err
	}

	var out models.LoginResponse

	resp, err = client.HTTPSlingRequester().ReceiveWithContext(ctx, &out,
		httpsling.Post(tokenPath),
		httpsling.Body(models.CLITokenRequest{Code: result.code, CodeVerifier: verifier}),
	)
	if err != nil {
		return nil, err
	}

	resp.Body.Close()

	if !httpsling.IsSuccess(resp) {
		return nil, fmt.Errorf("%w: %s", ErrAuthorizationFailed, out.Error)
	}

	if err := corecmd.StoreSession(out.Session); err != nil {
		return nil, err
	}

	return &oauth2.Token{AccessToken: out.AccessToken, RefreshToken: out.RefreshToken, TokenType: out.TokenType}, nil
}
