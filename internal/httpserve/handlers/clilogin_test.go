package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/httpsling"
	"github.com/theopenlane/iam/auth"

	models "github.com/theopenlane/core/common/openapi"
)

const (
	cliAuthorizePath         = "/cli/authorize"
	cliAuthorizeDecisionPath = "/cli/authorize/decision"
	cliTokenPath             = "/cli/token"

	cliTestRequestKeyPrefix  = "cli:authorize:request:"
	cliTestCodeKeyPrefix     = "cli:authorize:code:"
	cliTestRedirectURI       = "http://127.0.0.1:53124/callback"
	cliTestState             = "cli-test-state"
	cliTestOrganizationParam = "organization_id"
	cliTestRequestTTL        = 10 * time.Minute
	cliTestCodeTTL           = time.Minute
)

// registerCLILoginHandlers registers the three CLI login endpoints without middleware, the caller is supplied on the request context
func (suite *HandlerTestSuite) registerCLILoginHandlers() {
	suite.registerTestHandler(http.MethodPost, cliAuthorizePath, suite.h.CLIAuthorizeHandler)
	suite.registerTestHandler(http.MethodPost, cliAuthorizeDecisionPath, suite.h.CLIAuthorizeDecisionHandler)
	suite.registerTestHandler(http.MethodPost, cliTokenPath, suite.h.CLITokenHandler)
}

// postCLILogin posts the body as JSON to the path, with the caller context when one is given, and decodes the response into out
func (suite *HandlerTestSuite) postCLILogin(t *testing.T, ctx context.Context, path string, in, out any) int {
	t.Helper()

	reqBody, err := json.Marshal(in)
	assert.NilError(t, err)

	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(reqBody)))
	req.Header.Set(httpsling.HeaderContentType, httpsling.ContentTypeJSONUTF8)

	if ctx != nil {
		req = req.WithContext(ctx)
	}

	recorder := httptest.NewRecorder()
	suite.e.ServeHTTP(recorder, req)

	res := recorder.Result()
	defer res.Body.Close()

	assert.NilError(t, json.NewDecoder(res.Body).Decode(out), recorder.Body.String())

	return res.StatusCode
}

// registerCLILogin registers a pending CLI login for the verifier, pinned to the organization when one is given, and returns its request id
func (suite *HandlerTestSuite) registerCLILogin(t *testing.T, verifier, organizationID string) string {
	t.Helper()

	var out models.CLIAuthorizeResponse

	status := suite.postCLILogin(t, nil, cliAuthorizePath, models.CLIAuthorizeRequest{
		CodeChallenge:       oauth2.S256ChallengeFromVerifier(verifier),
		CodeChallengeMethod: models.CodeChallengeMethodS256,
		RedirectURI:         cliTestRedirectURI,
		State:               cliTestState,
		OrganizationID:      organizationID,
	}, &out)
	assert.Assert(t, is.Equal(http.StatusOK, status))
	assert.Assert(t, out.RequestID != "")

	return out.RequestID
}

// approveCLILogin approves the pending CLI login as the caller in ctx and returns the code delivered on the loopback redirect
func (suite *HandlerTestSuite) approveCLILogin(t *testing.T, ctx context.Context, requestID string) string {
	t.Helper()

	var out models.CLIAuthorizeDecisionResponse

	status := suite.postCLILogin(t, ctx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: requestID, Approved: true}, &out)
	assert.Assert(t, is.Equal(http.StatusOK, status))

	redirect, err := url.Parse(out.RedirectURI)
	assert.NilError(t, err)

	code := redirect.Query().Get("code")
	assert.Assert(t, code != "")

	return code
}

