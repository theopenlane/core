package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/auth"
	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/rout"

	"github.com/theopenlane/core/common/enums"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenter"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/ent/privacy/rule"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	"github.com/theopenlane/core/v2/internal/oauthserver"
	"github.com/theopenlane/core/v2/internal/oauthserver/store"
	"github.com/theopenlane/core/v2/pkg/metrics"
	"github.com/theopenlane/core/v2/pkg/middleware/graphapi"
)

// oauthAccessTokenAuthentication is what getTokenType returns for OAuth access tokens, the caller still gets OAuth or OAuth app authentication
const oauthAccessTokenAuthentication auth.AuthenticationType = "oauth_access_token" //nolint:gosec

// redeemOAuthAccessToken loads an unused, unexpired OAuth access token, held reports an access grant token
func redeemOAuthAccessToken(ctx context.Context, conf *Options, token string) (t *ent.OauthToken, held bool, err error) {
	// the OAuth authorization server is disabled, so no OAuth token can be valid
	if conf.oauthTokens == nil {
		return nil, false, rout.ErrInvalidCredentials
	}

	t, err = store.Redeem(auth.WithInternalReadCrossOrgContext(ctx), conf.DBClient, conf.oauthTokens, token, iamoauth.KindAccess)

	switch {
	case errors.Is(err, store.ErrAccessGrantToken):
		return t, true, nil
	case errors.Is(err, iamoauth.ErrTokenInvalid):
		return nil, false, rout.ErrInvalidCredentials
	case errors.Is(err, store.ErrTokenConsumed) && t.AccessGrantID != "":
		return nil, false, ErrAccessGrantInactive
	case errors.Is(err, store.ErrTokenConsumed):
		return nil, false, ErrTokenRevoked
	case errors.Is(err, store.ErrTokenExpired) && t.AccessGrantID != "":
		return nil, false, ErrAccessGrantTokenExpired
	case errors.Is(err, store.ErrTokenExpired):
		return nil, false, rout.ErrExpiredCredentials
	case err != nil:
		return nil, false, err
	}

	return t, false, nil
}

// authenticateAccessGrantToken sets the caller of an access grant token while the grant is active
func authenticateAccessGrantToken(c echo.Context, conf *Options, token *ent.OauthToken) error {
	if !conf.AllowAnonymous {
		return ErrAnonymousAccessNotAllowed
	}

	if !WorkerTrustSecretPresented(c.Request(), conf.trustCenterWorkerTrustEnabled, conf.trustCenterWorkerTrustSecret) {
		return ErrTrustCenterWorkerRequired
	}

	ctx := c.Request().Context()

	grant, err := conf.DBClient.AccessGrant.Query().
		Where(
			accessgrant.ID(token.AccessGrantID),
			accessgrant.StatusEQ(enums.AccessGrantStatusActive),
			accessgrant.Or(accessgrant.ExpiresAtIsNil(), accessgrant.ExpiresAtGT(time.Now())),
			accessgrant.HasTrustCenterWith(trustcenter.HasSettingWith(trustcentersetting.APIAccessEnabled(true))),
		).
		Only(auth.WithInternalReadCrossOrgContext(ctx))

	switch {
	case ent.IsNotFound(err):
		return ErrAccessGrantInactive
	case err != nil:
		logx.FromContext(ctx).Error().Err(err).Msg("failed to query for the access grant of a token")

		return err
	}

	ctx = auth.WithCaller(ctx, auth.NewTrustCenterCaller(grant.OwnerID, authmanager.AnonAccessGrantJWTPrefix+grant.ID, grant.Name, grant.Email))
	ctx = auth.ActiveTrustCenterIDKey.Set(ctx, grant.TrustCenterID)
	c.SetRequest(c.Request().WithContext(ctx))

	metrics.RecordAuthentication(auth.OAuthAuthentication.String())

	return nil
}

