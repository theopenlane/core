package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/oauth2"
	githubOAuth2 "golang.org/x/oauth2/github"
	googleOAuth2 "golang.org/x/oauth2/google"

	"github.com/theopenlane/iam/providers/github"
	"github.com/theopenlane/iam/providers/google"
	oauth "github.com/theopenlane/iam/providers/oauth2"
	"github.com/theopenlane/iam/providers/webauthn"
	"github.com/theopenlane/iam/sessions"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/privacy/token"
	entval "github.com/theopenlane/core/v2/internal/ent/validator"
	"github.com/theopenlane/core/v2/pkg/metrics"
	"github.com/theopenlane/logx"
)

// OauthProviderConfig represents the configuration for OAuth providers such as Github and Google
type OauthProviderConfig struct {
	// RedirectURL is the URL that the OAuth2 client will redirect to after authentication is complete
	RedirectURL string `json:"redirecturl" koanf:"redirecturl" default:"http://localhost:3001/login/sso"`
	// Github contains the configuration settings for the Github Oauth Provider
	Github github.ProviderConfig `json:"github" koanf:"github"`
	// Google contains the configuration settings for the Google Oauth Provider
	Google google.ProviderConfig `json:"google" koanf:"google"`
	// Webauthn contains the configuration settings for the Webauthn Oauth Provider
	Webauthn webauthn.ProviderConfig `json:"webauthn" koanf:"webauthn"`
}

const (
	githubProvider = "github"
	googleProvider = "google"
)

func (h *Handler) getGoogleOauth2Config() *oauth2.Config {
	return &oauth2.Config{
		ClientID:     h.OauthProvider.Google.ClientID,
		ClientSecret: h.OauthProvider.Google.ClientSecret,
		RedirectURL:  fmt.Sprintf("%s%s", h.OauthProvider.Google.ClientEndpoint, h.OauthProvider.Google.RedirectURL),
		Endpoint:     googleOAuth2.Endpoint,
		Scopes:       h.OauthProvider.Google.Scopes,
	}
}

func (h *Handler) getGithubOauth2Config() *oauth2.Config {
	return &oauth2.Config{
		ClientID:     h.OauthProvider.Github.ClientID,
		ClientSecret: h.OauthProvider.Github.ClientSecret,
		RedirectURL:  fmt.Sprintf("%s%s", h.OauthProvider.Github.ClientEndpoint, h.OauthProvider.Github.RedirectURL),
		Endpoint:     githubOAuth2.Endpoint,
		Scopes:       h.OauthProvider.Github.Scopes,
	}
}

// RequireLogin redirects unauthenticated users to the login route
func (h *Handler) RequireLogin(next http.Handler) http.Handler {
	fn := func(w http.ResponseWriter, req *http.Request) {
		if !h.IsAuthenticated(req) {
			http.Redirect(w, req, "/", http.StatusFound)
			return
		}

		next.ServeHTTP(w, req)
	}

	return http.HandlerFunc(fn)
}

const (
	// oauthStateCookieName is the cookie holding the OAuth state, kept separate from the session cookie
	oauthStateCookieName = "oauth_state"
	// oauthStateCookieMaxAge bounds how long an OAuth login flow may take to return to the callback, in seconds
	oauthStateCookieMaxAge = 600
)

// oauthStateCookieConfig derives the OAuth state cookie config from the session cookie config; the callback
// arrives on a cross-site redirect, so the cookie must be SameSite Lax to be sent with it
func (h *Handler) oauthStateCookieConfig() sessions.CookieConfig {
	cc := *h.SessionConfig.CookieConfig
	cc.Name = oauthStateCookieName
	cc.MaxAge = oauthStateCookieMaxAge
	cc.SameSite = http.SameSiteLaxMode

	return cc
}

// IsAuthenticated checks the sessions to a valid session cookie
func (h *Handler) IsAuthenticated(req *http.Request) bool {
	if _, err := h.SessionConfig.SessionManager.Get(req, h.SessionConfig.CookieConfig.Name); err == nil {
		return true
	}

	return false
}

