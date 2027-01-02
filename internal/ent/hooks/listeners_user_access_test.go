//go:build test

package hooks_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	"github.com/golang-jwt/jwt/v5"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/sessions"
	"github.com/theopenlane/iam/tokens"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/entityops"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	coreutils "github.com/theopenlane/core/v2/internal/testutils"
)

// TestUserAccessListenerRevokesAccess verifies the handler revokes issued tokens and removes stored sessions
// once a user is no longer active, and leaves an active user's access alone
func TestUserAccessListenerRevokesAccess(t *testing.T) {
	s := suite.setupTest(t)

	redisClient := coreutils.NewRedisClient()

	tm, err := coreutils.CreateTokenManager(-15 * time.Minute) //nolint:mnd
	assert.NilError(t, err)

	tm.WithBlacklist(tokens.NewRedisTokenBlacklist(redisClient, "user-access-test:"))

	sc := sessions.NewSessionConfig(coreutils.CreateSessionManager(), sessions.WithPersistence(redisClient))
	sc.CookieConfig = sessions.DebugOnlyCookieConfig

	opts := append(slices.Clone(s.opts), generated.TokenManager(tm), generated.SessionConfig(&sc))

	client, err := generated.Open(dialect.Postgres, s.tf.URI, opts...)
	assert.NilError(t, err)

	t.Cleanup(func() { assert.NilError(t, client.Close()) })

	listener, ok := hooks.UserAccessListeners()[0].(entityops.MutationListener)
	assert.Assert(t, ok)

	ctx := context.Background()

	// iat has second precision, so the token is backdated instead of waiting out the cutoff second
	issueAccess := func(t *testing.T, userID string) (string, string) {
		claims := &tokens.Claims{Subject: userID, UserID: userID}

		token, err := tm.CreateAccessToken(claims)
		assert.NilError(t, err)

		claims.IssuedAt = jwt.NewNumericDate(time.Now().Add(-time.Minute))

		access, err := tm.Sign(token)
		assert.NilError(t, err)

		rec := httptest.NewRecorder()

		_, err = sc.CreateAndStoreSession(ctx, rec, userID)
		assert.NilError(t, err)

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		for _, c := range rec.Result().Cookies() {
			req.AddCookie(c)
		}

		session, err := sc.SessionManager.Get(req, sc.CookieConfig.Name)
		assert.NilError(t, err)

		sessionID := sc.SessionManager.GetSessionIDFromCookie(session)

		exists, err := sc.RedisStore.Exists(ctx, sessionID)
		assert.NilError(t, err)
		assert.Assert(t, is.Equal(int64(1), exists))

		_, err = tm.Verify(access)
		assert.NilError(t, err)

		return access, sessionID
	}

	handle := func(settingID string) error {
		return listener.Handle(entityops.Invocation{
			Context:  auth.WithInternalReadContext(ctx),
			Client:   client,
			EntityID: settingID,
		}, entityops.MutationPayload{})
	}

	t.Run("suspended user loses tokens and sessions", func(t *testing.T) {
		user := s.withT(t).seedUser()
		access, sessionID := issueAccess(t, user.ID)

		err := client.UserSetting.UpdateOneID(user.Edges.Setting.ID).
			SetStatus(enums.UserStatusSuspended).
			Exec(auth.WithInternalOperationContext(ctx))
		assert.NilError(t, err)

		assert.NilError(t, handle(user.Edges.Setting.ID))

		_, err = tm.Verify(access)
		assert.Check(t, is.ErrorIs(err, tokens.ErrTokenInvalid))

		exists, err := sc.RedisStore.Exists(ctx, sessionID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(int64(0), exists))
	})

	t.Run("active user keeps tokens and sessions", func(t *testing.T) {
		user := s.withT(t).seedUser()
		access, sessionID := issueAccess(t, user.ID)

		assert.NilError(t, handle(user.Edges.Setting.ID))

		_, err := tm.Verify(access)
		assert.Check(t, err)

		exists, err := sc.RedisStore.Exists(ctx, sessionID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(int64(1), exists))
	})
}
