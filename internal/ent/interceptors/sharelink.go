package interceptors

import (
	"context"
	"net/url"

	"entgo.io/ent"
	"github.com/theopenlane/gqlgen-plugins/graphutils"
	"github.com/theopenlane/iam/auth"
	"github.com/theopenlane/logx"

	"github.com/theopenlane/core/common/enums"
	"github.com/theopenlane/core/v2/internal/domains"
	"github.com/theopenlane/core/v2/internal/ent/generated"
	"github.com/theopenlane/core/v2/internal/ent/generated/customdomain"
	"github.com/theopenlane/core/v2/internal/ent/generated/intercept"
	"github.com/theopenlane/core/v2/internal/ent/privacy/utils"
	"github.com/theopenlane/core/v2/pkg/objects/storage/proxy"
)

const (
	// shareLinkURLField is the computed share link field holding the share URL
	shareLinkURLField = "url"
	// shareLinkDomainScheme is the scheme share URLs on an organization's custom domain are served over
	shareLinkDomainScheme = "https"
)

// InterceptorShareLinkURL sets the url field on share link query results when it is requested, for the links the
// caller created; the URL carries the share token, so it is never handed to another member of the organization
func InterceptorShareLinkURL() ent.Interceptor {
	return ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return intercept.ShareLinkFunc(func(ctx context.Context, q *generated.ShareLinkQuery) (generated.Value, error) {
			v, err := next.Query(ctx, q)
			if err != nil {
				return nil, err
			}

			if q.ObjectManager == nil || !graphutils.CheckForRequestedField(ctx, shareLinkURLField) {
				return v, nil
			}

			caller, ok := auth.CallerFromContext(ctx)
			if !ok {
				return v, nil
			}

			links, ok := v.([]*generated.ShareLink)
			if !ok {
				return v, nil
			}

			client := utils.EntClientFromContext(ctx)
			defaultBaseURL := q.ObjectManager.Links().BaseURL
			baseURLs := map[string]string{}

			for _, link := range links {
				baseURL, ok := baseURLs[link.OwnerID]
				if !ok {
					baseURL = ShareLinkBaseURL(ctx, client, link.OwnerID, defaultBaseURL)
					baseURLs[link.OwnerID] = baseURL
				}

				setShareLinkURL(link, caller, baseURL)
			}

			return v, nil
		})
	})
}

// setShareLinkURL sets the share URL on the link when the caller is the member who created it
func setShareLinkURL(link *generated.ShareLink, caller *auth.Caller, baseURL string) {
	if link.CreatedBy != caller.SubjectID {
		return
	}

	link.URL = proxy.ComposeShareURL(baseURL, link.ID, link.Token)
}

// ShareLinkBaseURL returns the base URL the organization's share URLs are composed on
func ShareLinkBaseURL(ctx context.Context, client *generated.Client, orgID, defaultBaseURL string) string {
	hostname, err := domains.VerifiedHostname(ctx, client,
		customdomain.OwnerID(orgID),
		customdomain.PurposeEQ(enums.DomainPurposeSharelink),
		customdomain.DomainTypeEQ(enums.CustomDomainTypeExternal),
	)
	if err != nil {
		logx.FromContext(ctx).Warn().Err(err).Msg("error resolving share link custom domain, using the default share URL")

		return defaultBaseURL
	}

	if hostname == "" {
		return defaultBaseURL
	}

	baseURL, err := url.Parse(defaultBaseURL)
	if err != nil {
		logx.FromContext(ctx).Warn().Err(err).Msg("error parsing share link base URL, using the default share URL")

		return defaultBaseURL
	}

	baseURL.Scheme = shareLinkDomainScheme
	baseURL.Host = hostname

	return baseURL.String()
}
