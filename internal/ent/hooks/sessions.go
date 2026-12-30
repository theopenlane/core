package hooks

import (
	"context"

	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/echox/middleware/echocontext"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	"github.com/theopenlane/logx"
)

// updateUserAuthSession updates the user session with the new org ID
// and sets updated auth cookies
func updateUserAuthSession(ctx context.Context, am *authmanager.Client, newOrgID string) (context.Context, error) {
	if am == nil {
		logx.FromContext(ctx).Error().Msg("auth manager is nil, unable to update user auth session")

		return ctx, ErrInternalServerError
	}

	sessionCaller, ok := auth.CallerFromContext(ctx)
	if !ok {
		return ctx, auth.ErrNoAuthUser
	}

	// only a user signed in with their own session is issued a new one, tokens and impersonation sessions are not
	if _, interactive := auth.InteractiveUserCallerFromContext(ctx); !interactive {
		return ctx, nil
	}

	if sessionCaller.SSOOrganizationID != "" {
		return ctx, nil
	}

	user, err := generated.FromContext(ctx).User.
		Query().
		WithSetting().
		Where(user.ID(sessionCaller.SubjectID)).
		Only(ctx)
	if err != nil {
		return ctx, err
	}

	ec, err := echocontext.EchoContextFromContext(ctx)
	if err != nil {
		return ctx, err
	}

	// generate a new auth session with the new org ID
	// this will also set the session cookie
	out, err := am.GenerateUserAuthSessionWithOrg(ctx, ec.Response().Writer, user, newOrgID, false)
	if err != nil {
		return ctx, err
	}

	// add the organization ID to the authenticated user context
	sessionCaller.OrganizationID = newOrgID

	ctx, err = auth.SetOrganizationIDInAuthContext(ctx, newOrgID)
	if err != nil {
		return ctx, err
	}

	// set the auth cookies
	auth.SetAuthCookies(ec.Response().Writer, out.AccessToken, out.RefreshToken, *am.GetSessionConfig().CookieConfig)

	// update the context with the new tokens and session
	ctx = auth.WithAccessToken(ctx, out.AccessToken)
	ctx = auth.WithRefreshToken(ctx, out.RefreshToken)

	return ctx, nil
}
