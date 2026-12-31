package auth

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/golang-jwt/jwt/v5"
	"github.com/theopenlane/iam/tokens"
	"github.com/vektah/gqlparser/v2/ast"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestWebSocketSession(t *testing.T) {
	newSession := func(t *testing.T, req context.Context) (context.Context, *tokens.MockValidator) {
		t.Helper()

		claims := &tokens.Claims{
			UserID:    "support",
			OrgID:     "org",
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		}

		validator := &tokens.MockValidator{
			OnVerify: func(string) (*tokens.Claims, error) {
				return claims, nil
			},
		}

		opts := NewAuthOptions(WithValidator(validator), WithSupportIdentity("support", "", ""))
		payload := transport.InitPayload{"Authorization": "Bearer test"}

		ctx, err := AuthenticateTransport(req, payload, &opts)
		assert.NilError(t, err)

		return ctx, validator
	}

	t.Run("idle connection expires without polling", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			ctx, validator := newSession(t, t.Context())

			time.Sleep(time.Hour)
			synctest.Wait()

			assert.Check(t, is.Equal(1, validator.Calls["VerifyWithContext"]))
			assert.Check(t, is.ErrorIs(ctx.Err(), context.DeadlineExceeded))
		})
	})

	t.Run("revoked token blocks the next subscription event", func(t *testing.T) {
		ctx, validator := newSession(t, t.Context())

		op := graphql.WithOperationContext(ctx, &graphql.OperationContext{
			Operation: &ast.OperationDefinition{Operation: ast.Subscription},
		})

		responses := CheckUserAccess(op, func(context.Context) graphql.ResponseHandler {
			return func(context.Context) *graphql.Response {
				return &graphql.Response{}
			}
		})

		assert.Assert(t, responses(op) != nil)

		validator.OnVerify = func(string) (*tokens.Claims, error) {
			return nil, ErrTokenRevoked
		}

		assert.Check(t, responses(op) == nil)
		assert.Check(t, is.ErrorIs(ctx.Err(), context.Canceled))
	})

	t.Run("disconnect cancels the session", func(t *testing.T) {
		req, disconnect := context.WithCancel(t.Context())
		ctx, _ := newSession(t, req)

		disconnect()

		assert.Check(t, is.ErrorIs(ctx.Err(), context.Canceled))
	})
}
