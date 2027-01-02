package serveropts

import (
	"context"
	"errors"
	"time"

	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/common/enums"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/pkg/ssoutils"
)

const (
	// blockedDomainSuspendBackfillName is the name of the blocked domain user suspension backfill
	blockedDomainSuspendBackfillName = "blocked_domain_user_suspend"
	// blockedDomainSuspendBackfillVersion is bumped to run the backfill again
	blockedDomainSuspendBackfillVersion = "v1"
)

// BackfillBlockedDomainSuspend suspends users whose email is at a blocked domain or a subdomain of one
func BackfillBlockedDomainSuspend(ctx context.Context, client *ent.Client) error {
	if client.EmailVerifier == nil {
		return nil
	}

	var errs []error

	lastID := ""

	for {
		users, err := client.User.Query().
			Where(user.IDGT(lastID)).
			WithSetting().
			Order(user.ByID()).
			Limit(backfillBatchSize).
			All(ctx)
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("backfill: failed to load users to check against blocked domains")

			return err
		}

		if len(users) == 0 {
			return errors.Join(errs...)
		}

		for _, u := range users {
			if !client.EmailVerifier.IsBlockedDomain(ssoutils.EmailDomain(u.Email)) {
				continue
			}

			if err := client.UserSetting.UpdateOneID(u.Edges.Setting.ID).SetStatus(enums.UserStatusSuspended).SetSuspendedAt(time.Now()).Exec(ctx); err != nil {
				logx.FromContext(ctx).Error().Err(err).Str("user_id", u.ID).Msg("backfill: failed to suspend user at a blocked domain")

				errs = append(errs, err)
			}
		}

		lastID = users[len(users)-1].ID
	}
}
