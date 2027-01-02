package auth

import (
	"context"
	"testing"
	"time"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	ent "github.com/theopenlane/core/v2/internal/ent/generated"
	generated "github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/iam/auth"
)

func TestAPITokenSSOAuthorization(t *testing.T) {
	tok := &generated.APIToken{
		ID:       "t1",
		OwnerID:  "org",
		Name:     "token",
		Token:    "tola_token",
		IsActive: true,
	}

	origFetch := fetchAPITokenFunc
	origSSO := isSSOEnforcedFunc
	defer func() { fetchAPITokenFunc = origFetch; isSSOEnforcedFunc = origSSO }()

	fetchAPITokenFunc = func(context.Context, *generated.Client, string) (*generated.APIToken, error) {
		return tok, nil
	}
	isSSOEnforcedFunc = func(context.Context, *generated.Client, string) (bool, error) { return true, nil }
	isSystemAdminFunc = func(context.Context, *generated.Client, string, string) (bool, error) {
		return false, nil
	}

	_, _, err := isValidAPIToken(context.Background(), (*generated.Client)(nil), tok.Token)
	assert.Check(t, is.ErrorIs(err, ErrTokenSSORequired))

	tok.SSOAuthorizations = models.SSOAuthorizationMap{"org": time.Now()}

	au, id, err := isValidAPIToken(context.Background(), (*generated.Client)(nil), tok.Token)
	assert.Check(t, err)
	assert.Check(t, is.Equal(tok.ID, id))
	assert.Check(t, is.DeepEqual([]string{tok.OwnerID}, au.OrganizationIDs))
}

func TestPATTokenSSOAuthorization(t *testing.T) {
	user := &generated.User{ID: "u1", Email: "u@example.com", DisplayName: "u", Edges: generated.UserEdges{Setting: &generated.UserSetting{Status: enums.UserStatusActive}}}
	org := &generated.Organization{ID: "org", Name: "org"}
	pat := &generated.PersonalAccessToken{
		ID:       "p1",
		OwnerID:  user.ID,
		Token:    "tolp_token",
		IsActive: true,
		Edges: generated.PersonalAccessTokenEdges{
			Owner:         user,
			Organizations: []*generated.Organization{org},
		},
	}

	origPAT := fetchPATFunc
	origMustSSO := userMustSSOFunc
	origAuth := isPATSSOAuthorizedFunc
	origGetOrgRole := getOrgRoleFunc
	defer func() {
		fetchPATFunc = origPAT
		userMustSSOFunc = origMustSSO
		isPATSSOAuthorizedFunc = origAuth
		getOrgRoleFunc = origGetOrgRole
	}()

	fetchPATFunc = func(context.Context, *generated.Client, string) (*generated.PersonalAccessToken, error) {
		return pat, nil
	}

	// the owner must SSO (enforced and not exempt), so the token must be SSO-authorized
	userMustSSOFunc = func(context.Context, *generated.Client, string, string) (bool, error) { return true, nil }

	isPATSSOAuthorizedFunc = func(context.Context, *generated.Client, string, string) (bool, error) {
		if pat.SSOAuthorizations == nil {
			return false, nil
		}
		_, ok := pat.SSOAuthorizations[org.ID]
		return ok, nil
	}
	isSystemAdminFunc = func(context.Context, *generated.Client, string, string) (bool, error) {
		return false, nil
	}

	getOrgRoleFunc = func(ctx context.Context, db *ent.Client, userID, orgID string) *auth.OrganizationRoleType {
		// the owner is a member, sso doesn't depend on the role
		role := auth.MemberRole
		return &role
	}

	_, _, err := isValidPersonalAccessToken(context.Background(), (*generated.Client)(nil), pat.Token, "")
	assert.Check(t, is.ErrorIs(err, ErrTokenSSORequired))

	pat.SSOAuthorizations = models.SSOAuthorizationMap{org.ID: time.Now()}

	au, id, err := isValidPersonalAccessToken(context.Background(), (*generated.Client)(nil), pat.Token, "")
	assert.Check(t, err)
	assert.Check(t, is.Equal(pat.ID, id))
	assert.Check(t, is.Equal(user.ID, au.SubjectID))
	assert.Check(t, is.DeepEqual([]string{org.ID}, au.OrganizationIDs))
	assert.Check(t, is.Len(au.OrganizationID, 0))

	userDefaultOrg := org.ID

	au, id, err = isValidPersonalAccessToken(context.Background(), (*generated.Client)(nil), pat.Token, userDefaultOrg)
	assert.Check(t, err)
	assert.Check(t, is.Equal(org.ID, au.OrganizationID))
}

// TestPATTokenSSOExemptOwner verifies that when the token owner is SSO-exempt for the organization
// (userMustSSO resolves false even though the org enforces SSO), the personal access token does not
// require SSO authorization
func TestPATTokenSSOExemptOwner(t *testing.T) {
	user := &generated.User{ID: "u1", Email: "u@example.com", DisplayName: "u", Edges: generated.UserEdges{Setting: &generated.UserSetting{Status: enums.UserStatusActive}}}
	org := &generated.Organization{ID: "org", Name: "org"}
	pat := &generated.PersonalAccessToken{
		ID:       "p1",
		OwnerID:  user.ID,
		Token:    "tolp_token",
		IsActive: true,
		Edges: generated.PersonalAccessTokenEdges{
			Owner:         user,
			Organizations: []*generated.Organization{org},
		},
	}

	origPAT := fetchPATFunc
	origMustSSO := userMustSSOFunc
	origAuth := isPATSSOAuthorizedFunc
	origGetOrgRole := getOrgRoleFunc
	defer func() {
		fetchPATFunc = origPAT
		userMustSSOFunc = origMustSSO
		isPATSSOAuthorizedFunc = origAuth
		getOrgRoleFunc = origGetOrgRole
	}()

	fetchPATFunc = func(context.Context, *generated.Client, string) (*generated.PersonalAccessToken, error) {
		return pat, nil
	}

	// owner is exempt, so SSO authorization must not be required
	userMustSSOFunc = func(context.Context, *generated.Client, string, string) (bool, error) { return false, nil }

	isPATSSOAuthorizedFunc = func(context.Context, *generated.Client, string, string) (bool, error) {
		t.Fatal("SSO authorization must not be checked for an exempt owner")
		return false, nil
	}
	isSystemAdminFunc = func(context.Context, *generated.Client, string, string) (bool, error) {
		return false, nil
	}
	getOrgRoleFunc = func(ctx context.Context, db *ent.Client, userID, orgID string) *auth.OrganizationRoleType {
		role := auth.MemberRole
		return &role
	}

	au, id, err := isValidPersonalAccessToken(context.Background(), (*generated.Client)(nil), pat.Token, "")
	assert.Check(t, err)
	assert.Check(t, is.Equal(pat.ID, id))
	assert.Check(t, is.Equal(user.ID, au.SubjectID))
	assert.Check(t, is.DeepEqual([]string{org.ID}, au.OrganizationIDs))
}
