package graphapi

import (
	"context"

	"github.com/99designs/gqlgen/graphql"
	"github.com/samber/lo"
	"github.com/theopenlane/logx"
	"github.com/theopenlane/utils/rout"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/hooks"
	"github.com/theopenlane/core/v2/internal/graphapi/common"
	"github.com/theopenlane/core/v2/internal/graphapi/model"
)

// setAccessGrantStatus approves or revokes an access grant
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

// accessGrantDocIDsFromInput returns the trust center document IDs given in a field of the input of the access grant mutation being resolved
func accessGrantDocIDsFromInput(ctx context.Context, field string) []string {
	args := graphql.GetFieldContext(ctx).Field.ArgumentMap(graphql.GetOperationContext(ctx).Variables)
	input, _ := args["input"].(map[string]any)

	return lo.FilterMap(graphql.CoerceList(input[field]), func(v any, _ int) (string, bool) {
		id, err := graphql.UnmarshalString(v)

		return id, err == nil
	})
}

// updateAccessGrantDocuments approves or declines documents of an access grant
func (r *mutationResolver) updateAccessGrantDocuments(ctx context.Context, id string, change hooks.AccessGrantDocumentChange) (*model.AccessGrantUpdatePayload, error) {
	client := withTransactionalMutation(ctx)

	res, err := client.AccessGrant.Get(ctx, id)
	if err != nil {
		return nil, parseRequestError(ctx, err, common.Action{Action: common.ActionUpdate, Object: "accessgrant"})
	}

	// set the organization in the auth context if its not done for us
	ctx, err = common.SetOrganizationInAuthContext(ctx, &res.OwnerID)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed to set organization in auth context")

		return nil, rout.ErrPermissionDenied
	}

	res, err = hooks.UpdateAccessGrantDocuments(ctx, client, res, change)
	if err != nil {
		return nil, parseRequestError(ctx, err, common.Action{Action: common.ActionUpdate, Object: "accessgrant"})
	}

	return &model.AccessGrantUpdatePayload{
		AccessGrant: res,
	}, nil
}
