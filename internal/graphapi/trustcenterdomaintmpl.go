package graphapi

import (
	"context"
	"strings"

	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/utils/keygen"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/mappabledomain"
	"github.com/theopenlane/core/v2/internal/graphapi/common"
	"github.com/theopenlane/core/v2/pkg/urlx"
)

// previewDomainSuffixLength is the length of the random suffix on a preview hostname
const previewDomainSuffixLength = 9

// trustCenterMappableDomainID returns the mappable domain of the trust center cname target
func (r *mutationResolver) trustCenterMappableDomainID(ctx context.Context) (string, error) {
	cnameTarget := r.domainTargets[enums.DomainPurposeTrustcenter]
	if cnameTarget == "" {
		return "", common.ErrMissingDomainCnameTarget
	}

	if normalized, err := urlx.NormalizeHostname(cnameTarget); err == nil {
		cnameTarget = normalized
	}

	return withTransactionalMutation(ctx).MappableDomain.Query().Where(mappabledomain.Name(cnameTarget)).FirstID(ctx)
}

// createTrustCenterPreviewDomain creates the preview hostname of the trust center, served by the
// wildcard record and route of the preview domain
func (r *mutationResolver) createTrustCenterPreviewDomain(ctx context.Context, trustCenter *generated.TrustCenter) error {
	action := common.Action{Action: common.ActionCreate, Object: "trustcenterpreviewdomain"}

	if r.trustCenterPreviewDomain == "" {
		return parseRequestError(ctx, common.ErrMissingTrustCenterPreviewDomain, action)
	}

	mappableDomainID, err := r.trustCenterMappableDomainID(ctx)
	if err != nil {
		return parseRequestError(ctx, err, action)
	}

	hostname := trustCenter.Slug + "-" + strings.ToLower(keygen.AlphaNumeric(previewDomainSuffixLength)) + "." + r.trustCenterPreviewDomain

	// access to the trust center was checked by the caller; the domain itself is system managed
	customDomain, err := withTransactionalMutation(ctx).CustomDomain.Create().
		SetInput(generated.CreateCustomDomainInput{
			CnameRecord:      hostname,
			OwnerID:          &trustCenter.OwnerID,
			MappableDomainID: mappableDomainID,
			TrustCenterID:    &trustCenter.ID,
			DomainType:       new(enums.CustomDomainTypePreview),
			Purpose:          new(enums.DomainPurposeTrustcenter),
		}).
		Save(auth.WithInternalOperationContext(ctx))
	if err != nil {
		return parseRequestError(ctx, err, action)
	}

	err = withTransactionalMutation(ctx).TrustCenter.UpdateOneID(trustCenter.ID).
		SetInput(generated.UpdateTrustCenterInput{
			PreviewDomainID: &customDomain.ID,
			PreviewStatus:   new(enums.TrustCenterPreviewStatusReady),
		}).
		Exec(ctx)
	if err != nil {
		return parseRequestError(ctx, err, action)
	}

	return nil
}
