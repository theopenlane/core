package handlers

import (
	"context"
	"errors"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"
	"github.com/samber/lo"
	echo "github.com/theopenlane/echox"

	"github.com/theopenlane/iam/auth"

	"github.com/theopenlane/core/common/enums"
	models "github.com/theopenlane/core/common/openapi"
	"github.com/theopenlane/logx"

	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/invite"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/organizationsetting"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/pkg/middleware/transaction"
	sso "github.com/theopenlane/core/v2/pkg/ssoutils"
)

// JoinRequestHandler records the signed in user's request to join an organization, pending approval
func (h *Handler) JoinRequestHandler(ctx echo.Context) error {
	in, err := BindAndValidate[models.JoinRequest](ctx)
	if err != nil {
		return h.InvalidInput(ctx, err)
	}

	reqCtx := ctx.Request().Context()

	caller, ok := auth.InteractiveUserCallerFromContext(reqCtx)
	if !ok {
		return h.Unauthorized(ctx, ErrAuthenticationRequired)
	}

	if caller.SSOOrganizationID != "" {
		return h.Success(ctx, &models.JoinRequestResponse{
			Success:    true,
			NeedsLogin: true,
		})
	}

	user, err := h.getUserDetailsByID(reqCtx, caller.SubjectID)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("error retrieving user details")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	orgCaller := *caller
	orgCaller.OrganizationID = in.OrganizationID
	orgCaller.OrganizationIDs = []string{in.OrganizationID}

	joinCtx := auth.WithInternalOperationContext(auth.WithCaller(reqCtx, &orgCaller))

	err = transaction.FromContext(reqCtx).Invite.Create().
		SetOwnerID(in.OrganizationID).
		SetRecipient(user.Email).
		SetJoinRequest(true).
		Exec(joinCtx)

	switch {
	case errors.Is(err, hooks.ErrInviteAlreadyExists):
		return h.BadRequest(ctx, hooks.ErrInviteAlreadyExists)
	case err != nil:
		logx.FromContext(reqCtx).Info().Err(err).Str("organization_id", in.OrganizationID).Msg("request to join organization rejected")

		return h.BadRequest(ctx, hooks.ErrJoinRequestNotAllowed)
	}

	return h.Created(ctx, &models.JoinRequestResponse{
		Success: true,
		Message: "Your request to join is awaiting approval",
	})
}

// JoinableOrganizationsHandler lists the organizations accepting requests to join from the signed in user's email domain
func (h *Handler) JoinableOrganizationsHandler(ctx echo.Context) error {
	reqCtx := ctx.Request().Context()

	caller, ok := auth.InteractiveUserCallerFromContext(reqCtx)
	if !ok {
		return h.Unauthorized(ctx, ErrAuthenticationRequired)
	}

	out := &models.JoinableOrganizationsResponse{
		Success:       true,
		Organizations: []models.JoinableOrganization{},
	}

	if caller.SSOOrganizationID != "" {
		out.NeedsLogin = true

		return h.Success(ctx, out)
	}

	user, err := h.getUserDetailsByID(reqCtx, caller.SubjectID)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("error retrieving user details")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	if !user.Edges.Setting.EmailConfirmed {
		return h.Success(ctx, out)
	}

	crossOrgCtx := auth.WithInternalReadCrossOrgContext(reqCtx)

	settings, err := h.joinableOrganizationSettings(reqCtx, user)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to list organizations accepting requests to join")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	orgIDs := lo.Map(settings, func(setting *ent.OrganizationSetting, _ int) string {
		return setting.OrganizationID
	})

	var requestedOrgIDs []string

	err = transaction.FromContext(reqCtx).Invite.Query().
		Where(
			invite.RecipientEqualFold(user.Email),
			invite.OwnerIDIn(orgIDs...),
			invite.StatusIn(hooks.PendingInviteStatuses...),
		).
		Select(invite.FieldOwnerID).
		Scan(crossOrgCtx, &requestedOrgIDs)
	if err != nil {
		logx.FromContext(reqCtx).Error().Err(err).Msg("unable to list pending requests to join")

		return h.InternalServerError(ctx, ErrProcessingRequest)
	}

	out.Organizations = lo.Map(settings, func(setting *ent.OrganizationSetting, _ int) models.JoinableOrganization {
		return models.JoinableOrganization{
			ID:          setting.OrganizationID,
			DisplayName: setting.Edges.Organization.DisplayName,
			Requested:   lo.Contains(requestedOrgIDs, setting.OrganizationID),
		}
	})

	return h.Success(ctx, out)
}

// joinableOrganizationSettings returns the settings of the organizations that accept requests to join from the user's email domain
func (h *Handler) joinableOrganizationSettings(ctx context.Context, user *ent.User) ([]*ent.OrganizationSetting, error) {
	domain := sso.EmailDomain(user.Email)
	if domain == "" {
		return nil, nil
	}

	return transaction.FromContext(ctx).OrganizationSetting.Query().
		Where(
			organizationsetting.AllowMatchingDomainsAutojoin(true),
			func(s *sql.Selector) {
				s.Where(sqljson.ValueContains(organizationsetting.FieldAllowedEmailDomains, domain))
			},
			organizationsetting.HasOrganizationWith(
				organization.PersonalOrg(false),
				organization.Not(organization.HasMembersWith(orgmembership.UserID(user.ID))),
			),
		).
		WithOrganization().
		All(auth.WithInternalReadCrossOrgContext(ctx))
}

const (
	// joinableOrganizationsObjectType is the notification object type telling a user organizations match their email domain
	joinableOrganizationsObjectType = "organization.joinable"
	// joinableOrganizationsPath is the console path where a user asks to join a matching organization
	joinableOrganizationsPath = "/organization"
)

// notifyJoinableOrganizations tells a user who just proved their own email that organizations on their domain accept requests to join
func (h *Handler) notifyJoinableOrganizations(ctx context.Context, user *ent.User) error {
	ctx = setAuthenticatedContext(ctx, user)

	settings, err := h.joinableOrganizationSettings(ctx, user)
	if err != nil || len(settings) == 0 {
		return err
	}

	personalOrgID, err := transaction.FromContext(ctx).User.QueryOrganizations(user).
		Where(organization.PersonalOrg(true)).
		OnlyID(auth.WithInternalReadCrossOrgContext(ctx))
	if err != nil {
		return err
	}

	return transaction.FromContext(ctx).Notification.Create().
		SetNotificationType(enums.NotificationTypeUser).
		SetObjectType(joinableOrganizationsObjectType).
		SetTitle("Your teammates might already be in Openlane").
		SetBody("Organizations using your email domain accept requests to join. Ask to join and an admin will review your request.").
		SetData(map[string]any{"url": joinableOrganizationsPath}).
		SetUserID(user.ID).
		Exec(auth.WithInternalOperationContext(auth.WithCaller(ctx, &auth.Caller{SubjectID: user.ID, SubjectEmail: user.Email, OrganizationID: personalOrgID})))
}
