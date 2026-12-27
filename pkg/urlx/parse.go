package urlx

import (
	"net/url"
	"strings"

	"golang.org/x/net/publicsuffix"
)

const (
	// schemeHTTP is the plaintext web scheme
	schemeHTTP = "http"
	// schemeHTTPS is the TLS web scheme applied when input lacks a scheme
	schemeHTTPS = "https"
	// schemeSeparator splits a scheme from the remainder of a URL
	schemeSeparator = "://"
)

// Parse parses rawURL after trimming surrounding whitespace, applying the https
// scheme when rawURL has none, and requires the result to contain a hostname and
// an http or https scheme
func Parse(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, ErrEmptyURL
	}

	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" {
		if strings.Contains(trimmed, schemeSeparator) {
			if err != nil {
				return nil, ErrInvalidURL
			}

			return nil, ErrMissingHost
		}

		if parsed, err = url.Parse(schemeHTTPS + schemeSeparator + trimmed); err != nil {
			return nil, ErrInvalidURL
		}
	}

	if parsed.Hostname() == "" {
		return nil, ErrMissingHost
	}

	if parsed.Scheme == "" {
		parsed.Scheme = schemeHTTPS
	}

	if !isHTTPScheme(parsed.Scheme) {
		return nil, ErrUnsupportedScheme
	}

	return parsed, nil
}

// ParseAbsolute parses rawURL after trimming surrounding whitespace, requiring an
// explicit http or https scheme and a host
func ParseAbsolute(rawURL string) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, ErrEmptyURL
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, ErrInvalidURL
	}

	if !isHTTPScheme(parsed.Scheme) {
		return nil, ErrUnsupportedScheme
	}

	if parsed.Host == "" {
		return nil, ErrMissingHost
	}

	return parsed, nil
}

// NormalizeHostname extracts the hostname from a URL or raw host input,
// lowercasing it and stripping any trailing dots
func NormalizeHostname(rawURL string) (string, error) {
	parsed, err := Parse(rawURL)
	if err != nil {
		return "", err
	}

	host := strings.TrimRight(strings.ToLower(parsed.Hostname()), ".")
	if host == "" {
		return "", ErrMissingHost
	}

	return host, nil
}

// WithoutQuery returns rawURL with its query string and fragment removed,
// returning rawURL unchanged when it cannot be parsed
func WithoutQuery(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}

	parsed.RawQuery = ""
	parsed.Fragment = ""

	return parsed.String()
}

// isHTTPScheme reports whether scheme is http or https
func isHTTPScheme(scheme string) bool {
	return scheme == schemeHTTP || scheme == schemeHTTPS
}

// ApexDomain returns the registrable (eTLD+1) domain for rawURL, e.g.
// "www.mail.example.co.uk" -> "example.co.uk"
func ApexDomain(rawURL string) (string, error) {
	_, host, err := parseApex(rawURL)

	return host, err
}

// parseApex parses rawURL and returns it alongside its registrable domain
func parseApex(rawURL string) (*url.URL, string, error) {
	parsed, err := Parse(rawURL)
	if err != nil {
		return nil, "", err
	}

	host, err := publicsuffix.EffectiveTLDPlusOne(parsed.Hostname())
	if err != nil {
		return nil, "", err
	}

	return parsed, host, nil
}

// SubdomainURL returns rawURL pointed at sub.<apex>, with any path, query and fragment
// dropped, e.g. SubdomainURL("https://www.example.com/pricing", "status") ->
// "https://status.example.com"
func SubdomainURL(rawURL, sub string) (string, error) {
	parsed, host, err := parseApex(rawURL)
	if err != nil {
		return "", err
	}

	parsed.Host = sub + "." + host
	parsed.Path = ""
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return parsed.String(), nil
}

// SubpathURL returns the URL formed by pointing rawURL at path
func SubpathURL(rawURL, path string) (string, error) {
	parsed, err := Parse(rawURL)
	if err != nil {
		return "", err
	}

	parsed.Path = "/" + path
	parsed.RawQuery = ""
	parsed.Fragment = ""

	return parsed.String(), nil
}
