package auth

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/auth"
	"github.com/vektah/gqlparser/v2/ast"
)

// BlockNonTrustCenterAnonymous is middleware that rejects anonymous JWT callers
// that are not trust center tokens. Trust center anon callers (CapTrustCenterAnonymous)
// and all regular authenticated users are allowed through
// This prevents questionnaires and other non-user JWTs from
// access the API data with the JWT
func BlockNonTrustCenterAnonymous() echo.MiddlewareFunc {
	return BlockAnonymous(auth.CapTrustCenterAnonymous)
}

// CheckUserAccess validates each websocket connection is still being held by a user with
// the right access.
func CheckUserAccess(ctx context.Context, operation graphql.OperationHandler) graphql.ResponseHandler {
	isValid, ok := websocketUserAccessKey.Get(ctx)
	if ok && !isValid() {
		// prevents infinite websocket looping
		return graphql.OneShot(nil)
	}

	nextHandler := operation(ctx)
	if !ok || graphql.GetOperationContext(ctx).Operation.Operation != ast.Subscription {
		return nextHandler
	}

	return func(ctx context.Context) *graphql.Response {
		response := nextHandler(ctx)
		if !isValid() {
			return nil
		}

		return response
	}
}