func TestCLIAuthorizeHandler(t *testing.T) {
	suite := suite.setupParallelTest(t)
	suite.registerCLILoginHandlers()

	challenge := oauth2.S256ChallengeFromVerifier(oauth2.GenerateVerifier())

	valid := models.CLIAuthorizeRequest{
		CodeChallenge:       challenge,
		CodeChallengeMethod: models.CodeChallengeMethodS256,
		RedirectURI:         cliTestRedirectURI,
		State:               cliTestState,
	}

	accepted := []struct {
		name        string
		redirectURI string
	}{
		{name: "loopback ip with port and path", redirectURI: cliTestRedirectURI},
		{name: "loopback ip without port", redirectURI: "http://127.0.0.1"},
		{name: "localhost with port", redirectURI: "http://localhost:8085"},
	}

	for _, tc := range accepted {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			in := valid
			in.RedirectURI = tc.redirectURI

			var out models.CLIAuthorizeResponse

			status := suite.postCLILogin(t, nil, cliAuthorizePath, in, &out)
			assert.Assert(t, is.Equal(http.StatusOK, status))
			assert.Check(t, out.Success)
			assert.Assert(t, out.RequestID != "")

			query := url.Values{}
			query.Set("request", out.RequestID)
			assert.Check(t, is.Equal("http://console.example/cli/authorize?"+query.Encode(), out.AuthorizeURL))

			ttl, err := suite.h.RedisClient.TTL(context.Background(), cliTestRequestKeyPrefix+out.RequestID).Result()
			assert.NilError(t, err)
			assert.Check(t, ttl > 0 && ttl <= cliTestRequestTTL, "request ttl %s", ttl)
		})
	}

	t.Run("carries a requested organization on the authorize url", func(t *testing.T) {
		in := valid
		in.OrganizationID = "01J4EXD5MM60CX4YNYN0DEE3Y1"

		var out models.CLIAuthorizeResponse

		status := suite.postCLILogin(t, nil, cliAuthorizePath, in, &out)
		assert.Assert(t, is.Equal(http.StatusOK, status))
		assert.Assert(t, out.RequestID != "")

		authorize, err := url.Parse(out.AuthorizeURL)
		assert.NilError(t, err)
		assert.Check(t, is.Equal("console.example", authorize.Host))
		assert.Check(t, is.Equal(cliAuthorizePath, authorize.Path))

		query := authorize.Query()
		assert.Check(t, is.Len(query, 2))
		assert.Check(t, is.Equal(out.RequestID, query.Get("request")))
		assert.Check(t, is.Equal(in.OrganizationID, query.Get(cliTestOrganizationParam)))
	})

	rejected := []struct {
		name   string
		mutate func(in *models.CLIAuthorizeRequest)
	}{
		{name: "https loopback redirect", mutate: func(in *models.CLIAuthorizeRequest) { in.RedirectURI = "https://127.0.0.1:53124" }},
		{name: "non loopback host", mutate: func(in *models.CLIAuthorizeRequest) { in.RedirectURI = "http://example.com:53124" }},
		{name: "loopback prefix on another host", mutate: func(in *models.CLIAuthorizeRequest) { in.RedirectURI = "http://127.0.0.1.example.com" }},
		{name: "loopback as userinfo of another host", mutate: func(in *models.CLIAuthorizeRequest) { in.RedirectURI = "http://127.0.0.1@example.com" }},
		{name: "loopback with userinfo", mutate: func(in *models.CLIAuthorizeRequest) { in.RedirectURI = "http://user@127.0.0.1:53124" }},
		{name: "ipv6 loopback", mutate: func(in *models.CLIAuthorizeRequest) { in.RedirectURI = "http://[::1]:53124" }},
		{name: "custom scheme", mutate: func(in *models.CLIAuthorizeRequest) { in.RedirectURI = "openlane://127.0.0.1" }},
		{name: "relative redirect", mutate: func(in *models.CLIAuthorizeRequest) { in.RedirectURI = "/callback" }},
		{name: "missing redirect", mutate: func(in *models.CLIAuthorizeRequest) { in.RedirectURI = "" }},
		{name: "plain challenge method", mutate: func(in *models.CLIAuthorizeRequest) { in.CodeChallengeMethod = "plain" }},
		{name: "lowercase challenge method", mutate: func(in *models.CLIAuthorizeRequest) { in.CodeChallengeMethod = "s256" }},
		{name: "missing challenge method", mutate: func(in *models.CLIAuthorizeRequest) { in.CodeChallengeMethod = "" }},
		{name: "missing challenge", mutate: func(in *models.CLIAuthorizeRequest) { in.CodeChallenge = "" }},
		{name: "challenge that is not a sha256 digest", mutate: func(in *models.CLIAuthorizeRequest) { in.CodeChallenge = "too-short" }},
		{name: "challenge that is not base64url", mutate: func(in *models.CLIAuthorizeRequest) { in.CodeChallenge = strings.Repeat("+", len(challenge)) }},
		{name: "missing state", mutate: func(in *models.CLIAuthorizeRequest) { in.State = "" }},
	}

	for _, tc := range rejected {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			in := valid
			tc.mutate(&in)

			var out models.CLIAuthorizeResponse

			status := suite.postCLILogin(t, nil, cliAuthorizePath, in, &out)
			assert.Check(t, is.Equal(http.StatusBadRequest, status))
			assert.Check(t, !out.Success)
			assert.Check(t, is.Equal("", out.RequestID))
			assert.Check(t, is.Equal("", out.AuthorizeURL))
		})
	}
}

