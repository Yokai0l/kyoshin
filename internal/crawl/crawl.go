// Package crawl is kyoshin's core: a small, dependency-light web crawler built
// directly on the Go standard library (plus golang.org/x/net for HTML parsing
// and public-suffix lookups). It fetches pages starting from a seed URL, stays
// inside a configured scope and link depth, visits each URL at most once, and
// hands back the visible text and in-scope links of every HTML page it sees.
//
// Concurrency model (see DECISIONS.md): a single coordinator goroutine owns the
// visited set and the frontier queue. Worker goroutines are pure functions of
// their input — each fetches and parses one URL and sends the result back — so
// no mutable state is ever shared between goroutines and the crawler is
// race-free by construction rather than by locking.
package crawl

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Yokai0l/kyoshin/internal/robots"
)

// maxBodyBytes caps how much of any single response we read into the parser. It
// stops a hostile or broken endpoint from exhausting our memory and is far
// larger than any real HTML page.
const maxBodyBytes = 10 << 20 // 10 MiB

// maxRobotsBytes caps how much of a robots.txt we read. RFC 9309 requires
// crawlers to parse at least 500 KiB, which this comfortably covers.
const maxRobotsBytes = 512 << 10

// Config is the full set of knobs for one crawl. cmd/kyoshin fills it from CLI
// flags; New applies sane floors so that even a nearly-empty Config runs.
type Config struct {
	StartURL  string
	Depth     int           // max link hops from the start URL (0 = start page only)
	MaxPages  int           // max pages to fetch (0 = unlimited)
	Workers   int           // number of concurrent fetchers
	Delay     time.Duration // politeness delay between requests, per worker
	Timeout   time.Duration // per-request timeout
	UserAgent string        // User-Agent header
	Scope     ScopeMode
	Headers   http.Header // extra request headers
	Proxy     string      // optional outbound HTTP(S) proxy URL
	Insecure  bool        // skip TLS certificate verification (off by default)

	// AllowPrivate permits connecting to private/loopback/link-local IPs when the
	// start target is a public hostname. Off by default: a public host that
	// resolves (or is rebound mid-crawl) to an internal address is treated as an
	// SSRF attempt and refused. Automatically implied when the start target is
	// itself localhost or a private/loopback IP literal, so local lab testing is
	// unaffected. See New.
	AllowPrivate bool

	// RespectRobots, when set, makes the crawler honour each host's robots.txt
	// before fetching a URL. It is off by default: robots.txt is advisory, not
	// an access control, and authorized testing often needs the disallowed
	// paths. See internal/robots.
	RespectRobots bool

	// Sitemap, when set, seeds the crawl from the start host's sitemap(s) — the
	// conventional /sitemap.xml and any Sitemap: directives in robots.txt — so
	// orphan and deep pages not linked from the seed page are reached. Off by
	// default: it makes extra requests and can widen a crawl. See sitemap.go.
	Sitemap bool

	// Logf, if non-nil, receives one-line progress/diagnostic messages such as
	// fetch errors. It lets cmd print to stderr while keeping the crawler silent
	// in tests.
	Logf func(format string, args ...any)
}

// Page is one fetched, parsed HTML page.
type Page struct {
	URL     string   // the URL we requested
	Depth   int      // link hops from the start URL
	Text    string   // visible text, with script/style/etc. removed
	Signal  string   // signal text: title, meta description/keywords/author, headings, image alt, HTML comments, inline script/JSON string literals
	Links   []string // absolute, in-scope-agnostic links found on the page
	Mailtos []string // raw mailto: hrefs found on the page (for email extraction)
	Authors []string // <meta name="author"> values (person names, for username routing)
}

// Result is everything one crawl collected.
type Result struct {
	Pages   []Page
	Stopped bool // true if the crawl was cut short by context cancellation
}

// URLs returns the sorted, de-duplicated list of page URLs that were crawled.
// Sorting makes the output deterministic regardless of worker scheduling.
func (r *Result) URLs() []string {
	out := make([]string, 0, len(r.Pages))
	for _, p := range r.Pages {
		out = append(out, p.URL)
	}
	sort.Strings(out)
	return out
}

// Crawler holds the immutable, concurrency-safe state shared by all workers:
// the HTTP client, the resolved scope, and the config.
type Crawler struct {
	cfg    Config
	scope  scope
	start  string // normalized seed URL (empty path -> "/")
	client *http.Client
	robots *robots.Cache // non-nil only when cfg.RespectRobots is set
}

