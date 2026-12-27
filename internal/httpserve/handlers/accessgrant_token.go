package handlers

import (
	"strings"
	"time"

	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/auth"
	iamoauth "github.com/theopenlane/iam/oauthserver"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/rout"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
)

const (
	// AccessGrantTokenClientID is the client_id of the tokens issued to the holders of access grants
	AccessGrantTokenClientID = "trust_center"
	// accessGrantTokenTTL is how long a token issued for an access grant is valid, unless the grant expires sooner
	accessGrantTokenTTL = 365 * 24 * time.Hour
)

// CreateAccessGrantToken issues an API token to the holder of an active access grant, who presents a link sent for
// the grant. The token gives the access the grant gives for as long as the grant gives it, up to a year
func (h *Handler) CreateAccessGrantToken(ctx echo.Context) error {
	reqCtx := ctx.Request().Context()

	if h.OAuthTokens == nil {
		return h.BadRequest(ctx, ErrAccessGrantTokensNotEnabled)
	}

	caller, trustCenterID, ok := auth.GetTrustCenterUserCaller(reqCtx)
	if !ok {
		return h.Unauthorized(ctx, ErrAccessGrantLinkRequired)
	}

	// a token is not renewed with itself, its holder confirms their address again once it expires
	bearer, err := auth.GetBearerToken(ctx)
	if err != nil || iamoauth.IsAccessToken(bearer) {
		return h.Unauthorized(ctx, ErrAccessGrantLinkRequired)
	}

	grantID, held := strings.CutPrefix(caller.SubjectID, authmanager.AnonAccessGrantJWTPrefix)
	if !held {
		return h.Unauthorized(ctx, ErrAccessGrantLinkRequired)
	}

	grant, err := h.DBClient.AccessGrant.Query().
		Where(
			accessgrant.ID(grantID),
			accessgrant.TrustCenterID(trustCenterID),
			accessgrant.StatusEQ(enums.AccessGrantStatusActive),
		).
		Only(utils.WithOrgInternalReadCaller(reqCtx, caller.OrganizationID))

	switch {
	case ent.IsNotFound(err):
		return h.Unauthorized(ctx, ErrAccessGrantLinkRequired)
	case err != nil:
		logx.FromContext(reqCtx).Error().Err(err).Msg("failed to load access grant to issue a token for")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	// API access is off until the trust center turns it on
	enabled, err := h.DBClient.TrustCenterSetting.Query().
		Where(
			trustcentersetting.TrustCenterID(trustCenterID),
			trustcentersetting.EnvironmentEQ(enums.TrustCenterEnvironmentLive),
			trustcentersetting.APIAccessEnabled(true),
		).
		Exist(utils.WithOrgInternalReadCaller(reqCtx, caller.OrganizationID))

	switch {
	case err != nil:
		logx.FromContext(reqCtx).Error().Err(err).Msg("failed to check whether api access is enabled for the trust center")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	case !enabled:
		return h.BadRequest(ctx, ErrAccessGrantTokensNotEnabled)
	}

	expiresAt := time.Now().Add(accessGrantTokenTTL)
	if grant.ExpiresAt != nil && grant.ExpiresAt.Before(expiresAt) {
		expiresAt = *grant.ExpiresAt
	}

	raw, create, err := h.newOAuthToken(iamoauth.KindAccess, iamoauth.WithExpiresAt(expiresAt))
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("failed to issue access grant token")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	if err := create.
		SetClientID(AccessGrantTokenClientID).
		SetAccessGrantID(grant.ID).
		Exec(auth.WithInternalOperationContext(reqCtx)); err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("failed to store access grant token")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	return h.Created(ctx, models.AccessGrantTokenReply{
		Reply:       rout.Reply{Success: true},
		AccessToken: raw,
		TokenType:   iamoauth.TokenTypeBearer,
		ExpiresAt:   expiresAt,
	})
}
