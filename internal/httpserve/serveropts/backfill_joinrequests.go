package serveropts

import (
	"context"

	"github.com/theopenlane/logx"

	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/organizationsetting"
)

const (
	// joinRequestOptInBackfillName identifies the routine that turns matching domain joins off for existing organizations
	joinRequestOptInBackfillName = "join_request_opt_in"
	// joinRequestOptInBackfillVersion is the version of the join request opt in backfill, change it to run the routine again
	joinRequestOptInBackfillVersion = "v1"
)

// BackfillJoinRequestOptIn turns matching domain joins off for every organization so each must opt in again
func BackfillJoinRequestOptIn(ctx context.Context, client *ent.Client) error {
	updated, err := client.OrganizationSetting.Update().
		Where(organizationsetting.AllowMatchingDomainsAutojoin(true)).
		SetAllowMatchingDomainsAutojoin(false).
		Save(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("backfill: failed to turn off matching domain joins")

		return err
	}

	logx.FromContext(ctx).Info().Int("organization_settings", updated).Msg("backfill: turned off matching domain joins")

	return nil
}
