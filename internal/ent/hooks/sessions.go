package hooks

import (
	"context"

	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/echox/middleware/echocontext"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/ent/generated/usersetting"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	"github.com/theopenlane/core/v2/internal/ssoenforcement"
	sso "github.com/theopenlane/core/v2/pkg/ssoutils"
	"github.com/theopenlane/logx"
)

// sessionOrgAfterDelete returns the organization to sign the user into after a delete, their personal organization
// is used when the given organization needs an SSO login or two factor authentication the user has not set up
func sessionOrgAfterDelete(ctx context.Context, client *generated.Client, orgID string) (string, error) {
	userID, err := auth.GetSubjectIDFromContext(ctx)
	if err != nil {
		return "", err
	}

	// not found means the user only reaches the organization through a parent, so its requirements cannot be checked
	allowed, err := canIssueSession(ctx, client, orgID, userID)
	if err != nil && !generated.IsNotFound(err) {
		return "", err
	}

	if allowed {
		return orgID, nil
	}

	// the read is internal because the session is not for the personal organization, it is pinned to the user
	return client.Organization.Query().
		Where(
			organization.PersonalOrg(true),
			organization.HasMembersWith(orgmembership.UserID(userID)),
		).
		OnlyID(auth.WithInternalReadContext(ctx))
}

// canIssueSession reports whether the user can be signed into the organization without another login step
func canIssueSession(ctx context.Context, client *generated.Client, orgID, userID string) (bool, error) {
	in, _, err := ssoenforcement.LoadEnforcement(ctx, client, orgID, userID, "")
	if err != nil {
		return false, err
	}

	decision := sso.Evaluate(in)
	if decision.MustSSO {
		return false, nil
	}

	if !decision.TFARequired {
		return true, nil
	}

	return client.UserSetting.Query().
		Where(
			usersetting.UserID(userID),
			usersetting.IsTfaEnabled(true),
		).
		Exist(auth.WithInternalReadContext(ctx))
}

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
