package email

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/samber/lo"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/iam/tokens"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/accessgrant"
	"github.com/theopenlane/core/v2/internal/ent/generated/organization"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcenter"
	"github.com/theopenlane/core/v2/internal/ent/generated/trustcentersetting"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
	"github.com/theopenlane/core/v2/internal/integrations/types"
	"github.com/theopenlane/core/v2/pkg/federaldomains"
	"github.com/theopenlane/core/v2/pkg/shortlinks"
	"github.com/theopenlane/core/v2/pkg/urlx"
	"github.com/theopenlane/logx"
)

// defaultTrustCenterDomain is the fallback domain for trust center URLs when no custom domain is configured
var defaultTrustCenterDomain string

// SetDefaultTrustCenterDomain sets the fallback domain for trust center URLs
func SetDefaultTrustCenterDomain(domain string) {
	defaultTrustCenterDomain = domain
}

// trustCenterBaseURL builds the base URL for a trust center using its custom
// domain when available, falling back to the configured default domain
func trustCenterBaseURL(tc *generated.TrustCenter, defaultDomain string) url.URL {
	u := url.URL{Scheme: "https"}

	if tc.Edges.CustomDomain != nil {
		host := tc.Edges.CustomDomain.CnameRecord
		if normalized, err := urlx.NormalizeHostname(host); err == nil {
			host = normalized
		}

		u.Host = host

		return u
	}

	host := defaultDomain
	if normalized, err := urlx.NormalizeHostname(host); err == nil {
		host = normalized
	}

	u.Host = host
	u.Path = "/" + tc.Slug

	return u
}

// trustCenterNDAURL builds the NDA signing URL for a trust center
func trustCenterNDAURL(tc *generated.TrustCenter, defaultDomain string) url.URL {
	u := trustCenterBaseURL(tc, defaultDomain)
	u.Path = "/" + tc.Slug + "/access/sign-nda"

	return u
}

// trustCenterAPITokenURL builds the URL an access grant holder creates their API token at
func trustCenterAPITokenURL(tc *generated.TrustCenter, defaultDomain string) url.URL {
	u := trustCenterBaseURL(tc, defaultDomain)
	u.Path += "/access/api-token"

	return u
}

// trustCenterResolveResult captures the resolved URL and org name from trust center lookup
type trustCenterResolveResult struct {
	URL     string
	OrgName string
}

// anonSubject is who an anonymous trust center link is issued for
type anonSubject struct {
	// Prefix is the token subject prefix that tells the kind of subject
	Prefix string
	// ID is the identifier of the subject, an nda request or an access grant
	ID string
	// Email is the email address carried by the token
	Email string
	// ExpiresAt is when the subject stops giving access, the token never outlives it
	ExpiresAt *time.Time
}

// resolveTrustCenterAnonURL loads a trust center and generates an anonymous access token URL
func resolveTrustCenterAnonURL(ctx context.Context, req types.OperationRequest, subject anonSubject, trustCenterID string, purpose shortlinks.Purpose, buildURL func(*generated.TrustCenter, string) url.URL) (trustCenterResolveResult, error) {
	tc, err := req.DB.TrustCenter.Query().
		Where(trustcenter.IDEQ(trustCenterID)).
		WithCustomDomain().
		WithSetting().
		Only(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Str("trust_center_id", trustCenterID).Msg("failed loading trust center for email")

		return trustCenterResolveResult{}, fmt.Errorf("%w: %w", ErrSendFailed, err)
	}

	var orgName string
	if tc.Edges.Setting != nil {
		orgName = tc.Edges.Setting.CompanyName
	}

	duration := req.DB.TokenManager.Config().TrustCenterNDARequestAccessDuration
	if subject.ExpiresAt != nil {
		duration = min(duration, time.Until(*subject.ExpiresAt))
	}

	baseURL := buildURL(tc, defaultTrustCenterDomain)

	result, err := urlx.GenerateAnonTokenURL(ctx, req.DB.TokenManager, req.DB.Shortlinks, baseURL, urlx.AnonTokenRequest{
		Prefix:    subject.Prefix,
		SubjectID: subject.ID,
		OrgID:     tc.OwnerID,
		Email:     subject.Email,
		Purpose:   purpose,
		Duration:  duration,
		ExtraClaims: func(c *tokens.Claims) {
			c.TrustCenterID = trustCenterID
		},
	})
	if err != nil {
		return trustCenterResolveResult{}, fmt.Errorf("%w: %w", ErrSendFailed, err)
	}

	return trustCenterResolveResult{URL: result.URL, OrgName: orgName}, nil
}

// resolveAccessGrantURL generates the trust center URL carrying a credential for an active access grant
func resolveAccessGrantURL(ctx context.Context, req types.OperationRequest, grantID, trustCenterID string, purpose shortlinks.Purpose, buildURL func(*generated.TrustCenter, string) url.URL) (trustCenterResolveResult, error) {
	ownerID, err := req.DB.TrustCenter.Query().
		Where(trustcenter.IDEQ(trustCenterID)).
		Select(trustcenter.FieldOwnerID).
		String(ctx)
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed loading trust center owner for email")

		return trustCenterResolveResult{}, fmt.Errorf("%w: %w", ErrSendFailed, err)
	}

	grant, err := req.DB.AccessGrant.Query().
		Where(
			accessgrant.ID(grantID),
			accessgrant.TrustCenterID(trustCenterID),
			accessgrant.StatusEQ(enums.AccessGrantStatusActive),
			accessgrant.Or(accessgrant.ExpiresAtIsNil(), accessgrant.ExpiresAtGT(time.Now())),
		).
		Only(utils.WithOrgInternalReadCaller(ctx, ownerID))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed loading active access grant for email")

		return trustCenterResolveResult{}, fmt.Errorf("%w: %w", ErrAccessGrantNotActive, err)
	}

	subject := anonSubject{Prefix: authmanager.AnonAccessGrantJWTPrefix, ID: grant.ID, Email: grant.Email, ExpiresAt: grant.ExpiresAt}

	return resolveTrustCenterAnonURL(ctx, req, subject, trustCenterID, purpose, buildURL)
}