// New validates cfg, resolves the crawl scope from the start URL, and builds the
// shared HTTP client. It returns an error only for conditions that make the
// crawl impossible to start (bad start URL, bad proxy URL).
func New(cfg Config) (*Crawler, error) {
	// Floors: the crawler must behave even if handed a bare Config (e.g. tests).
	if cfg.Workers < 1 {
		cfg.Workers = 1
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 10 * time.Second
	}
	if cfg.Depth < 0 {
		cfg.Depth = 0
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = "kyoshin"
	}

	sc, err := newScope(cfg.StartURL, cfg.Scope)
	if err != nil {
		return nil, err
	}
	su, err := url.Parse(cfg.StartURL)
	if err != nil {
		return nil, fmt.Errorf("parse start URL: %w", err)
	}
	normalizeURL(su)
	start := su.String()

	tr := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   cfg.Workers,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	if cfg.Proxy != "" {
		pu, perr := url.Parse(cfg.Proxy)
		if perr != nil {
			return nil, fmt.Errorf("invalid proxy URL %q: %w", cfg.Proxy, perr)
		}
		tr.Proxy = http.ProxyURL(pu)
	}
	if cfg.Insecure {
		// Explicitly opt-in via -insecure, off by default. Users testing hosts
		// with self-signed certs need this; nobody else should.
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // gated behind -insecure; see DECISIONS.md
	}

	// SSRF guard: unless the operator is explicitly testing a local/IP target or
	// passes -allow-private, refuse to connect to non-public addresses. This stops
	// a public hostname that resolves — or is rebound mid-crawl — to a private,
	// loopback, or link-local IP (e.g. cloud metadata at 169.254.169.254) from
	// pulling the operator's -H credentials onto an internal service. A configured
	// proxy is the operator's chosen egress, so the guard steps aside for it.
	guardActive := !cfg.AllowPrivate && cfg.Proxy == "" && !startIsLocal(su.Hostname())
	if guardActive {
		d := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			// Dial the first PUBLIC address, skipping any non-public one rather than
			// refusing the whole host: a legitimate public host may also advertise a
			// private A record (split-horizon DNS). Dialing the exact IP we vetted
			// means a rebind between the check and the dial cannot slip a private
			// address past the guard. If no resolved address is public, refuse.
			for _, ip := range ips {
				if !isBlockedIP(ip.IP) {
					return d.DialContext(ctx, network, net.JoinHostPort(ip.IP.String(), port))
				}
			}
			return nil, fmt.Errorf("refusing to connect to %q: no public address among its resolved IPs (use -allow-private to override)", host)
		}
		// An ambient HTTP(S)_PROXY would otherwise route every dial through the
		// proxy, bypassing this guard entirely. The operator did not ask for a proxy
		// (no -proxy), so disable ambient proxying while the guard is active.
		tr.Proxy = nil
	}

	c := &Crawler{cfg: cfg, scope: sc, start: start}
	c.client = &http.Client{
		Timeout:       cfg.Timeout,
		Transport:     tr,
		CheckRedirect: c.checkRedirect,
	}
	if guardActive && httpProxyEnvConfigured() {
		c.logf("ignoring HTTP(S)_PROXY from the environment while the SSRF guard is active; pass -proxy to route through a proxy explicitly")
	}
	if cfg.RespectRobots {
		c.robots = robots.NewCache(cfg.UserAgent, c.robotsFetcher, c.logf)
	}
	return c, nil
}

// checkRedirect follows redirects only while they stay in scope. An
// out-of-scope redirect (say, a login wall on another domain) is not followed:
// we keep the 3xx response, which fetch then treats as non-HTML, so the crawler
// can never be bounced off target.
//
// It also defends against a scheme downgrade: Go's http.Client strips sensitive
// headers (Cookie, Authorization) only when the redirect changes host, NOT when
// it merely downgrades https->http on the same host — so the operator's -H
// credentials would otherwise be re-sent in cleartext. On any https->http hop we
// strip the operator-supplied headers and the standard credential headers before
// the request goes out.
func (c *Crawler) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	if prev := via[len(via)-1]; prev.URL.Scheme == "https" && req.URL.Scheme == "http" {
		for name := range c.cfg.Headers {
			req.Header.Del(name)
		}
		for _, h := range []string{"Authorization", "Cookie", "Cookie2", "Www-Authenticate", "Proxy-Authorization"} {
			req.Header.Del(h)
		}
		c.logf("redirect downgrades to http at %s: stripped request headers so credentials are not sent in cleartext", req.URL.String())
	}
	if !c.scope.inScope(req.URL.String()) {
		return http.ErrUseLastResponse
	}
	return nil
}

func (c *Crawler) logf(format string, args ...any) {
	if c.cfg.Logf != nil {
		c.cfg.Logf(format, args...)
	}
}