func TestCLIAuthorizeDecisionHandler(t *testing.T) {
	suite := suite.setupParallelTest(t)
	suite.registerCLILoginHandlers()

	user := suite.userBuilderWithInput(context.Background(), &userInput{confirmedUser: true})

	callerWithAuthType := func(authType auth.AuthenticationType) context.Context {
		return auth.NewTestContextWithOrgID(user.ID, user.OrganizationID, func(c *auth.Caller) {
			c.AuthenticationType = authType
		})
	}

	unauthorized := []struct {
		name string
		ctx  context.Context
	}{
		{name: "no caller", ctx: nil},
		{name: "personal access token", ctx: callerWithAuthType(auth.PATAuthentication)},
		{name: "api token", ctx: callerWithAuthType(auth.APITokenAuthentication)},
		{name: "session pending tfa enrollment", ctx: auth.NewTestContextWithOrgID(user.ID, user.OrganizationID, func(c *auth.Caller) {
			c.TFAEnrollmentRequired = true
		})},
	}

	for _, tc := range unauthorized {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			requestID := suite.registerCLILogin(t, oauth2.GenerateVerifier(), "")

			var out models.CLIAuthorizeDecisionResponse

			status := suite.postCLILogin(t, tc.ctx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: requestID, Approved: true}, &out)
			assert.Check(t, is.Equal(http.StatusUnauthorized, status))
			assert.Check(t, is.Equal("", out.RedirectURI))

			// an unauthorized caller must not consume the pending request
			exists, err := suite.h.RedisClient.Exists(context.Background(), cliTestRequestKeyPrefix+requestID).Result()
			assert.NilError(t, err)
			assert.Check(t, is.Equal(int64(1), exists))
		})
	}

	t.Run("rejects a missing request id", func(t *testing.T) {
		var out models.CLIAuthorizeDecisionResponse

		status := suite.postCLILogin(t, user.UserCtx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{Approved: true}, &out)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal("", out.RedirectURI))
	})

	t.Run("rejects an unknown request", func(t *testing.T) {
		var out models.CLIAuthorizeDecisionResponse

		status := suite.postCLILogin(t, user.UserCtx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: "unknown", Approved: true}, &out)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal("", out.RedirectURI))
	})

	t.Run("rejects an expired request", func(t *testing.T) {
		requestID := suite.registerCLILogin(t, oauth2.GenerateVerifier(), "")

		// the test redis does not advance time, so expiry is the removal redis performs when the ttl asserted on registration elapses
		assert.NilError(t, suite.h.RedisClient.Del(context.Background(), cliTestRequestKeyPrefix+requestID).Err())

		var out models.CLIAuthorizeDecisionResponse

		status := suite.postCLILogin(t, user.UserCtx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: requestID, Approved: true}, &out)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal("", out.RedirectURI))
	})

	t.Run("approve issues a single use code and consumes the request", func(t *testing.T) {
		requestID := suite.registerCLILogin(t, oauth2.GenerateVerifier(), "")

		var out models.CLIAuthorizeDecisionResponse

		status := suite.postCLILogin(t, user.UserCtx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: requestID, Approved: true}, &out)
		assert.Assert(t, is.Equal(http.StatusOK, status))
		assert.Check(t, out.Success)

		redirect, err := url.Parse(out.RedirectURI)
		assert.NilError(t, err)
		assert.Check(t, is.Equal("http", redirect.Scheme))
		assert.Check(t, is.Equal("127.0.0.1:53124", redirect.Host))
		assert.Check(t, is.Equal("/callback", redirect.Path))

		// only the code and the state travel in the url, never a token
		query := redirect.Query()
		assert.Check(t, is.Len(query, 2))
		assert.Check(t, is.Equal(cliTestState, query.Get("state")))

		code := query.Get("code")
		assert.Assert(t, code != "")

		ttl, err := suite.h.RedisClient.TTL(context.Background(), cliTestCodeKeyPrefix+code).Result()
		assert.NilError(t, err)
		assert.Check(t, ttl > 0 && ttl <= cliTestCodeTTL, "code ttl %s", ttl)

		for _, approved := range []bool{true, false} {
			var again models.CLIAuthorizeDecisionResponse

			status = suite.postCLILogin(t, user.UserCtx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: requestID, Approved: approved}, &again)
			assert.Check(t, is.Equal(http.StatusBadRequest, status))
			assert.Check(t, is.Equal("", again.RedirectURI))
		}
	})

	t.Run("deny returns the error and consumes the request", func(t *testing.T) {
		requestID := suite.registerCLILogin(t, oauth2.GenerateVerifier(), "")

		var out models.CLIAuthorizeDecisionResponse

		status := suite.postCLILogin(t, user.UserCtx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: requestID}, &out)
		assert.Assert(t, is.Equal(http.StatusOK, status))

		redirect, err := url.Parse(out.RedirectURI)
		assert.NilError(t, err)
		assert.Check(t, is.Equal("127.0.0.1:53124", redirect.Host))

		query := redirect.Query()
		assert.Check(t, is.Len(query, 2))
		assert.Check(t, is.Equal(models.CLIAuthorizeDenied, query.Get("error")))
		assert.Check(t, is.Equal(cliTestState, query.Get("state")))

		var again models.CLIAuthorizeDecisionResponse

		status = suite.postCLILogin(t, user.UserCtx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: requestID, Approved: true}, &again)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal("", again.RedirectURI))
	})

	otherOrgCtx := auth.NewTestContextWithOrgID(user.ID, user.PersonalOrgID)

	t.Run("approve from another organization is forbidden and consumes the request", func(t *testing.T) {
		requestID := suite.registerCLILogin(t, oauth2.GenerateVerifier(), user.OrganizationID)

		var out models.CLIAuthorizeDecisionResponse

		status := suite.postCLILogin(t, otherOrgCtx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: requestID, Approved: true}, &out)
		assert.Check(t, is.Equal(http.StatusForbidden, status))
		assert.Check(t, !out.Success)
		assert.Check(t, is.Equal("", out.RedirectURI))

		var again models.CLIAuthorizeDecisionResponse

		status = suite.postCLILogin(t, user.UserCtx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: requestID, Approved: true}, &again)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal("", again.RedirectURI))
	})

	t.Run("deny from another organization still returns the error", func(t *testing.T) {
		requestID := suite.registerCLILogin(t, oauth2.GenerateVerifier(), user.OrganizationID)

		var out models.CLIAuthorizeDecisionResponse

		status := suite.postCLILogin(t, otherOrgCtx, cliAuthorizeDecisionPath, models.CLIAuthorizeDecisionRequest{RequestID: requestID}, &out)
		assert.Assert(t, is.Equal(http.StatusOK, status))

		redirect, err := url.Parse(out.RedirectURI)
		assert.NilError(t, err)
		assert.Check(t, is.Equal("127.0.0.1:53124", redirect.Host))

		query := redirect.Query()
		assert.Check(t, is.Len(query, 2))
		assert.Check(t, is.Equal(models.CLIAuthorizeDenied, query.Get("error")))
		assert.Check(t, is.Equal(cliTestState, query.Get("state")))
	})
}