// GetGoogleLoginHandlers returns the google login and callback handlers
func (h *Handler) GetGoogleLoginHandlers() (http.Handler, http.Handler) {
	oauth2Config := h.getGoogleOauth2Config()

	loginHandler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		email := req.URL.Query().Get("email")
		if email != "" {
			orgStatus := h.orgEnforcementsForUser(req.Context(), email)
			if orgStatus != nil && orgStatus.Enforced {
				http.Redirect(w, req, fmt.Sprintf("/v1/sso/login?organization_id=%s", orgStatus.OrganizationID), http.StatusFound)

				return
			}
		}

		google.StateHandler(h.oauthStateCookieConfig(), google.LoginHandler(oauth2Config, nil)).ServeHTTP(w, req)
	})
	callbackHandler := google.StateHandler(h.oauthStateCookieConfig(), google.CallbackHandler(oauth2Config, h.issueGoogleSession(), nil))

	return loginHandler, callbackHandler
}

// issueGoogleSession issues a cookie session after successful Facebook login
func (h *Handler) issueGoogleSession() http.Handler {
	fn := func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()

		redirectURI, err := h.getRedirectURI(req)
		if err != nil {
			oauthLoginErrorWrapper(ctx, w, err, http.StatusInternalServerError)
			return
		}

		googleUser, err := google.UserFromContext(ctx)
		if err != nil {
			oauthLoginErrorWrapper(ctx, w, err, http.StatusInternalServerError)
			return
		}

		ctxWithToken := token.NewContextWithOauthTooToken(ctx, googleUser.Email)

		// check if users exists and create if not
		user, err := h.CheckAndCreateProviderUser(ctxWithToken, googleUser.Name, googleUser.Email, enums.AuthProviderGoogle, googleUser.Id, googleUser.Picture)
		if err != nil {
			oauthLoginErrorWrapper(ctx, w, err, http.StatusInternalServerError)
			return
		}

		if user.Edges.Setting.Status != enums.UserStatusActive {
			oauthLoginErrorWrapper(ctx, w, ErrLoginFailed, http.StatusBadRequest)
			return
		}

		// Create session with external data
		oauthReq := models.OauthTokenRequest{
			Email:            googleUser.Email,
			ExternalUserName: googleUser.Name,
			ExternalUserID:   googleUser.Id,
			AuthProvider:     googleProvider,
		}

		auth, err := h.AuthManager.GenerateOauthAuthSession(ctxWithToken, w, user, oauthReq)
		if err != nil {
			oauthLoginErrorWrapper(ctx, w, err, http.StatusInternalServerError)

			return
		}

		metrics.Logins.WithLabelValues("true").Inc()
		// remove cookie
		h.clearAuthFlowCookies(w, "redirect_to", oauthStateCookieName)

		http.Redirect(w, req, fmt.Sprintf("%s?session=%s", redirectURI, auth.Session), http.StatusFound) //nolint:gosec
	}

	return http.HandlerFunc(fn)
}

// GetGitHubLoginHandlers returns the github login and callback handlers
func (h *Handler) GetGitHubLoginHandlers() (http.Handler, http.Handler) {
	oauth2Config := h.getGithubOauth2Config()

	loginHandler := http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		email := req.URL.Query().Get("email")
		if email != "" {
			orgStatus := h.orgEnforcementsForUser(req.Context(), email)
			if orgStatus != nil && orgStatus.Enforced {
				http.Redirect(w, req, fmt.Sprintf("/v1/sso/login?organization_id=%s", orgStatus.OrganizationID), http.StatusFound)

				return
			}
		}

		github.StateHandler(h.oauthStateCookieConfig(), github.LoginHandler(oauth2Config, nil)).ServeHTTP(w, req)
	})
	callbackHandler := github.StateHandler(h.oauthStateCookieConfig(), github.CallbackHandler(oauth2Config, h.issueGitHubSession(), nil))

	return loginHandler, callbackHandler
}

