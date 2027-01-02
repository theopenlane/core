package authmanager

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/iam/auth"
)

func TestCreateClaimsWithOrg(t *testing.T) {
	user := &generated.User{ID: "u1", Edges: generated.UserEdges{Setting: &generated.UserSetting{Edges: generated.UserSettingEdges{DefaultOrg: &generated.Organization{ID: "org1"}}}}}
	c := createClaimsWithOrg(context.Background(), user, "")
	if c.OrgID != "org1" || c.UserID != "u1" {
		t.Fatalf("unexpected claims: %#v", c)
	}
	c2 := createClaimsWithOrg(context.Background(), user, "org2")
	if c2.OrgID != "org2" {
		t.Fatalf("target org not used")
	}
}

func TestCreateTokenPairSSORestricted(t *testing.T) {
	user := &generated.User{ID: "u1"}
	ctx := auth.WithCallerSSOOrganization(auth.WithCaller(context.Background(), &auth.Caller{SubjectID: user.ID, OrganizationID: "org1"}), "org1")

	for _, targetOrgID := range []string{"org2", ""} {
		if _, err := (&Client{}).createTokenPair(ctx, user, targetOrgID, false); !errors.Is(err, auth.ErrSSOSessionRestricted) {
			t.Fatalf("target %q: expected sso restricted error, got %v", targetOrgID, err)
		}
	}
}

func TestCreateTokenPairUserNotActive(t *testing.T) {
	for _, status := range []enums.UserStatus{enums.UserStatusSuspended, enums.UserStatusDeactivated, enums.UserStatusInactive} {
		user := &generated.User{ID: "u1", Edges: generated.UserEdges{Setting: &generated.UserSetting{Status: status}}}

		if _, err := (&Client{}).createTokenPair(context.Background(), user, "org1", false); !errors.Is(err, ErrUserNotActive) {
			t.Fatalf("status %q: expected user not active error, got %v", status, err)
		}
	}
}

func TestSkipOrgValidation(t *testing.T) {
	ctx := context.Background()
	if skipOrgValidation(ctx) {
		t.Fatalf("expected false")
	}
	ctx = auth.WithInternalCrossOrgContext(ctx)
	if !skipOrgValidation(ctx) {
		t.Fatalf("expected true for internal request")
	}
}

func TestAnonymousPrefixes(t *testing.T) {
	// Verify that the prefix constants are correct
	if !strings.HasPrefix(AnonTrustCenterJWTPrefix, "anon_") {
		t.Errorf("AnonTrustCenterJWTPrefix should start with 'anon_', got: %s", AnonTrustCenterJWTPrefix)
	}

	if !strings.HasPrefix(AnonQuestionnaireJWTPrefix, "anon_") {
		t.Errorf("AnonQuestionnaireJWTPrefix should start with 'anon_', got: %s", AnonQuestionnaireJWTPrefix)
	}

	// Verify they are different
	if AnonTrustCenterJWTPrefix == AnonQuestionnaireJWTPrefix {
		t.Error("AnonTrustCenterJWTPrefix and AnonQuestionnaireJWTPrefix should be different")
	}

	// Verify expected values
	if AnonTrustCenterJWTPrefix != "anon_trustcenter_" {
		t.Errorf("Expected AnonTrustCenterJWTPrefix to be 'anon_trustcenter_', got: %s", AnonTrustCenterJWTPrefix)
	}

	if AnonQuestionnaireJWTPrefix != "anon_questionnaire_" {
		t.Errorf("Expected AnonQuestionnaireJWTPrefix to be 'anon_questionnaire_', got: %s", AnonQuestionnaireJWTPrefix)
	}
}