// resolveTrustCenterNDARequestFields populates NDAURL and OrgName on the input when empty
func resolveTrustCenterNDARequestFields(ctx context.Context, req types.OperationRequest, _ RuntimeEmailConfig, input *TrustCenterNDARequestEmail) error {
	if input.NDAURL != "" {
		return nil
	}

	if input.RequestID == "" || input.TrustCenterID == "" {
		return ErrMissingURLResolutionFields
	}

	subject := anonSubject{Prefix: authmanager.AnonTrustCenterJWTPrefix, ID: input.RequestID, Email: input.Email}

	result, err := resolveTrustCenterAnonURL(ctx, req, subject, input.TrustCenterID, shortlinks.PurposeTrustCenterNDARequest, trustCenterNDAURL)
	if err != nil {
		return err
	}

	input.NDAURL = result.URL
	if input.OrgName == "" {
		input.OrgName = result.OrgName
	}

	return nil
}

// resolveTrustCenterNDASignedFields populates TrustCenterURL and OrgName on the input when empty
func resolveTrustCenterNDASignedFields(ctx context.Context, req types.OperationRequest, _ RuntimeEmailConfig, input *TrustCenterNDASignedEmail) error {
	if input.TrustCenterURL != "" {
		return nil
	}

	if input.AccessGrantID == "" || input.TrustCenterID == "" {
		return ErrMissingURLResolutionFields
	}

	result, err := resolveAccessGrantURL(ctx, req, input.AccessGrantID, input.TrustCenterID, shortlinks.PurposeTrustCenterNDASigned, trustCenterBaseURL)
	if err != nil {
		return err
	}

	input.TrustCenterURL = result.URL

	if input.OrgName == "" {
		input.OrgName = result.OrgName
	}

	return nil
}

// resolveTrustCenterAuthFields populates AuthURL and OrgName on the input when empty
func resolveTrustCenterAuthFields(ctx context.Context, req types.OperationRequest, _ RuntimeEmailConfig, input *TrustCenterAuthEmail) error {
	if input.AuthURL != "" {
		return nil
	}

	if input.AccessGrantID == "" || input.TrustCenterID == "" {
		return fmt.Errorf("%w: AccessGrantID and TrustCenterID are required when AuthURL is empty", ErrMissingURLResolutionFields)
	}

	result, err := resolveAccessGrantURL(ctx, req, input.AccessGrantID, input.TrustCenterID, shortlinks.PurposeTrustCenterAuth, trustCenterBaseURL)
	if err != nil {
		return err
	}

	input.AuthURL = result.URL
	if input.OrgName == "" {
		input.OrgName = result.OrgName
	}

	if !federaldomains.AccessEmail(input.Email) {
		return nil
	}

	enabled, err := req.DB.AccessGrant.Query().
		Where(
			accessgrant.ID(input.AccessGrantID),
			accessgrant.HasTrustCenterWith(trustcenter.HasSettingWith(trustcentersetting.APIAccessEnabled(true))),
		).
		Exist(auth.WithInternalReadContext(ctx))
	if err != nil {
		logx.FromContext(ctx).Error().Err(err).Msg("failed checking api access of access grant for email")

		return fmt.Errorf("%w: %w", ErrSendFailed, err)
	}

	if !enabled {
		return nil
	}

	token, err := resolveAccessGrantURL(ctx, req, input.AccessGrantID, input.TrustCenterID, shortlinks.PurposeTrustCenterAuth, trustCenterAPITokenURL)
	if err != nil {
		return err
	}

	input.APITokenURL = token.URL

	return nil
}

// resolveQuestionnaireOrgName populates OrgName from the caller's organization when empty
func resolveQuestionnaireOrgName(ctx context.Context, req types.OperationRequest, _ RuntimeEmailConfig, input *QuestionnaireAuthEmail) error {
	if input.OrgName != "" {
		return nil
	}

	orgID, err := auth.GetOrganizationIDFromContext(ctx)
	if err != nil {
		return nil
	}

	input.OrgName = organizationDisplayName(ctx, req.DB, orgID)

	return nil
}

// organizationDisplayName returns the organization display name, falling back to its name, or empty when it cannot be loaded
func organizationDisplayName(ctx context.Context, db *generated.Client, orgID string) string {
	org, err := db.Organization.Query().
		Where(organization.IDEQ(orgID)).
		Select(organization.FieldDisplayName, organization.FieldName).
		Only(ctx)
	if err != nil {
		logx.FromContext(ctx).Warn().Err(err).Str("org_id", orgID).Msg("failed resolving org name for questionnaire email")
		return ""
	}

	return lo.CoalesceOrEmpty(org.DisplayName, org.Name)
}