// issueGitHubSession issues a cookie session after successful Facebook login
func (h *Handler) issueGitHubSession() http.Handler {
	fn := func(w http.ResponseWriter, req *http.Request) {
		ctx := req.Context()

		redirectURI, err := h.getRedirectURI(req)
		if err != nil {
			oauthLoginErrorWrapper(ctx, w, err, http.StatusInternalServerError)
			return
		}

		githubUser, err := github.UserFromContext(ctx)
		if err != nil {
			oauthLoginErrorWrapper(ctx, w, err, http.StatusInternalServerError)
			return
		}

		// we need the email to keep going, if its not there error the request
		if githubUser.Email == nil {
			oauthLoginErrorWrapper(ctx, w, ErrNoEmailFound, http.StatusBadRequest)
			return
		}

		ctxWithToken := token.NewContextWithOauthTooToken(ctx, *githubUser.Email)
		githubUserID := strconv.FormatInt(githubUser.GetID(), 10)

		// check if users exists and create if not, updates last seen of existing user
		user, err := h.CheckAndCreateProviderUser(ctxWithToken, githubUser.GetName(), *githubUser.Email, enums.AuthProviderGitHub, githubUserID, githubUser.GetAvatarURL())
		if err != nil {
			oauthLoginErrorWrapper(ctx, w, err, http.StatusInternalServerError)
			return
		}

		if user.Edges.Setting.Status != enums.UserStatusActive {
			oauthLoginErrorWrapper(ctx, w, ErrLoginFailed, http.StatusBadRequest)
			return
		}

		oauthReq := models.OauthTokenRequest{
			Email:            *githubUser.Email,
			ExternalUserName: githubUser.GetLogin(),
			ExternalUserID:   githubUserID,
			AuthProvider:     githubProvider,
		}

		auth, err := h.AuthManager.GenerateOauthAuthSession(ctxWithToken, w, user, oauthReq)
		if err != nil {
			oauthLoginErrorWrapper(ctx, w, err, http.StatusInternalServerError)

			return
		}

		metrics.RecordLogin(true)

		// remove cookie now that its in the context
		h.clearAuthFlowCookies(w, "redirect_to", oauthStateCookieName)

		// redirect with context set
		http.Redirect(w, req, fmt.Sprintf("%s?session=%s", redirectURI, auth.Session), http.StatusFound) //nolint:gosec
	}

	return http.HandlerFunc(fn)
}

// parseName attempts to parse a full name into first and last names of the user
func parseName(name string) (c ent.CreateUserInput) {
	if name == "" {
		return
	}

	parts := strings.Split(name, " ")
	c.FirstName = &parts[0]

	if len(parts) > 1 {
		c.LastName = new(strings.Join(parts[1:], " "))
	}

	return
}

// getRedirectURI checks headers for a request type, if not set, will default to the browser redirect url
func (h *Handler) getRedirectURI(req *http.Request) (string, error) {
	redirectURI := oauth.RedirectFromContext(req.Context())

	// use the default if it was not passed in
	if redirectURI == "" {
		redirectURI = h.OauthProvider.RedirectURL
	}

	if err := h.validateRedirectURI(redirectURI); err != nil {
		return "", err
	}

	return redirectURI, nil
}

// validateRedirectURI ensures the redirect URI is either a relative path or matches
// the host of the configured RedirectURL, preventing open redirect attacks
func (h *Handler) validateRedirectURI(redirectURI string) error {
	parsed, err := url.Parse(redirectURI)
	if err != nil {
		return ErrInvalidRedirectURI
	}

	// a relative path is safe only when rooted at a single slash: browsers resolve a
	// leading // or /\ as another host, which would carry the session off site
	if !parsed.IsAbs() {
		if !strings.HasPrefix(redirectURI, "/") || strings.HasPrefix(redirectURI, "//") || strings.HasPrefix(redirectURI, `/\`) {
			return ErrInvalidRedirectURI
		}

		return nil
	}

	allowed, err := url.Parse(h.OauthProvider.RedirectURL)
	if err != nil || allowed.Host == "" {
		return ErrInvalidRedirectURI
	}

	if parsed.Host != allowed.Host {
		return ErrInvalidRedirectURI
	}

	return nil
}

// oauthLoginErrorWrapper is a helper to wrap oauth login errors and record the failed login attempt
// in the metrics
func oauthLoginErrorWrapper(ctx context.Context, w http.ResponseWriter, err error, code int) {
	logx.FromContext(ctx).Error().Err(err).Msg("error during oauth login")

	if errors.Is(err, entval.ErrEmailNotAllowed) || errors.Is(err, ErrOauthAccountMismatch) {
		code = http.StatusBadRequest
	}

	metrics.RecordLogin(false)

	// return generic processing error for 500s
	if code == http.StatusInternalServerError {
		err = ErrProcessingRequest
	}

	http.Error(w, err.Error(), code)
}
