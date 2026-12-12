package robots

import (
	"context"
	"net/url"
	"sync"
)

// Fetcher retrieves a robots.txt, returning the response body, the HTTP status
// code, and any transport error. kyoshin's crawler supplies one backed by its
// own HTTP client, so robots.txt fetches share the crawl's User-Agent, timeout,
// proxy and TLS settings.
type Fetcher func(ctx context.Context, robotsURL string) (body []byte, status int, err error)

// Cache fetches and remembers each host's robots.txt rules, so a host is
// fetched at most once no matter how many workers reach it at the same time. It
// is safe for concurrent use.
type Cache struct {
	userAgent string
	fetch     Fetcher
	logf      func(format string, args ...any)

	mu    sync.Mutex
	hosts map[string]*hostEntry
}

// hostEntry is one host's cached result. ready is closed once the fetch
// finishes; concurrent callers for the same host wait on it instead of issuing
// a second request. rules is nil when every path is allowed (no robots.txt, a
// 4xx/5xx response, or a fetch error).
type hostEntry struct {
	ready chan struct{}
	rules *Rules
}

// NewCache returns a Cache that selects rules for userAgent and fetches with
// fetch. logf, if non-nil, receives one-line diagnostics such as a robots.txt
// that could not be fetched; pass nil to stay silent.
func NewCache(userAgent string, fetch Fetcher, logf func(format string, args ...any)) *Cache {
	return &Cache{
		userAgent: userAgent,
		fetch:     fetch,
		logf:      logf,
		hosts:     map[string]*hostEntry{},
	}
}

// Allowed reports whether u may be fetched under its host's robots.txt. The
// first call for a host fetches and parses that host's robots.txt; later calls
// reuse the cached result. On any fetch failure it fails open (returns true):
// kyoshin runs against targets you are authorized to test, so a missing or
// broken robots.txt must never silently halt the crawl.
func (c *Cache) Allowed(ctx context.Context, u *url.URL) bool {
	key := u.Scheme + "://" + u.Host // Host carries the port, so :8080 is its own key

	c.mu.Lock()
	e, ok := c.hosts[key]
	if !ok {
		e = &hostEntry{ready: make(chan struct{})}
		c.hosts[key] = e
		c.mu.Unlock()
		c.load(ctx, u.Scheme, u.Host, e)
	} else {
		c.mu.Unlock()
		select {
		case <-e.ready:
		case <-ctx.Done():
			return true // shutting down: don't make a drain wait on a robots fetch
		}
	}

	return e.rules.Allowed(pathForMatch(u))
}

// load fetches and parses one host's robots.txt, stores the result on e, and
// always closes e.ready — even on error — so waiters never hang.
func (c *Cache) load(ctx context.Context, scheme, host string, e *hostEntry) {
	defer close(e.ready)

	robotsURL := scheme + "://" + host + "/robots.txt"
	body, status, err := c.fetch(ctx, robotsURL)
	switch {
	case err != nil:
		c.log("robots: %s: %v (fetching all paths)", robotsURL, err)
	case status == 200:
		e.rules = ParseRules(body, c.userAgent)
	case status >= 400 && status < 500:
		// No robots.txt, or it is itself access-restricted: the protocol says
		// crawl freely.
	case status >= 500:
		// RFC 9309 says to treat a persistent 5xx as "disallow all". kyoshin
		// deliberately does the opposite and fetches all: against an authorized
		// target, silently crawling nothing is the worse surprise, and the
		// warning keeps the choice visible. See DECISIONS.md.
		c.log("robots: %s: server error %d (fetching all paths)", robotsURL, status)
	default:
		c.log("robots: %s: unexpected status %d (fetching all paths)", robotsURL, status)
	}
}

func (c *Cache) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
	}
}

// pathForMatch builds the string robots.txt rules match against: the escaped
// path, with an empty path defaulting to "/", plus the raw query if present.
// The query matters because rules like "Disallow: /*?replytocom=" target it.
func pathForMatch(u *url.URL) string {
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p
}
