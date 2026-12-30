package hooks

import (
	"context"
	"fmt"
	"strings"

	"entgo.io/ent"
	"github.com/brianvoe/gofakeit/v7"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/fgax"
	"github.com/theopenlane/utils/gravatar"
	"github.com/theopenlane/utils/passwd"
	"github.com/theopenlane/utils/ulids"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/group"
	"github.com/theopenlane/core/v2/internal/ent/generated/hook"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/orgmembership"
	"github.com/theopenlane/core/v2/pkg/objects"
	"github.com/theopenlane/logx"
)

const (
	personalOrgPrefix = "Personal Organization"
)

// HookUser runs on user mutations validate and hash the password and set default values that are not provided
func HookUser() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.UserFunc(func(ctx context.Context, m *generated.UserMutation) (generated.Value, error) {
			if password, ok := m.Password(); ok {
				// validate password before its encrypted
				if passwd.Strength(password) < passwd.Moderate {
					return nil, auth.ErrPasswordTooWeak
				}

				hash, err := passwd.CreateDerivedKey(password)
				if err != nil {
					return nil, err
				}

				m.SetPassword(hash)
			}

			var isEmailChanged bool
			if email, ok := m.Email(); ok {
				// lowercase the email for uniqueness
				m.SetEmail(strings.ToLower(email))

				if m.Op().Is(ent.OpUpdateOne) {
					oldEmail, err := m.OldEmail(ctx)
					if err != nil {
						return nil, err
					}

					isEmailChanged = !strings.EqualFold(oldEmail, email)
				}

				// use the email without the domain as the display name, if not provided on creation
				if m.Op().Is(ent.OpCreate) {
					displayName, _ := m.DisplayName()
					if displayName == "" {
						// first try first and last name
						firstName, _ := m.FirstName()
						lastName, _ := m.LastName()

						if firstName != "" && lastName != "" {
							displayName = strings.TrimSpace(fmt.Sprintf("%s %s", firstName, lastName))
						} else {
							// if first and last name are not provided, use the email without the domain
							displayName = strings.Split(email, "@")[0]
						}

						m.SetDisplayName(displayName)
					}

					// set a default avatar if one is not provided
					if _, ok := m.AvatarRemoteURL(); !ok {
						url := gravatar.New(displayName, nil)
						m.SetAvatarRemoteURL(url)
					}
				}
			}

			if _, passwordChanged := m.Password(); passwordChanged || m.PasswordCleared() || isEmailChanged {
				if _, restricted := auth.SSOOrganizationIDFromContext(ctx); restricted {
					return nil, auth.ErrSSOSessionRestricted
				}

				if caller, ok := auth.CallerFromContext(ctx); ok && caller.AuthenticationType == auth.PATAuthentication {
					return nil, ErrCredentialChangeRequiresSession
				}
			}

			// check for uploaded files (e.g. avatar image)
			fileIDs := objects.GetFileIDsFromContext(ctx)
			if len(fileIDs) > 0 {
				var err error

				ctx, err = checkAvatarFile(ctx, m)
				if err != nil {
					return nil, err
				}
			}

			// user settings are required, if this is empty generate a default setting schema
			if m.Op().Is(ent.OpCreate) {
				settingID, _ := m.SettingID()
				if settingID == "" {
					// sets up default user settings using schema defaults
					userSettingID, err := defaultUserSettings(ctx, m)
					if err != nil {
						return nil, err
					}

					// add the user setting ID to the input
					m.SetSettingID(userSettingID)
				}
			}

			var oldDisplayName string
			if m.Op().Is(ent.OpUpdateOne) && canUpdateManagedGroup(m) {
				var err error

				oldDisplayName, err = m.OldDisplayName(ctx)
				if err != nil {
					logx.FromContext(ctx).Error().Err(err).Msg("error getting old display name")
					return nil, err
				}
			}

			v, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			userCreated, ok := v.(*generated.User)
			if !ok {
				return nil, err
			}

			// handle display name updates for managed groups
			if m.Op().Is(ent.OpUpdateOne) {
				if err := updateSystemManagedGroupForUser(ctx, m, userCreated, oldDisplayName); err != nil {
					logx.FromContext(ctx).Error().Err(err).Msg("error updating system managed group name for the user")
					return nil, err
				}
			}

			if m.Op().Is(ent.OpCreate) {
				userCreated.Sub = userCreated.ID

				// set the subject to the user id
				if err := m.Client().User.
					UpdateOneID(userCreated.ID).
					SetSub(userCreated.Sub).
					Exec(ctx); err != nil {
					return nil, err
				}

				// when a user is created, we create a personal user org
				setting, org, err := createPersonalOrg(ctx, m.Client(), userCreated)
				if err != nil {
					return nil, err
				}

				userCreated.Edges.Setting = setting

				// update the personal org setting with the user's email
				if err := updatePersonalOrgSetting(ctx, m.Client(), userCreated, org); err != nil {
					return nil, err
				}
			}

			if isEmailChanged {
				if err := sendVerificationEmail(ctx, m.Client(), userCreated); err != nil {
					return nil, err
				}
			}

			return userCreated, err
		})
	}, ent.OpCreate|ent.OpUpdateOne)
}