// item is one unit of work on the frontier: a URL and its depth from the seed.
type item struct {
	url   string
	depth int
}

// fetched is a worker's report back to the coordinator.
type fetched struct {
	page Page
	err  error
}

// Run performs the crawl, returning when the frontier is exhausted, the page
// budget is reached, or ctx is cancelled (e.g. Ctrl-C). On cancellation it
// returns the pages gathered so far with Result.Stopped set — it never discards
// work. The only error it returns is a context error surfaced for the caller's
// information; partial results still come back.
func (c *Crawler) Run(ctx context.Context) (*Result, error) {
	work := make(chan item)
	results := make(chan fetched)

	// Workers: pure fetch + parse. They own no shared mutable state.
	var wg sync.WaitGroup
	for i := 0; i < c.cfg.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for it := range work {
				page, err := c.fetch(ctx, it)
				results <- fetched{page: page, err: err}
				if c.cfg.Delay > 0 {
					select {
					case <-time.After(c.cfg.Delay):
					case <-ctx.Done():
					}
				}
			}
		}()
	}

	result := &Result{}
	visited := map[string]bool{}
	var frontier []item

	// Seed. Mark visited on enqueue so a URL can never be queued twice.
	visited[c.start] = true
	frontier = append(frontier, item{url: c.start, depth: 0})

	// Optional extra seeds from the host's sitemap(s). These enter at depth 0,
	// so their own links are followed up to cfg.Depth like the start page's.
	if c.cfg.Sitemap {
		added := 0
		for _, u := range c.sitemapSeeds(ctx) {
			if visited[u] {
				continue
			}
			visited[u] = true
			frontier = append(frontier, item{url: u, depth: 0})
			added++
		}
		if added > 0 {
			c.logf("sitemap: seeded %d extra URL(s)", added)
		}
	}

	dispatched := 0
	inFlight := 0
	stopped := false
	doneCh := ctx.Done()

	budgetLeft := func() bool { return c.cfg.MaxPages == 0 || dispatched < c.cfg.MaxPages }

	for {
		// Cancellation: stop dispatching new work; keep draining what is in
		// flight so nothing is left half-finished.
		if ctx.Err() != nil && !stopped {
			stopped = true
			result.Stopped = true
			doneCh = nil
		}
		if inFlight == 0 && (stopped || len(frontier) == 0 || !budgetLeft()) {
			break
		}

		// Offer the head of the frontier to the workers only if we are allowed
		// to dispatch; otherwise a nil channel disables that select case.
		var dispatchCh chan item
		var next item
		if !stopped && len(frontier) > 0 && budgetLeft() {
			next = frontier[0]
			dispatchCh = work
		}

		select {
		case dispatchCh <- next:
			frontier = frontier[1:]
			dispatched++
			inFlight++

		case res := <-results:
			inFlight--
			if res.err != nil {
				c.logf("skip %s: %v", res.page.URL, res.err)
				continue
			}
			result.Pages = append(result.Pages, res.page)
			nextDepth := res.page.Depth + 1
			if nextDepth > c.cfg.Depth {
				continue
			}
			for _, link := range res.page.Links {
				if visited[link] || !c.scope.inScope(link) {
					continue
				}
				// Honour the page budget when enqueuing too, so the frontier
				// cannot grow without bound on a large site.
				if c.cfg.MaxPages != 0 && dispatched+len(frontier) >= c.cfg.MaxPages {
					break
				}
				visited[link] = true
				frontier = append(frontier, item{url: link, depth: nextDepth})
			}

		case <-doneCh:
			stopped = true
			result.Stopped = true
			doneCh = nil // disable this case; from here we only drain in-flight work
		}
	}

	close(work)
	wg.Wait()

	if result.Stopped {
		return result, ctx.Err()
	}
	return result, nil
}

