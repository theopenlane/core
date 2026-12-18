package graphapi

import (
	"context"

	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/rout"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/graphapi/common"
	"github.com/theopenlane/core/v2/internal/graphapi/model"
)

// setAccessGrantStatus approves or revokes an access grant; the access grant hook records who did it
// and when, and writes or removes the tuples that give the grantee access
func (r *mutationResolver) setAccessGrantStatus(ctx context.Context, id string, status enums.AccessGrantStatus) (*model.AccessGrantUpdatePayload, error) {
	res, err := withTransactionalMutation(ctx).AccessGrant.Get(ctx, id)
	if err != nil {
		return nil, parseRequestError(ctx, err, common.Action{Action: common.ActionUpdate, Object: "accessgrant"})
	}

	// set the organization in the auth context if its not done for us
	ctx, err = common.SetOrganizationInAuthContext(ctx, &res.OwnerID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to set organization in auth context")

		return nil, rout.ErrPermissionDenied
	}

	// approving an active grant or revoking a revoked one changes nothing
	if res.Status == status {
		return &model.AccessGrantUpdatePayload{AccessGrant: res}, nil
	}

	res, err = res.Update().SetStatus(status).Save(ctx)
	if err != nil {
		return nil, parseRequestError(ctx, err, common.Action{Action: common.ActionUpdate, Object: "accessgrant"})
	}

	return &model.AccessGrantUpdatePayload{
		AccessGrant: res,
	}, nil
}
