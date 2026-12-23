package domainscan

import (
	"context"
	"net"
	"sync"

	"github.com/theopenlane/httpsling"

	"github.com/theopenlane/core/v2/pkg/urlx"
)

// userAgent identifies this scanner to servers it probes
const userAgent = "theopenlane-domainscan/1.0"

// trustCenterCandidateSubdomains are subdomain prefixes commonly used for a
// company's trust/security/compliance portal, tried in this order.
var trustCenterCandidateSubdomains = []string{"trust", "security", "compliance"}

func validateURL(ctx context.Context, rawURL string) (string, error) {
	parsed, err := urlx.Parse(rawURL)
	if err != nil {
		return "", err
	}

	if _, err := net.DefaultResolver.LookupHost(ctx, fqdn(parsed.Hostname())); err != nil {
		return "", err
	}

	return parsed.String(), nil
}

// trustCenterURLs derives candidate trust center URLs for rawURL, one per
// entry in trustCenterCandidateSubdomains (e.g. trust.<domain>, security.<domain>).
func trustCenterURLs(rawURL string) ([]string, bool) {
	urls := make([]string, 0, len(trustCenterCandidateSubdomains))

	for _, sub := range trustCenterCandidateSubdomains {
		derived, err := urlx.SubdomainURL(rawURL, sub)
		if err != nil {
			return nil, false
		}

		urls = append(urls, derived)
	}

	return urls, true
}

// statusPageURL derives a status.<domain> URL from the given domain
func statusPageURL(rawURL string) (string, bool) {
	candidate, err := urlx.SubdomainURL(rawURL, "status")

	return candidate, err == nil
}

// scanRequester lazily builds the shared prober with the scanner User-Agent set,
// constructed once so probes reuse pooled connections
// scan targets are customer-supplied, so every dial including redirect hops must reach a public address
var scanRequester = sync.OnceValues(func() (*httpsling.Requester, error) {
	return urlx.NewPublicRequester(httpsling.Header(httpsling.HeaderUserAgent, userAgent))
})

// urlReachable reports whether rawURL is worth fetching, returning the final URL after any
// redirects
func urlReachable(ctx context.Context, rawURL string) (string, bool) {
	requester, err := scanRequester()
	if err != nil {
		return rawURL, true
	}

	final, verdict := urlx.Probe(ctx, requester, rawURL)
	switch verdict {
	case urlx.ProbeFound:
		return final, true
	case urlx.ProbeAbsent:
		return "", false
	default:
		// blocked, refused or unreachable by this prober: let the renderer decide
		return rawURL, true
	}
}

func fetchBody(ctx context.Context, rawURL string, maxBytes int64, accept urlx.ContentTypeGuard) (body, finalURL string, ok bool) {
	requester, err := scanRequester()
	if err != nil {
		return "", "", false
	}

	return urlx.FetchBody(ctx, requester, rawURL, maxBytes, accept)
}
