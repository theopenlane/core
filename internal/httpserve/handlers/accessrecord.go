package handlers

import (
	"context"
	"net/url"
	"strings"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/samber/lo"
	echo "github.com/theopenlane/echox"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/tokens"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/rout"
	"github.com/theopenlane/utils/ulids"

	models "github.com/theopenlane/core/common/openapi"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessevent"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenter"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	"github.com/theopenlane/core/v2/internal/integrations/definitions/email"
	"github.com/theopenlane/core/v2/internal/trustcenterurl"
	"github.com/theopenlane/core/v2/pkg/federaldomains"
	"github.com/theopenlane/core/v2/pkg/shortlinks"
	"github.com/theopenlane/core/v2/pkg/ssoutils"
	"github.com/theopenlane/core/v2/pkg/urlx"
)

const (
	// accessRecordRequestMessage is the reply to every accepted request for a record of access, whatever came of it
	accessRecordRequestMessage = "If this trust center holds a record of access for the email address, a link to download it has been sent"
	// accessRecordLinkKeyPrefix scopes the cooldown of the record link to one email address of one trust center
	accessRecordLinkKeyPrefix = "accessrecord:link:"
	// accessRecordLinkCooldown is how long an email address waits before it is sent another record link
	accessRecordLinkCooldown = 5 * time.Minute
	// accessRecordMonths is how many months of access a record covers
	accessRecordMonths = 6
)

// RequestAccessRecord emails a person the link to the record of their own access to the trust center the request
// came through. The link is sent only to an address of a federal agency the trust center holds access events for,
// and the reply never tells whether it was
func (h *Handler) RequestAccessRecord(ctx echo.Context) error {
	in, err := BindAndValidate[models.AccessRecordRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := ctx.Request().Context()

	caller, ok := auth.CallerFromContext(reqCtx)
	trustCenterID, _ := auth.ActiveTrustCenterIDKey.Get(reqCtx)

	if !ok || trustCenterID == "" {
		return h.Unauthorized(ctx, ErrTrustCenterCredentialRequired)
	}

	out := models.AccessRecordRequestReply{
		Reply:   rout.Reply{Success: true},
		Message: accessRecordRequestMessage,
	}

	address := strings.ToLower(strings.TrimSpace(in.Email))

	if _, federal := federaldomains.Lookup(ssoutils.EmailDomain(address)); !federal {
		return h.Success(ctx, out)
	}

	// the requester is anonymous and cannot read access events
	held, err := h.DBClient.AccessEvent.Query().
		Where(
			accessevent.TrustCenterID(trustCenterID),
			accessevent.SubjectEmailEqualFold(address),
		).
		Exist(utils.WithOrgInternalReadCaller(reqCtx, caller.OrganizationID))

	switch {
	case err != nil:
		logx.FromContext(reqCtx).Error().Err(err).Msg("failed to check for access events of requested access record")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	case !held:
		return h.Success(ctx, out)
	}

	// a failure past this point is only logged, an error reply would tell that the address has a record
	if err := h.sendAccessRecordLink(reqCtx, caller.OrganizationID, trustCenterID, address); err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("failed to send access record link")
	}

	return h.Success(ctx, out)
}

