package hooks

import (
	"context"
	"testing"
	"time"

	"gotest.tools/v3/assert"
	is "gotest.tools/v3/assert/cmp"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/common/models"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/httpserve/authmanager"
)

// ProcessNDARequestApproval decides a requested nda request by the approval rules, for the tests outside the package
func ProcessNDARequestApproval(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest) (*generated.TrustCenterNDARequest, error) {
	return processApproval(ctx, client, request)
}

// GrantAccessRequestWithoutAgreement applies a request that has no agreement to sign, for the tests outside the package
func GrantAccessRequestWithoutAgreement(ctx context.Context, client *generated.Client, request *generated.TrustCenterNDARequest) (bool, error) {
	return grantAccessRequestWithoutAgreement(ctx, client, request)
}

func TestFederalRequestApproved(t *testing.T) {
	federal := &generated.TrustCenterNDARequest{Email: "requester@gsa.gov"}
	commercial := &generated.TrustCenterNDARequest{Email: "requester@example.com"}
	approving := models.TrustCenterNDARequestSetting{ApproveFederalDomains: true}

	assert.Check(t, federalRequestApproved(federal, approving))
	assert.Check(t, !federalRequestApproved(federal, models.TrustCenterNDARequestSetting{}))
	assert.Check(t, !federalRequestApproved(commercial, approving))
}

func TestNDARuleStatus(t *testing.T) {
	request := &generated.TrustCenterNDARequest{Email: "requester@example.com"}

	tests := []struct {
		name         string
		setting      generated.TrustCenterSetting
		restricted   bool
		expected     enums.TrustCenterNDARequestStatus
		autoApproved bool
	}{
		{
			name:     "auto approval off goes to a user",
			setting:  generated.TrustCenterSetting{},
			expected: enums.TrustCenterNDARequestStatusNeedsApproval,
		},
		{
			name: "a restricted request goes to a user",
			setting: generated.TrustCenterSetting{
				EnableAutoApproval: true,
				AutoApprovalRules:  models.TrustCenterNDARequestSetting{UseDomainAllowlist: true, DomainAllowlist: []string{"example.com"}},
			},
			restricted: true,
			expected:   enums.TrustCenterNDARequestStatusNeedsApproval,
		},
		{
			name: "an allowed domain is approved",
			setting: generated.TrustCenterSetting{
				EnableAutoApproval: true,
				AutoApprovalRules:  models.TrustCenterNDARequestSetting{UseDomainAllowlist: true, DomainAllowlist: []string{"example.com"}},
			},
			expected:     enums.TrustCenterNDARequestStatusApproved,
			autoApproved: true,
		},
		{
			name: "a blocked domain is declined",
			setting: generated.TrustCenterSetting{
				EnableAutoApproval: true,
				AutoApprovalRules:  models.TrustCenterNDARequestSetting{UseDomainBlocklist: true, DomainBlocklist: []string{"example.com"}},
			},
			expected: enums.TrustCenterNDARequestStatusDeclined,
		},
		{
			name: "a blocked domain goes to a user when failures are approved manually",
			setting: generated.TrustCenterSetting{
				EnableAutoApproval: true,
				AutoApprovalRules: models.TrustCenterNDARequestSetting{
					UseDomainBlocklist:      true,
					DomainBlocklist:         []string{"example.com"},
					ManualApprovalOnFailure: true,
				},
			},
			expected: enums.TrustCenterNDARequestStatusNeedsApproval,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			status, autoApproved, err := ndaRuleStatus(t.Context(), nil, request, &tc.setting, tc.restricted)
			assert.NilError(t, err)
			assert.Check(t, is.Equal(tc.expected, status))
			assert.Check(t, is.Equal(tc.autoApproved, autoApproved))
		})
	}
}

func TestAccessRequestExcluded(t *testing.T) {
	request := &generated.TrustCenterNDARequest{Email: "requester@example.com"}
	client := &generated.Client{}

	blocked := models.TrustCenterNDARequestSetting{UseDomainBlocklist: true, DomainBlocklist: []string{"example.com"}}
	allowed := models.TrustCenterNDARequestSetting{UseDomainAllowlist: true, DomainAllowlist: []string{"example.com"}}

	assert.Check(t, accessRequestExcluded(t.Context(), client, blocked, request))
	assert.Check(t, !accessRequestExcluded(t.Context(), client, allowed, request))
	assert.Check(t, !accessRequestExcluded(t.Context(), client, models.TrustCenterNDARequestSetting{}, request))
}

func TestApprovedSinceRevoke(t *testing.T) {
	revokedAt := time.Now()
	before := models.DateTime(revokedAt.Add(-time.Hour))
	after := models.DateTime(revokedAt.Add(time.Hour))

	revoked := &generated.AccessGrant{RevokedAt: &revokedAt}

	assert.Check(t, approvedSinceRevoke(&generated.TrustCenterNDARequest{ApprovedAt: &after}, revoked))
	assert.Check(t, !approvedSinceRevoke(&generated.TrustCenterNDARequest{ApprovedAt: &before}, revoked))
	assert.Check(t, !approvedSinceRevoke(&generated.TrustCenterNDARequest{}, revoked))
	assert.Check(t, !approvedSinceRevoke(&generated.TrustCenterNDARequest{ApprovedAt: &after}, &generated.AccessGrant{}))
}

func TestAccessRequestOfSubject(t *testing.T) {
	for _, subjectID := range []string{authmanager.AnonTrustCenterJWTPrefix + "request", authmanager.AnonAccessGrantJWTPrefix + "grant"} {
		linked, ok := accessRequestOfSubject(subjectID)
		assert.Check(t, ok)
		assert.Check(t, linked != nil)
	}

	linked, ok := accessRequestOfSubject(authmanager.AnonAccessRecordJWTPrefix + "record")
	assert.Check(t, !ok)
	assert.Check(t, linked == nil)
}
