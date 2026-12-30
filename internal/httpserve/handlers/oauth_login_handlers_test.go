package handlers_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/theopenlane/echox/middleware/echocontext"

	"github.com/theopenlane/core/common/enums"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/user"
	"github.com/theopenlane/core/v2/internal/ent/validator"
	"github.com/theopenlane/core/v2/internal/httpserve/handlers"
	"github.com/theopenlane/core/v2/pkg/middleware/transaction"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/utils/ulids"
	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"
)

func TestHandlerCheckAndCreateUser(t *testing.T) {
	suite := suite.setupTest(t)

	// add login handler
	suite.registerTestHandler("POST", "login", suite.h.LoginHandler)

	ec := echocontext.NewTestEchoContext().Request().Context()

	// set privacy allow in order to allow the creation of the users without
	// authentication in the tests
	baseCtx := auth.WithInternalOperationContext(ec)
	baseCtx = ent.NewContext(baseCtx, suite.db)

	// Seed an existing user for tests that require update paths.
	createExistingUser := func(ctx context.Context, name, email string, provider enums.AuthProvider, image string) {
		t.Helper()

		parts := strings.SplitN(name, " ", 2)
		firstName := parts[0]
		lastName := ""
		if len(parts) > 1 {
			lastName = parts[1]
		}

		userSetting := suite.db.UserSetting.Create().
			SetEmailConfirmed(true).
			SaveX(ctx)

		builder := suite.db.User.Create().
			SetFirstName(firstName).
			SetLastName(lastName).
			SetEmail(email).
			SetSetting(userSetting).
			SetAuthProvider(provider).
			SetLastLoginProvider(provider).
			SetLastSeen(time.Now())

		if image != "" {
			builder.SetAvatarRemoteURL(image)
		}

		_, err := builder.Save(ctx)
		assert.NilError(t, err)
	}

	type args struct {
		name     string
		email    string
		provider enums.AuthProvider
		image    string
	}

	tests := []struct {
		name    string
		args    args
		seed    func(ctx context.Context, email string)
		want    *ent.User
		writes  bool
		wantErr bool
	}{
		{
			name: "happy path, github",
			args: args{
				name:     "Wanda Maximoff",
				email:    "wmaximoff@marvel.com",
				provider: enums.AuthProviderGitHub,
				image:    "https://example.com/images/photo.jpg",
			},
			want: &ent.User{
				FirstName:         "Wanda",
				LastName:          "Maximoff",
				Email:             "wmaximoff@marvel.com",
				AuthProvider:      enums.AuthProviderGitHub,
				LastLoginProvider: enums.AuthProviderGitHub,
				AvatarRemoteURL:   new("https://example.com/images/photo.jpg"),
			},
			writes: true,
		},
		{
			name: "happy path, same email, different provider, should not fail",
			args: args{
				name:     "Wanda Maximoff",
				email:    "wmaximoff@marvel.com",
				provider: enums.AuthProviderGoogle,
				image:    "https://example.com/images/photo.jpg",
			},
			seed: func(ctx context.Context, email string) {
				createExistingUser(ctx, "Wanda Maximoff", email, enums.AuthProviderGitHub, "https://example.com/images/photo.jpg")
			},
			want: &ent.User{
				FirstName:         "Wanda",
				LastName:          "Maximoff",
				Email:             "wmaximoff@marvel.com",
				AuthProvider:      enums.AuthProviderGitHub,
				LastLoginProvider: enums.AuthProviderGoogle,
				AvatarRemoteURL:   new("https://example.com/images/photo.jpg"),
			},
			writes:  true,
			wantErr: false,
		},
		{
			name: "user already exists, should not fail, just update last seen",
			args: args{
				name:     "Wanda Maximoff",
				email:    "wmaximoff@marvel.com",
				provider: enums.AuthProviderGitHub,
				image:    "https://example.com/images/photo.jpg",
			},
			seed: func(ctx context.Context, email string) {
				createExistingUser(ctx, "Wanda Maximoff", email, enums.AuthProviderGitHub, "https://example.com/images/photo.jpg")
			},
			want: &ent.User{
				FirstName:         "Wanda",
				LastName:          "Maximoff",
				Email:             "wmaximoff@marvel.com",
				AuthProvider:      enums.AuthProviderGitHub,
				LastLoginProvider: enums.AuthProviderGitHub,
				AvatarRemoteURL:   new("https://example.com/images/photo.jpg"),
			},
			writes: false,
		},
		{
			name: "no image, avatar URL not nil ",
			args: args{
				name:     "Wand Maxim",
				email:    "wmaximoff1@marvel.com",
				provider: enums.AuthProviderGitHub,
				image:    "",
			},
			want: &ent.User{
				FirstName:         "Wand",
				LastName:          "Maxim",
				Email:             "wmaximoff1@marvel.com",
				AuthProvider:      enums.AuthProviderGitHub,
				LastLoginProvider: enums.AuthProviderGitHub,
			},
			writes: true,
		},
		{
			name: "no image, update last seen",
			args: args{
				name:     "Wand Maxim",
				email:    "wmaximoff1@marvel.com",
				provider: enums.AuthProviderGitHub,
				image:    "",
			},
			seed: func(ctx context.Context, email string) {
				createExistingUser(ctx, "Wand Maxim", email, enums.AuthProviderGitHub, "https://example.com/images/photo.jpg")
			},
			want: &ent.User{
				FirstName:         "Wand",
				LastName:          "Maxim",
				Email:             "wmaximoff1@marvel.com",
				AuthProvider:      enums.AuthProviderGitHub,
				LastLoginProvider: enums.AuthProviderGitHub,
			},
			writes: false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := baseCtx

			// Ensure unique emails per subtest to avoid cross-test contamination.
			args := tt.args
			want := *tt.want

			// ensure unique email per subtest to avoid cross-test contamination
			args.email = strings.ToLower(ulids.New().String()) + "@marvel.com"
			want.Email = args.email

			if tt.seed != nil {
				tt.seed(ctx, args.email)
			}

			now := time.Now()

			// start transaction because the query expects a transaction in the context
			tx, err := suite.h.DBClient.Tx(ctx)
			assert.NilError(t, err)

			// commit transaction after test finishes
			defer tx.Commit() //nolint:errcheck

			// set transaction in the context
			ctx = transaction.NewContext(ctx, tx)

			got, err := suite.h.CheckAndCreateUser(ctx, args.name, args.email, args.provider, args.image)
			if tt.wantErr {
				assert.Assert(t, err != nil)
				assert.Check(t, is.Nil(got))

				return
			}

			// check if user was created
			assert.NilError(t, err)
			assert.Assert(t, got != nil)

			// verify fields
			assert.Check(t, is.DeepEqual(want.FirstName, got.FirstName))
			assert.Check(t, is.DeepEqual(want.LastName, got.LastName))
			assert.Check(t, is.DeepEqual(want.Email, got.Email))
			assert.Check(t, is.DeepEqual(want.AuthProvider, got.AuthProvider))
			assert.Check(t, is.DeepEqual(want.LastLoginProvider, got.LastLoginProvider))
			assert.Check(t, got.LastSeen.Sub(now).Abs() <= 5*time.Second)

			if args.image == "" {
				assert.Check(t, got.AvatarRemoteURL != nil && *got.AvatarRemoteURL != "")
			} else {
				assert.Check(t, is.DeepEqual(*want.AvatarRemoteURL, *got.AvatarRemoteURL))
			}
		})
	}
}