func TestCLITokenHandler(t *testing.T) {
	suite := suite.setupParallelTest(t)
	suite.registerCLILoginHandlers()

	user := suite.userBuilderWithInput(context.Background(), &userInput{confirmedUser: true})

	t.Run("exchanges the code once for a session bound to the approving user and organization", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		code := suite.approveCLILogin(t, user.UserCtx, suite.registerCLILogin(t, verifier, ""))

		var out models.LoginResponse

		status := suite.postCLILogin(t, nil, cliTokenPath, models.CLITokenRequest{Code: code, CodeVerifier: verifier}, &out)
		assert.Assert(t, is.Equal(http.StatusOK, status))
		assert.Check(t, out.Success)
		assert.Check(t, out.AccessToken != "")
		assert.Check(t, out.RefreshToken != "")
		assert.Check(t, out.Session != "")

		claims := accessTokenClaims(t, out.AccessToken)
		assert.Check(t, is.Equal(user.ID, claims["user_id"]))
		assert.Check(t, is.Equal(user.OrganizationID, claims["org"]))

		_, enrollment := claims["tfa_enrollment_required"]
		assert.Check(t, !enrollment)

		_, ssoRestricted := claims["sso_org"]
		assert.Check(t, !ssoRestricted)

		var replay models.LoginResponse

		status = suite.postCLILogin(t, nil, cliTokenPath, models.CLITokenRequest{Code: code, CodeVerifier: verifier}, &replay)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal(models.AuthData{}, replay.AuthData))
	})

	t.Run("exchanges a code approved by an sso session for a session restricted to the same organization", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		ssoCtx := auth.WithCallerSSOOrganization(user.UserCtx, user.OrganizationID)
		code := suite.approveCLILogin(t, ssoCtx, suite.registerCLILogin(t, verifier, ""))

		var out models.LoginResponse

		status := suite.postCLILogin(t, nil, cliTokenPath, models.CLITokenRequest{Code: code, CodeVerifier: verifier}, &out)
		assert.Assert(t, is.Equal(http.StatusOK, status))

		claims := accessTokenClaims(t, out.AccessToken)
		assert.Check(t, is.Equal(user.OrganizationID, claims["org"]))
		assert.Check(t, is.Equal(user.OrganizationID, claims["sso_org"]))
	})

	t.Run("exchanges a code approved in the requested organization for a session in that organization", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		code := suite.approveCLILogin(t, user.UserCtx, suite.registerCLILogin(t, verifier, user.OrganizationID))

		var out models.LoginResponse

		status := suite.postCLILogin(t, nil, cliTokenPath, models.CLITokenRequest{Code: code, CodeVerifier: verifier}, &out)
		assert.Assert(t, is.Equal(http.StatusOK, status))
		assert.Check(t, out.Success)

		claims := accessTokenClaims(t, out.AccessToken)
		assert.Check(t, is.Equal(user.ID, claims["user_id"]))
		assert.Check(t, is.Equal(user.OrganizationID, claims["org"]))
	})

	t.Run("rejects the wrong verifier and burns the code", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		code := suite.approveCLILogin(t, user.UserCtx, suite.registerCLILogin(t, verifier, ""))

		var out models.LoginResponse

		status := suite.postCLILogin(t, nil, cliTokenPath, models.CLITokenRequest{Code: code, CodeVerifier: oauth2.GenerateVerifier()}, &out)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal(models.AuthData{}, out.AuthData))

		var retry models.LoginResponse

		status = suite.postCLILogin(t, nil, cliTokenPath, models.CLITokenRequest{Code: code, CodeVerifier: verifier}, &retry)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal(models.AuthData{}, retry.AuthData))
	})

	t.Run("rejects the challenge sent as the verifier", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		code := suite.approveCLILogin(t, user.UserCtx, suite.registerCLILogin(t, verifier, ""))

		var out models.LoginResponse

		status := suite.postCLILogin(t, nil, cliTokenPath, models.CLITokenRequest{Code: code, CodeVerifier: oauth2.S256ChallengeFromVerifier(verifier)}, &out)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal(models.AuthData{}, out.AuthData))
	})

	t.Run("rejects an expired code", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		code := suite.approveCLILogin(t, user.UserCtx, suite.registerCLILogin(t, verifier, ""))

		// the test redis does not advance time, so expiry is the removal redis performs when the ttl asserted on approval elapses
		assert.NilError(t, suite.h.RedisClient.Del(context.Background(), cliTestCodeKeyPrefix+code).Err())

		var out models.LoginResponse

		status := suite.postCLILogin(t, nil, cliTokenPath, models.CLITokenRequest{Code: code, CodeVerifier: verifier}, &out)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal(models.AuthData{}, out.AuthData))
	})

	t.Run("rejects a request id used as the code", func(t *testing.T) {
		verifier := oauth2.GenerateVerifier()
		requestID := suite.registerCLILogin(t, verifier, "")

		var out models.LoginResponse

		status := suite.postCLILogin(t, nil, cliTokenPath, models.CLITokenRequest{Code: requestID, CodeVerifier: verifier}, &out)
		assert.Check(t, is.Equal(http.StatusBadRequest, status))
		assert.Check(t, is.Equal(models.AuthData{}, out.AuthData))
	})

	rejected := []struct {
		name string
		in   models.CLITokenRequest
	}{
		{name: "unknown code", in: models.CLITokenRequest{Code: "unknown", CodeVerifier: oauth2.GenerateVerifier()}},
		{name: "missing code", in: models.CLITokenRequest{CodeVerifier: oauth2.GenerateVerifier()}},
		{name: "missing verifier", in: models.CLITokenRequest{Code: "unknown"}},
	}

	for _, tc := range rejected {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			var out models.LoginResponse

			status := suite.postCLILogin(t, nil, cliTokenPath, tc.in, &out)
			assert.Check(t, is.Equal(http.StatusBadRequest, status))
			assert.Check(t, is.Equal(models.AuthData{}, out.AuthData))
		})
	}
}
