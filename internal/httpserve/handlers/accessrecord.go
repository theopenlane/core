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

// accessRecordMonths is the number of months a record covers
const accessRecordMonths = 6

// RequestAccessRecord emails a federal address a link to the record of its own access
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
		Message: "If this trust center holds a record of access for the email address, a link to download it has been sent",
	}

	address := strings.ToLower(strings.TrimSpace(in.Email))

	if _, federal := federaldomains.Lookup(ssoutils.EmailDomain(address)); !federal {
		return h.Success(ctx, out)
	}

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

	// sent off the request so the reply takes the same time whether or not the address has a record
	go func(ctx context.Context) {
		if err := h.sendAccessRecordLink(ctx, caller.OrganizationID, trustCenterID, address); err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("failed to send access record link")
		}
	}(context.WithoutCancel(reqCtx))

	return h.Success(ctx, out)
}

// sendAccessRecordLink emails the address a link to its access record
func (h *Handler) sendAccessRecordLink(ctx context.Context, ownerID, trustCenterID, address string) error {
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
		SubjectID: address,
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

// accessRecordCaller reports whether the caller may read its own access record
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

// DownloadAccessRecord returns the caller's access events, most recent first
func (h *Handler) DownloadAccessRecord(ctx echo.Context) error {
	reqCtx := ctx.Request().Context()

	caller, trustCenterID, ok := auth.GetTrustCenterUserCaller(reqCtx)
	if !ok || !accessRecordCaller(caller) {
		return h.Unauthorized(ctx, ErrAccessRecordCredentialRequired)
	}

	since := time.Now().AddDate(0, -accessRecordMonths, 0)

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
