package urlx

import (
	"context"
	"net/http"

	"github.com/theopenlane/httpsling"
)

// ProbeVerdict is what a single reachability probe concluded about a URL
type ProbeVerdict int

const (
	// ProbeFound means the origin served the URL
	ProbeFound ProbeVerdict = iota
	// ProbeAbsent means the origin answered and the page is not there
	ProbeAbsent
	// ProbeBlocked means we got no answer about the path: a refused method, bot protection,
	// a rate limit, a server error or a transport failure
	ProbeBlocked
)

// Probe tries HEAD first and falls back to GET unless HEAD confirms the page exists.
func Probe(ctx context.Context, requester *httpsling.Requester, rawURL string) (string, ProbeVerdict) {
	if final, verdict := probeURL(ctx, requester, httpsling.Head(rawURL), rawURL); verdict == ProbeFound {
		return final, verdict
	}

	return probeURL(ctx, requester, httpsling.Get(rawURL), rawURL)
}

// probeURL sends a single reachability probe and reports the final URL and its verdict
func probeURL(ctx context.Context, requester *httpsling.Requester, option httpsling.Option, rawURL string) (string, ProbeVerdict) {
	resp, err := requester.SendWithContext(ctx, option)
	if err != nil {
		return "", ProbeBlocked
	}

	defer resp.Body.Close() //nolint:errcheck

	switch {
	case resp.StatusCode == http.StatusNotFound, resp.StatusCode == http.StatusGone:
		return "", ProbeAbsent
	case resp.StatusCode >= http.StatusBadRequest:
		return "", ProbeBlocked
	}

	return responseURL(resp, rawURL), ProbeFound
}

// ContentTypeGuard reports whether a response's media type is one the caller will accept
type ContentTypeGuard func(mediaType string) bool

// FetchBody GETs rawURL and returns its body as text along with the URL it was finally served
// from, so relative references resolve against the right origin after a redirect. ok is false
// for a transport error, a non-200 status, a body over maxBytes, or a media type the guard
// rejects.
func FetchBody(ctx context.Context, requester *httpsling.Requester, rawURL string, maxBytes int64, accept ContentTypeGuard) (body, finalURL string, ok bool) {
	resp, err := requester.SendWithContext(ctx, httpsling.Get(rawURL))
	if err != nil {
		return "", "", false
	}

	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()

		return "", "", false
	}

	if ct := resp.Header.Get(httpsling.HeaderContentType); ct != "" && accept != nil && !accept(ct) {
		_ = resp.Body.Close()

		return "", "", false
	}

	raw, err := ReadBody(resp, MaxSizeValidator(maxBytes))
	if err != nil {
		return "", "", false
	}

	return string(raw), responseURL(resp, rawURL), true
}

func responseURL(resp *http.Response, fallback string) string {
	if resp.Request == nil || resp.Request.URL == nil {
		return fallback
	}

	return resp.Request.URL.String()
}

// ResolveRedirectTarget follows rawURL's HTTP redirect chain via a lightweight HEAD request and returns the origin
func ResolveRedirectTarget(ctx context.Context, requester *httpsling.Requester, rawURL string) string {
	resp, err := requester.SendWithContext(ctx, httpsling.Head(rawURL))
	if err != nil {
		return rawURL
	}

	defer resp.Body.Close()

	if resp.Request == nil || resp.Request.URL == nil {
		return rawURL
	}

	final := *resp.Request.URL
	final.Path = ""
	final.RawQuery = ""
	final.Fragment = ""

	return final.String()
}