// HookUserPermissions runs on user creations to add user _self permissions
// these are used for parent inherited relations on other objects in the system
func HookUserPermissions() ent.Hook {
	return hook.On(func(next ent.Mutator) ent.Mutator {
		return hook.UserFunc(func(ctx context.Context, m *generated.UserMutation) (generated.Value, error) {
			v, err := next.Mutate(ctx, m)
			if err != nil {
				return nil, err
			}

			// add user _self permissions after creation
			userID, _ := m.ID()

			req := fgax.TupleRequest{
				SubjectID:   userID,
				SubjectType: auth.UserSubjectType,
				ObjectID:    userID,
				ObjectType:  auth.UserSubjectType,
				Relation:    fgax.SelfRelation,
			}

			if _, err := m.Authz.WriteTupleKeys(ctx, []fgax.TupleKey{fgax.GetTupleKey(req)}, nil); err != nil {
				logx.FromContext(ctx).Error().Err(err).Msg("failed to create relationship tuple for user self permissions")

				return nil, ErrInternalServerError
			}

			return v, err
		})
	}, ent.OpCreate)
}

// HookDeleteUser runs on user deletions to clean up personal organizations
func HookDeleteUser() ent.Hook {
	return func(next ent.Mutator) ent.Mutator {
		return hook.UserFunc(func(ctx context.Context, m *generated.UserMutation) (generated.Value, error) {
			if isDeleteOp(ctx, m) {
				if _, restricted := auth.SSOOrganizationIDFromContext(ctx); restricted {
					return nil, auth.ErrSSOSessionRestricted
				}

				userID, _ := m.ID()
				// get the personal org id
				user, err := m.Client().User.Get(ctx, userID)
				if err != nil {
					return nil, err
				}

				// the user might not be currently in the authorized context to see the personal org
				// so this runs as an internal operation to see the personal org
				internalCtx := auth.WithInternalOperationContext(ctx)

				personalOrgIDs, err := m.Client().User.QueryOrganizations(user).Where(organization.PersonalOrg(true)).IDs(internalCtx)
				if err != nil {
					return nil, err
				}

				exists, err := m.Client().OrgMembership.Query().
					Where(orgmembership.UserID(user.ID)).
					Where(orgmembership.RoleEQ(enums.RoleOwner)).
					Where(orgmembership.Not(orgmembership.OrganizationIDIn(personalOrgIDs...))).
					Exist(auth.WithCrossOrgContext(internalCtx))
				if err != nil {
					return nil, err
				}

				if exists {
					return nil, ErrOrgOwnerCannotBeDeleted
				}

				// run the mutation first
				v, err := next.Mutate(ctx, m)
				if err != nil {
					return nil, err
				}

				if _, err := m.Client().
					Organization.
					Delete().
					Where(organization.IDIn(personalOrgIDs...)).
					Exec(internalCtx); err != nil {
					return nil, err
				}

				return v, err
			}

			return next.Mutate(ctx, m)
		})
	}
}

// getPersonalOrgInput generates the input for a new personal organization
// personal orgs are assigned to all new users when registering
func getPersonalOrgInput(user *generated.User) generated.CreateOrganizationInput {
	caser := cases.Title(language.AmericanEnglish)

	// generate random name for personal orgs
	randomName := caser.String(gofakeit.PetName())
	name := fmt.Sprintf("%s-%s", randomName, ulids.New().String())
	displayName := randomName
	personalOrg := true

	return generated.CreateOrganizationInput{
		Name:        name,
		DisplayName: &displayName,
		Description: personalOrgDescription(user),
		PersonalOrg: &personalOrg,
	}
}

// personalOrgDescription generates a description for a personal org based on the
// user's first and last name
func personalOrgDescription(user *generated.User) *string {
	caser := cases.Title(language.AmericanEnglish)

	desc := personalOrgPrefix

	if user.FirstName == "" && user.LastName == "" {
		return &desc
	}

	desc = fmt.Sprintf("%s - %s %s", desc, caser.String(user.FirstName), caser.String(user.LastName))

	return &desc
}

// createPersonalOrg creates an org for a user with a unique random name
func createPersonalOrg(ctx context.Context, dbClient *generated.Client, user *generated.User) (*generated.UserSetting, *generated.Organization, error) {
	// this prevents a privacy check that would be required for regular orgs, but not a personal org
	ctx = auth.WithInternalOperationContext(ctx)

	orgInput := getPersonalOrgInput(user)

	org, err := dbClient.Organization.Create().SetInput(orgInput).Save(ctx)
	if err != nil {
		// retry on unique constraint
		if generated.IsConstraintError(err) {
			return createPersonalOrg(ctx, dbClient, user)
		}

		logx.FromContext(ctx).Error().Err(err).Msg("unable to create personal org")

		return nil, nil, err
	}

	// Create Role as owner for user in the personal org
	input := generated.CreateOrgMembershipInput{
		OrganizationID: org.ID,
		UserID:         user.ID,
		Role:           &enums.RoleOwner,
	}

	if err := dbClient.OrgMembership.Create().
		SetInput(input).
		Exec(ctx); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("unable to add user as owner to organization")

		return nil, nil, err
	}

	setting, err := setDefaultOrg(ctx, dbClient, user, org)
	if err != nil {
		return nil, nil, err
	}

	return setting, org, nil
}