func TestHandlerCheckAndCreateProviderUser(t *testing.T) {
	suite := suite.setupTest(t)

	ec := echocontext.NewTestEchoContext().Request().Context()

	// allow user creation without authentication
	baseCtx := auth.WithInternalOperationContext(ec)
	baseCtx = ent.NewContext(baseCtx, suite.db)

	uniqueEmail := func() string {
		return strings.ToLower(ulids.New().String()) + "@marvel.com"
	}

	// seed creates a user with the given setting and optional password and google id
	seed := func(email string, confirmed bool, password string, googleID string) *ent.User {
		t.Helper()

		setting := suite.db.UserSetting.Create().SetEmailConfirmed(confirmed).SaveX(baseCtx)

		builder := suite.db.User.Create().
			SetFirstName("Wanda").
			SetLastName("Maximoff").
			SetEmail(email).
			SetSetting(setting).
			SetAuthProvider(enums.AuthProviderGitHub).
			SetLastLoginProvider(enums.AuthProviderGitHub).
			SetAvatarRemoteURL("https://example.com/images/original.jpg").
			SetLastSeen(time.Now())

		if password != "" {
			builder.SetPassword(password)
		}

		if googleID != "" {
			builder.SetGoogleUserID(googleID)
		}

		return builder.SaveX(baseCtx)
	}

	// begin opens a transaction and returns a context carrying it
	begin := func(t *testing.T) (context.Context, *ent.Tx) {
		t.Helper()

		tx, err := suite.h.DBClient.Tx(baseCtx)
		assert.NilError(t, err)

		t.Cleanup(func() { tx.Commit() }) //nolint:errcheck

		return transaction.NewContext(baseCtx, tx), tx
	}

	const image = "https://example.com/images/photo.jpg"

	for _, email := range []string{auth.SupportEmail, auth.IntegrationEmail} {
		t.Run("virtual identity is rejected, "+email, func(t *testing.T) {
			ctx, _ := begin(t)

			for _, provider := range []enums.AuthProvider{enums.AuthProviderGoogle, enums.AuthProviderGitHub} {
				_, err := suite.h.CheckAndCreateProviderUser(ctx, "Virtual Identity", email, provider, ulids.New().String(), image)
				assert.ErrorIs(t, err, validator.ErrEmailNotAllowed)
			}

			exists, err := suite.db.User.Query().Where(user.Email(email)).Exist(baseCtx)
			assert.NilError(t, err)
			assert.Check(t, !exists)
		})
	}

	t.Run("new user, google", func(t *testing.T) {
		ctx, _ := begin(t)
		email := uniqueEmail()
		id := ulids.New().String()

		got, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", email, enums.AuthProviderGoogle, id, image)
		assert.NilError(t, err)
		assert.Assert(t, got != nil)
		assert.Check(t, is.Equal(email, got.Email))
		assert.Assert(t, got.GoogleUserID != nil)
		assert.Check(t, is.Equal(id, *got.GoogleUserID))
		assert.Check(t, got.GithubUserID == nil)
		assert.Check(t, got.Edges.Setting != nil)
	})

	t.Run("new user, github", func(t *testing.T) {
		ctx, _ := begin(t)
		email := uniqueEmail()
		id := ulids.New().String()

		got, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", email, enums.AuthProviderGitHub, id, image)
		assert.NilError(t, err)
		assert.Assert(t, got != nil)
		assert.Check(t, is.Equal(email, got.Email))
		assert.Assert(t, got.GithubUserID != nil)
		assert.Check(t, is.Equal(id, *got.GithubUserID))
		assert.Check(t, got.GoogleUserID == nil)
		assert.Check(t, got.Edges.Setting != nil)
	})

	t.Run("returning user matched by provider id with a changed email", func(t *testing.T) {
		ctx, tx := begin(t)
		emailA := uniqueEmail()
		emailB := uniqueEmail()
		id := ulids.New().String()

		first, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", emailA, enums.AuthProviderGoogle, id, image)
		assert.NilError(t, err)

		second, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", emailB, enums.AuthProviderGoogle, id, image)
		assert.NilError(t, err)
		assert.Assert(t, second != nil)
		assert.Check(t, is.Equal(first.ID, second.ID))
		assert.Check(t, is.Equal(emailA, second.Email))

		stored, err := tx.User.Get(baseCtx, first.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(emailA, stored.Email))

		count, err := tx.User.Query().Where(user.Email(emailB)).Count(baseCtx)
		assert.NilError(t, err)
		assert.Check(t, is.Equal(0, count))
	})

	t.Run("linked provider account cannot reach another user by changing email", func(t *testing.T) {
		ctx, tx := begin(t)
		emailA := uniqueEmail()
		emailB := uniqueEmail()
		id := ulids.New().String()
		other := seed(emailB, true, validPassword, "")

		first, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", emailA, enums.AuthProviderGoogle, id, image)
		assert.NilError(t, err)

		second, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", emailB, enums.AuthProviderGoogle, id, image)
		assert.NilError(t, err)
		assert.Assert(t, second != nil)
		assert.Check(t, is.Equal(first.ID, second.ID))

		stored, err := tx.User.Get(baseCtx, other.ID)
		assert.NilError(t, err)
		assert.Check(t, is.Nil(stored.GoogleUserID))
		assert.Check(t, is.Equal(enums.AuthProviderGitHub, stored.LastLoginProvider))
	})

	t.Run("first link by email keeps the password when the email is confirmed", func(t *testing.T) {
		ctx, tx := begin(t)
		email := uniqueEmail()
		id := ulids.New().String()
		existing := seed(email, true, validPassword, "")

		got, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", email, enums.AuthProviderGoogle, id, image)
		assert.NilError(t, err)
		assert.Assert(t, got != nil)
		assert.Check(t, is.Equal(existing.ID, got.ID))

		stored, err := tx.User.Get(baseCtx, existing.ID)
		assert.NilError(t, err)
		assert.Assert(t, stored.GoogleUserID != nil)
		assert.Check(t, is.Equal(id, *stored.GoogleUserID))
		assert.Check(t, stored.Password != nil)
	})

	t.Run("first link by email clears the password when the email is unconfirmed", func(t *testing.T) {
		ctx, tx := begin(t)
		email := uniqueEmail()
		id := ulids.New().String()
		existing := seed(email, false, validPassword, "")

		got, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", email, enums.AuthProviderGoogle, id, image)
		assert.NilError(t, err)
		assert.Assert(t, got != nil)
		assert.Check(t, is.Equal(existing.ID, got.ID))

		stored, err := tx.User.Get(baseCtx, existing.ID)
		assert.NilError(t, err)
		assert.Assert(t, stored.GoogleUserID != nil)
		assert.Check(t, is.Equal(id, *stored.GoogleUserID))
		assert.Check(t, stored.Password == nil)
	})

	t.Run("email linked to a different provider account is rejected", func(t *testing.T) {
		ctx, tx := begin(t)
		email := uniqueEmail()
		idX := ulids.New().String()
		idY := ulids.New().String()
		existing := seed(email, true, "", idX)

		got, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", email, enums.AuthProviderGoogle, idY, image)
		assert.Assert(t, err != nil)
		assert.Check(t, errors.Is(err, handlers.ErrOauthAccountMismatch))
		assert.Check(t, is.Nil(got))

		stored, err := tx.User.Get(baseCtx, existing.ID)
		assert.NilError(t, err)
		assert.Assert(t, stored.GoogleUserID != nil)
		assert.Check(t, is.Equal(idX, *stored.GoogleUserID))
		assert.Check(t, is.Equal(existing.LastLoginProvider, stored.LastLoginProvider))
		assert.Assert(t, stored.AvatarRemoteURL != nil)
		assert.Check(t, is.Equal(*existing.AvatarRemoteURL, *stored.AvatarRemoteURL))
	})

	t.Run("same user can hold both providers", func(t *testing.T) {
		ctx, tx := begin(t)
		email := uniqueEmail()
		googleID := ulids.New().String()
		githubID := ulids.New().String()

		first, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", email, enums.AuthProviderGoogle, googleID, image)
		assert.NilError(t, err)

		second, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", email, enums.AuthProviderGitHub, githubID, image)
		assert.NilError(t, err)
		assert.Assert(t, second != nil)
		assert.Check(t, is.Equal(first.ID, second.ID))

		stored, err := tx.User.Get(baseCtx, first.ID)
		assert.NilError(t, err)
		assert.Assert(t, stored.GoogleUserID != nil)
		assert.Assert(t, stored.GithubUserID != nil)
		assert.Check(t, is.Equal(googleID, *stored.GoogleUserID))
		assert.Check(t, is.Equal(githubID, *stored.GithubUserID))
	})

	t.Run("unsupported provider", func(t *testing.T) {
		ctx, _ := begin(t)

		got, err := suite.h.CheckAndCreateProviderUser(ctx, "Wanda Maximoff", uniqueEmail(), enums.AuthProviderCredentials, ulids.New().String(), image)
		assert.Assert(t, err != nil)
		assert.Check(t, errors.Is(err, handlers.ErrInvalidProvider))
		assert.Check(t, is.Nil(got))
	})
}
