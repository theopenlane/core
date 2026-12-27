package hooks

import (
	"context"
	"time"

	"entgo.io/ent"
	"github.com/theopenlane/iam/tokens"

	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/emailverificationtoken"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/usersetting"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	emaildef "github.com/theopenlane/core/v2/internal/integrations/definitions/email"
)

// HookEmailVerificationToken runs on email verification mutations and sets expires
func HookEmailVerificationToken() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.EmailVerificationTokenFunc(func(ctx context.Context, m *generated.EmailVerificationTokenMutation) (generated.Value, error) {
			expires, _ := m.TTL()
			if expires.IsZero() {
				m.SetTTL(time.Now().UTC().Add(time.Hour * 24 * 7)) //nolint:mnd
			}

			return next.Mutate(ctx, m)
		})
	}, ent.OpCreate)
}

func sendVerificationEmail(ctx context.Context, user *generated.User) error {
	client := utils.EntClientFromContext(ctx)

	err := client.UserSetting.Update().
		Where(usersetting.UserID(user.ID)).
		SetEmailConfirmed(false).
		Exec(ctx)
	if err != nil {
		return err
	}

	now := time.Now()
	err = client.EmailVerificationToken.Update().
		Where(emailverificationtoken.OwnerID(user.ID), emailverificationtoken.TTLGT(now)).
		SetTTL(now).
		Exec(ctx)
	if err != nil {
		return err
	}

	verify, err := tokens.NewVerificationToken(user.Email)
	if err != nil {
		return err
	}

	token, secret, err := verify.Sign()
	if err != nil {
		return err
	}

	err = client.EmailVerificationToken.Create().
		SetOwnerID(user.ID).
		SetEmail(user.Email).
		SetToken(token).
		SetSecret(secret).
		SetTTL(verify.ExpiresAt).
		Exec(ctx)
	if err != nil {
		return err
	}

	return sendSystemEmail(ctx, emaildef.VerifyEmailOp.Name(), emaildef.VerifyEmailRequest{
		Email:     user.Email,
		FirstName: user.FirstName,
		LastName:  user.LastName,
		Token:     token,
	})
}