func updatePersonalOrgSetting(ctx context.Context, dbClient *generated.Client, user *generated.User, org *generated.Organization) error {
	ctx = auth.WithInternalOperationContext(ctx)

	setting, err := org.Setting(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("unable to get org settings")

		return err
	}

	if err := dbClient.OrganizationSetting.UpdateOneID(setting.ID).SetBillingEmail(user.Email).Exec(ctx); err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("unable to update org settings")

		return err
	}

	return nil
}

// setDefaultOrg sets the default org for a user in their settings
func setDefaultOrg(ctx context.Context, dbClient *generated.Client, user *generated.User, org *generated.Organization) (*generated.UserSetting, error) {
	setting, err := user.Setting(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("unable to get user settings")

		return nil, err
	}

	setting, err = dbClient.UserSetting.UpdateOneID(setting.ID).SetDefaultOrg(org).Save(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("unable to set default org")

		return nil, err
	}

	// set the default org on the settings to eager load for the response
	setting.Edges.DefaultOrg = org

	return setting, nil
}

// defaultUserSettings creates the default user settings for a new user
func defaultUserSettings(ctx context.Context, user *generated.UserMutation) (string, error) {
	input := generated.CreateUserSettingInput{}

	userSetting, err := user.Client().UserSetting.Create().SetInput(input).Save(ctx)
	if err != nil {
		return "", err
	}

	return userSetting.ID, nil
}

func canUpdateManagedGroup(m *generated.UserMutation) bool {
	_, didDisplayNameChange := m.DisplayName()
	_, didAvatarRemoteURLChange := m.AvatarRemoteURL()
	_, didLocalFileChange := m.AvatarLocalFileID()

	return didDisplayNameChange || didAvatarRemoteURLChange || didLocalFileChange
}

func updateSystemManagedGroupForUser(ctx context.Context, m *generated.UserMutation, user *generated.User, oldDisplayName string) error {
	displayName, ok := m.DisplayName()

	avatarRemoteURL, isAvatarRemoteURLChanged := m.AvatarRemoteURL()
	avatarLocalFileID, isAvatarLocalFiledIDChanged := m.AvatarLocalFileID()

	if !ok && !isAvatarRemoteURLChanged && !isAvatarLocalFiledIDChanged {
		return nil
	}

	if ok {
		if oldDisplayName == displayName {
			ok = false
		}
	}

	if !ok && !isAvatarRemoteURLChanged && !isAvatarLocalFiledIDChanged {
		return nil
	}

	// the user's memberships span orgs and must not be deduped, the query is pinned to the user id
	memberships, err := m.Client().OrgMembership.Query().
		Where(orgmembership.UserID(user.ID)).
		All(auth.WithInternalReadCrossOrgContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("error querying user's org memberships")
		return err
	}

	groupName := getUserGroupName(oldDisplayName, user.ID)

	for _, membership := range memberships {
		newCtx := auth.WithCaller(ctx, &auth.Caller{
			SubjectID:       user.ID,
			OrganizationID:  membership.OrganizationID,
			OrganizationIDs: []string{membership.OrganizationID},
		})

		groups, err := m.Client().Group.Query().
			Where(
				group.OwnerID(membership.OrganizationID),
				group.IsManaged(true),
				group.Name(groupName),
			).
			All(auth.WithInternalReadContext(newCtx))
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("error querying user's system managed groups for org")
			return err
		}

		if len(groups) == 0 {
			continue
		}

		groupIDs := make([]string, 0, len(groups))
		for _, g := range groups {
			groupIDs = append(groupIDs, g.ID)
		}

		update := m.Client().Group.Update().
			Where(group.IDIn(groupIDs...))

		if ok {
			update.SetName(getUserGroupName(displayName, user.ID)).
				SetDisplayName(displayName).
				SetDescription(getUserGroupName(displayName, user.ID))
		}

		if isAvatarRemoteURLChanged {
			update.SetGravatarLogoURL(avatarRemoteURL)
		}

		if isAvatarLocalFiledIDChanged {
			update.SetAvatarLocalFileID(avatarLocalFileID)
		}

		err = update.Exec(auth.WithInternalOperationContext(newCtx))
		if err != nil {
			logx.FromContext(ctx).Error().Err(err).Msg("error updating system managed group for user")

			return err
		}
	}

	return nil
}