// checkOAuthAccessToken returns the caller and grant of a redeemed OAuth access token for the request
// personal connections act as their user like a PAT, organization installs act as a service subject like an API token
func checkOAuthAccessToken(ctx context.Context, conf *Options, t *ent.OauthToken) (*auth.Caller, oauthserver.CallerGrant, error) {
	var none oauthserver.CallerGrant

	internalCtx := auth.WithInternalReadCrossOrgContext(ctx)

	// a token for another app, such as MCP, is exchanged for an API token by that app's server rather than used here
	if t.Resource != conf.oauthResource {
		return nil, none, rout.ErrInvalidCredentials
	}

	grant := t.Edges.OauthGrant

	marker := oauthserver.CallerGrant{
		ID:       grant.ID,
		Kind:     grant.Kind,
		ClientID: grant.ClientID,
		Access:   enums.OAuthAccessLevelWrite,
	}

	var caller *auth.Caller

	switch grant.Kind {
	case enums.OAuthGrantKindUser:
		// read from the grant, not the token, so a narrower re-consent applies at once
		marker.Access = grant.AccessLevel
		marker.Scopes = grant.Scopes

		role := getOrgRoleFunc(internalCtx, conf.DBClient, grant.UserID, grant.OwnerID)
		if role == nil {
			return nil, none, ErrOAuthUserNotMember
		}

		// like a PAT, a personal connection must be SSO authorized when the organization requires it of the user
		mustSSO, err := userMustSSOFunc(internalCtx, conf.DBClient, grant.OwnerID, grant.UserID)
		if err != nil {
			return nil, none, err
		}

		if mustSSO && grant.SSOAuthorizations[grant.OwnerID].IsZero() {
			return nil, none, ErrTokenSSORequired
		}

		user, err := conf.DBClient.User.Get(internalCtx, grant.UserID)
		if err != nil {
			return nil, none, rout.ErrInvalidCredentials
		}

		// applications never inherit system admin capabilities
		caller = &auth.Caller{
			SubjectID:          user.ID,
			SubjectName:        getSubjectName(user),
			SubjectEmail:       user.Email,
			OrganizationID:     grant.OwnerID,
			OrganizationIDs:    []string{grant.OwnerID},
			OrganizationRole:   *role,
			AuthenticationType: auth.OAuthAuthentication,
		}
	case enums.OAuthGrantKindOrganization:
		caller = &auth.Caller{
			SubjectID:          grant.ID,
			SubjectName:        fmt.Sprintf("app: %s", grant.ClientName),
			OrganizationID:     grant.OwnerID,
			OrganizationIDs:    []string{grant.OwnerID},
			AuthenticationType: auth.OAuthAppAuthentication,
		}
	default:
		return nil, none, rout.ErrInvalidCredentials
	}

	// usage tracking must not block the request, it runs as the new caller so the org interceptor scopes it to the grant's org
	updateCtx := auth.WithInternalOperationContext(auth.WithCaller(ctx, caller))
	if err := conf.DBClient.OauthGrant.UpdateOneID(grant.ID).SetLastUsedAt(time.Now()).Exec(updateCtx); err != nil {
		logx.FromContext(ctx).Warn().Err(err).Str("grant_id", grant.ID).Msg("unable to update oauth grant last used time")
	}

	return caller, marker, nil
}

// isOAuthAccessDenied reports whether err came from enforceOAuthAccess
func isOAuthAccessDenied(err error) bool {
	return errors.Is(err, ErrOAuthObjectLimited) || errors.Is(err, ErrOAuthAppRESTWrite) || errors.Is(err, rule.ErrOAuthAppReadOnly)
}

// enforceOAuthAccess rejects requests outside an application's access before they reach a handler
// read-only apps may only read, apps limited to specific objects may only use GraphQL, and every app changes data only through GraphQL
func enforceOAuthAccess(c echo.Context, g oauthserver.CallerGrant) error {
	method := c.Request().Method
	isRead := method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
	isGraphQL := graphapi.IsGraphQLRequest(c)

	if g.ReadLimited() && !isGraphQL && method != http.MethodOptions {
		return ErrOAuthObjectLimited
	}

	if g.Access != enums.OAuthAccessLevelWrite {
		if isRead || graphapi.CheckGraphReadRequest(c) {
			return nil
		}

		return rule.ErrOAuthAppReadOnly
	}

	if !isRead && !isGraphQL {
		return ErrOAuthAppRESTWrite
	}

	return nil
}