// fetch retrieves and parses one URL. Any non-success (transport error, non-200
// status, non-HTML body, parse error) comes back as err with an
// otherwise-empty Page; the coordinator logs and skips those.
func (c *Crawler) fetch(ctx context.Context, it item) (Page, error) {
	p := Page{URL: it.url, Depth: it.depth}

	// With -robots enabled, consult the host's robots.txt before fetching. A
	// disallowed URL comes back as errRobotsDisallowed, which the coordinator
	// logs and skips like any other unfetchable URL.
	if c.robots != nil {
		u, uerr := url.Parse(it.url)
		if uerr != nil {
			return p, uerr
		}
		if !c.robots.Allowed(ctx, u) {
			return p, errRobotsDisallowed
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, it.url, nil)
	if err != nil {
		return p, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	for k, vs := range c.cfg.Headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return p, err
	}
	defer func() { _ = resp.Body.Close() }()

	// Re-check robots.txt against the final URL. The client follows in-scope
	// redirects without re-consulting robots, so an allowed URL could otherwise
	// land on a disallowed path; we skip such a response rather than harvest it.
	// With no redirect this is a cached no-op — the URL was already allowed above.
	if c.robots != nil && !c.robots.Allowed(ctx, resp.Request.URL) {
		return p, errRobotsDisallowed
	}

	if resp.StatusCode != http.StatusOK {
		return p, fmt.Errorf("status %s", resp.Status)
	}
	mediaType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if mediaType != "text/html" && mediaType != "application/xhtml+xml" {
		return p, fmt.Errorf("non-HTML content type %q", mediaType)
	}

	// Resolve links against the final URL, after any in-scope redirects.
	base := resp.Request.URL
	// Decode the body to UTF-8 before parsing: x/net/html assumes UTF-8, so a page
	// in ISO-8859-1/Windows-1252/UTF-16 would otherwise have its non-ASCII
	// vocabulary mangled. toUTF8 is a stdlib-only decoder driven by the
	// Content-Type charset or a BOM (no golang.org/x/text dependency); an
	// unrecognised legacy charset is passed through unchanged. See decode.go.
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return p, fmt.Errorf("read %s: %w", it.url, err)
	}
	text, signal, links, mailtos, authors, err := extractPage(base, bytes.NewReader(toUTF8(raw, resp.Header.Get("Content-Type"))))
	if err != nil {
		return p, fmt.Errorf("parse %s: %w", it.url, err)
	}
	p.Text = text
	p.Signal = signal
	p.Links = links
	p.Mailtos = mailtos
	p.Authors = authors
	return p, nil
}

// errRobotsDisallowed marks a URL skipped because the host's robots.txt
// disallows it (only possible when cfg.RespectRobots is set).
var errRobotsDisallowed = errors.New("disallowed by robots.txt")

// robotsFetcher fetches a robots.txt with the crawl's own HTTP client, so the
// request carries the same User-Agent, timeout, proxy and TLS settings as every
// page fetch. It backs the robots.Cache built in New.
func (c *Crawler) robotsFetcher(ctx context.Context, robotsURL string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, robotsURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	for k, vs := range c.cfg.Headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxRobotsBytes))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

// startIsLocal reports whether the start target is itself a local/lab address —
// "localhost", a *.localhost name, or a private/loopback/link-local IP literal.
// In that case the SSRF dial guard is pointless and would only break legitimate
// local testing, so New leaves it off.
func startIsLocal(host string) bool {
	h := strings.ToLower(host)
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return isBlockedIP(ip)
	}
	return false
}

// extraBlockedCIDRs are non-public ranges that Go's IP-category predicates do
// NOT flag. CGNAT space (100.64.0.0/10) in particular is routed internally by
// cloud providers (AWS EKS, GCP), so an SSRF pivot can hide there; the rest are
// IETF-reserved, benchmarking, documentation, or Class E ranges that no public
// service should answer on. Parsed once at package init.
var extraBlockedCIDRs = parseCIDRs(
	"100.64.0.0/10",   // RFC 6598 carrier-grade NAT
	"192.0.0.0/24",    // RFC 6890 IETF protocol assignments
	"192.0.2.0/24",    // RFC 5737 TEST-NET-1 (documentation)
	"198.18.0.0/15",   // RFC 2544 benchmarking
	"198.51.100.0/24", // RFC 5737 TEST-NET-2
	"203.0.113.0/24",  // RFC 5737 TEST-NET-3
	"240.0.0.0/4",     // RFC 1112 reserved / Class E (incl. 255.255.255.255 broadcast)
	"2001:db8::/32",   // RFC 3849 IPv6 documentation
)

func parseCIDRs(cidrs ...string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(cidrs))
	for _, c := range cidrs {
		if _, n, err := net.ParseCIDR(c); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// isBlockedIP reports whether ip is a non-public address the crawler must not
// connect to while the SSRF guard is active: loopback, RFC1918/ULA private,
// link-local (which includes the cloud metadata endpoint 169.254.169.254),
// multicast, the unspecified address, or one of the extra reserved ranges in
// extraBlockedCIDRs (CGNAT, benchmarking, documentation, Class E) that the
// stdlib predicates miss.
func isBlockedIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, n := range extraBlockedCIDRs {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// httpProxyEnvConfigured reports whether an ambient HTTP(S)_PROXY / ALL_PROXY
// environment variable is set, in any case. Used only to warn that the SSRF
// guard disables ambient proxying.
func httpProxyEnvConfigured() bool {
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy"} {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return false
}