// sendAccessRecordLink emails the address a link carrying a credential that only downloads the record of its own
// access to the trust center, at most once per cooldown
func (h *Handler) sendAccessRecordLink(ctx context.Context, ownerID, trustCenterID, address string) error {
	if h.IntegrationsRuntime == nil {
		return nil
	}

	allowed, err := h.IntegrationsRuntime.AllowN(ctx, accessRecordLinkKeyPrefix+trustCenterID+":"+address, 1, 1, accessRecordLinkCooldown)
	if err != nil || !allowed {
		return err
	}

	tc, err := h.DBClient.TrustCenter.Query().
		Where(trustcenter.ID(trustCenterID)).
		WithCustomDomain().
		WithSetting().
		Only(utils.WithOrgInternalReadCaller(ctx, ownerID))
	if err != nil {
		return err
	}

	var customDomain, orgName string

	if tc.Edges.CustomDomain != nil {
		customDomain = tc.Edges.CustomDomain.CnameRecord
	}

	if tc.Edges.Setting != nil {
		orgName = tc.Edges.Setting.CompanyName
	}

	recordURL := trustcenterurl.AccessRecordURL(customDomain, tc.Slug)
	if recordURL == "" {
		return ErrTrustCenterURLNotResolved
	}

	baseURL, err := url.Parse(recordURL)
	if err != nil {
		return err
	}

	duration := h.DBClient.TokenManager.Config().TrustCenterNDARequestAccessDuration

	result, err := urlx.GenerateAnonTokenURL(ctx, h.DBClient.TokenManager, h.DBClient.Shortlinks, *baseURL, urlx.AnonTokenRequest{
		Prefix:    authmanager.AnonAccessRecordJWTPrefix,
		SubjectID: ulids.New().String(),
		OrgID:     ownerID,
		Email:     address,
		Purpose:   shortlinks.PurposeTrustCenterAccessRecord,
		Duration:  duration,
		ExtraClaims: func(c *tokens.Claims) {
			c.TrustCenterID = trustCenterID
		},
	})
	if err != nil {
		return err
	}

	return h.sendEmail(auth.WithOrgInternalCaller(ctx, ownerID), email.TCAccessRecordOp.Name(), email.TrustCenterAccessRecordEmail{
		RecipientInfo:    email.RecipientInfo{Email: address},
		OrgName:          orgName,
		RecordURL:        result.URL,
		ExpiresInMinutes: int(duration.Minutes()),
	})
}

// accessRecordCaller reports whether the caller may read the record of its own access, which takes the link sent
// for the record or a credential of an access grant held by an address of a federal agency
func accessRecordCaller(caller *auth.Caller) bool {
	switch {
	case strings.HasPrefix(caller.SubjectID, authmanager.AnonAccessRecordJWTPrefix):
		return true
	case strings.HasPrefix(caller.SubjectID, authmanager.AnonAccessGrantJWTPrefix):
		_, federal := federaldomains.Lookup(ssoutils.EmailDomain(caller.SubjectEmail))

		return federal
	}

	return false
}

// DownloadAccessRecord returns the access events of the email address and trust center of the caller, most recent
// first. The caller holds the link sent for a requested access record or an access credential of a federal agency address
func (h *Handler) DownloadAccessRecord(ctx echo.Context) error {
	reqCtx := ctx.Request().Context()

	caller, trustCenterID, ok := auth.GetTrustCenterUserCaller(reqCtx)
	if !ok || !accessRecordCaller(caller) {
		return h.Unauthorized(ctx, ErrAccessRecordCredentialRequired)
	}

	since := time.Now().AddDate(0, -accessRecordMonths, 0)

	// the holder of the link is anonymous and cannot read access events
	events, err := h.DBClient.AccessEvent.Query().
		Where(
			accessevent.TrustCenterID(trustCenterID),
			accessevent.SubjectEmailEqualFold(caller.SubjectEmail),
			accessevent.OccurredAtGTE(since),
		).
		Order(accessevent.ByOccurredAt(sql.OrderDesc())).
		All(utils.WithOrgInternalReadCaller(reqCtx, caller.OrganizationID))
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("failed to load access events of access record")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	return h.Success(ctx, models.AccessRecordReply{
		Reply:         rout.Reply{Success: true},
		Email:         caller.SubjectEmail,
		TrustCenterID: trustCenterID,
		Since:         since,
		Events: lo.Map(events, func(event *ent.AccessEvent, _ int) models.AccessRecordEvent {
			return models.AccessRecordEvent{
				OccurredAt:   event.OccurredAt,
				Action:       event.Action.String(),
				ResourceType: event.ResourceType,
				ResourceID:   event.ResourceID,
				ResourcePath: event.ResourcePath,
				FileID:       event.FileID,
				Host:         event.Host,
				IPAddress:    event.IPAddress,
				UserAgent:    event.UserAgent,
			}
		}),
	})
}
