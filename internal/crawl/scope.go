// scope.go decides which URLs the crawler is allowed to follow and normalizes
// link targets. "Scope" is the single most important safety rail in an
// authorized-testing tool: it is what keeps the crawler on the target you are
// permitted to touch and off everyone else's infrastructure.
package crawl

import (
	"fmt"
	"net/url"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// ScopeMode controls how far the crawler may wander from the start URL.
type ScopeMode int

const (
	// ScopeDomain stays on the exact host of the start URL: start at
	// www.example.com and only www.example.com is followed. This is the safe
	// default.
	ScopeDomain ScopeMode = iota
	// ScopeSubdomains additionally follows any subdomain of the start URL's
	// registered domain: from www.example.com it will also follow example.com,
	// blog.example.com, api.example.com, and so on.
	ScopeSubdomains
)

func (m ScopeMode) String() string {
	switch m {
	case ScopeDomain:
		return "domain"
	case ScopeSubdomains:
		return "subdomains"
	default:
		return "unknown"
	}
}

// ParseScopeMode maps a -scope flag value to a ScopeMode. An empty string is
// treated as the default (domain).
func ParseScopeMode(s string) (ScopeMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "domain":
		return ScopeDomain, nil
	case "subdomain", "subdomains":
		return ScopeSubdomains, nil
	default:
		return ScopeDomain, fmt.Errorf("unknown scope %q (want \"domain\" or \"subdomains\")", s)
	}
}

// scope captures the in-scope test for one crawl. It is derived once from the
// start URL and is read-only afterwards, so it is safe to share across workers.
type scope struct {
	mode      ScopeMode
	startHost string // exact host of the start URL, lowercased, no port
	regDomain string // registered domain (eTLD+1) of the start host
}

// newScope derives the in-scope test from the start URL.
func newScope(startURL string, mode ScopeMode) (scope, error) {
	u, err := url.Parse(startURL)
	if err != nil {
		return scope{}, fmt.Errorf("parse start URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return scope{}, fmt.Errorf("start URL must be http or https, got %q", u.Scheme)
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return scope{}, fmt.Errorf("start URL has no host: %q", startURL)
	}
	return scope{
		mode:      mode,
		startHost: host,
		regDomain: registeredDomain(host),
	}, nil
}

// registeredDomain returns the eTLD+1 for a host (shop.example.co.uk ->
// example.co.uk), falling back to the host itself for things the public suffix
// list does not cover, such as "localhost" or a bare IP address. That fallback
// is what lets the crawler work against local test servers.
func registeredDomain(host string) string {
	if d, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return d
	}
	return host
}

// inScope reports whether rawURL may be fetched under this scope.
func (s scope) inScope(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	switch s.mode {
	case ScopeDomain:
		return host == s.startHost
	case ScopeSubdomains:
		return host == s.regDomain || strings.HasSuffix(host, "."+s.regDomain)
	default:
		return false
	}
}

// resolveLink turns a raw href (possibly relative) into an absolute, cleaned
// URL suitable for the frontier, or "" if it is not a followable web link.
// The fragment is dropped so that /p and /p#section are treated as one page.
func resolveLink(base *url.URL, href string) string {
	href = strings.TrimSpace(href)
	if href == "" {
		return ""
	}
	ref, err := url.Parse(href)
	if err != nil {
		return ""
	}
	abs := base.ResolveReference(ref)
	if abs.Scheme != "http" && abs.Scheme != "https" {
		return "" // drop mailto:, javascript:, tel:, data:, ftp:, ...
	}
	abs.Fragment = ""
	abs.RawFragment = ""
	normalizeURL(abs)
	return abs.String()
}

// normalizeURL applies the minimal normalization the crawler relies on for
// de-duplication: an http(s) URL with an empty path is given the path "/", so
// that http://host and http://host/ are recognized as the same resource. The
// HTTP spec treats an absent path as "/", and the two spellings routinely occur
// together (a start URL typed without a trailing slash, and a link to "/"), so
// without this the homepage would be fetched twice.
func normalizeURL(u *url.URL) {
	if u.Path == "" {
		u.Path = "/"
	}
}
