package crawl

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fixtureSite returns an httptest server modelling a small site, plus a
// function that snapshots how many times each path was requested. The link
// graph is:
//
//	/            -> /a, /b, (dup /a), #top, external, mailto, /binary
//	/a           -> /c, /
//	/b           -> /b (self)
//	/c           -> /d
//	/d           -> /e
//	/binary      -> non-HTML body
func fixtureSite(t *testing.T) (*httptest.Server, func() map[string]int) {
	t.Helper()

	var mu sync.Mutex
	hits := map[string]int{}

	page := func(links ...string) string {
		var b strings.Builder
		b.WriteString("<!doctype html><html><head><title>fixture</title></head><body>")
		for _, l := range links {
			fmt.Fprintf(&b, `<a href="%s">link</a>`, l)
		}
		b.WriteString("some words on the page</body></html>")
		return b.String()
	}

	h := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()

		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		switch r.URL.Path {
		case "/":
			io.WriteString(w, page("/a", "/b", "/a", "#top",
				"http://external.invalid/evil", "mailto:x@y.com", "/binary"))
		case "/a":
			io.WriteString(w, page("/c", "/"))
		case "/b":
			io.WriteString(w, page("/b"))
		case "/c":
			io.WriteString(w, page("/d"))
		case "/d":
			io.WriteString(w, page("/e"))
		case "/e":
			io.WriteString(w, page())
		case "/binary":
			w.Header().Set("Content-Type", "application/octet-stream")
			io.WriteString(w, "\x00\x01 not html")
		default:
			http.NotFound(w, r)
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(h))
	snapshot := func() map[string]int {
		mu.Lock()
		defer mu.Unlock()
		out := make(map[string]int, len(hits))
		for k, v := range hits {
			out[k] = v
		}
		return out
	}
	return srv, snapshot
}

func runCrawl(t *testing.T, cfg Config) *Result {
	t.Helper()
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := c.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return res
}

func TestCrawlRespectsDepthScopeAndVisitsOnce(t *testing.T) {
	srv, hits := fixtureSite(t)
	defer srv.Close()

	res := runCrawl(t, Config{StartURL: srv.URL, Depth: 2, Workers: 4, Scope: ScopeDomain})

	// srv.URL has no trailing slash; the crawler normalizes the seed to "/".
	want := []string{srv.URL + "/", srv.URL + "/a", srv.URL + "/b", srv.URL + "/c"}
	sort.Strings(want)
	if got := res.URLs(); !reflect.DeepEqual(got, want) {
		t.Fatalf("crawled URLs = %v, want %v", got, want)
	}

	h := hits()
	for _, p := range []string{"/", "/a", "/b", "/c"} {
		if h[p] != 1 {
			t.Errorf("path %s fetched %d times, want exactly 1", p, h[p])
		}
	}
	// /binary is fetched once then skipped as non-HTML (not in the wordlist set).
	if h["/binary"] != 1 {
		t.Errorf("/binary fetched %d times, want 1", h["/binary"])
	}
	// /d is one hop past the depth limit; /e is further still. Neither is fetched.
	if h["/d"] != 0 || h["/e"] != 0 {
		t.Errorf("depth exceeded: /d=%d /e=%d, want both 0", h["/d"], h["/e"])
	}
}

func TestCrawlDeterministic(t *testing.T) {
	srv, _ := fixtureSite(t)
	defer srv.Close()

	a := runCrawl(t, Config{StartURL: srv.URL, Depth: 3, Workers: 8, Scope: ScopeDomain})
	b := runCrawl(t, Config{StartURL: srv.URL, Depth: 3, Workers: 8, Scope: ScopeDomain})
	if !reflect.DeepEqual(a.URLs(), b.URLs()) {
		t.Errorf("crawl not deterministic:\n run1 = %v\n run2 = %v", a.URLs(), b.URLs())
	}
}

func TestCrawlMaxPages(t *testing.T) {
	srv, hits := fixtureSite(t)
	defer srv.Close()

	res := runCrawl(t, Config{StartURL: srv.URL, Depth: 10, Workers: 4, MaxPages: 2, Scope: ScopeDomain})
	if len(res.Pages) > 2 {
		t.Errorf("MaxPages=2 but collected %d pages", len(res.Pages))
	}
	total := 0
	for _, n := range hits() {
		total += n
	}
	if total > 2 {
		t.Errorf("MaxPages=2 but made %d requests", total)
	}
}

// TestCrawlSitemapSeedsOrphanPages checks that with cfg.Sitemap the crawler
// reaches pages listed in /sitemap.xml and in a robots.txt Sitemap: directive
// that are NOT linked from the seed page, ignores an out-of-scope <loc>, and
// leaves those pages unreached when the option is off (the default).
func TestCrawlSitemapSeedsOrphanPages(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host // httptest.NewServer is plain HTTP
		switch r.URL.Path {
		case "/robots.txt":
			// A Sitemap: directive pointing at a second sitemap document.
			fmt.Fprintf(w, "User-agent: *\nSitemap: %s/sitemap-extra.xml\n", base)
		case "/sitemap.xml":
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprintf(w, `<?xml version="1.0"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <url><loc>%[1]s/orphan-a</loc></url>
  <url><loc>%[1]s/orphan-b</loc></url>
  <url><loc>http://external.invalid/evil</loc></url>
</urlset>`, base)
		case "/sitemap-extra.xml":
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprintf(w, `<?xml version="1.0"?>
<urlset><url><loc>%s/orphan-c</loc></url></urlset>`, base)
		default:
			// The seed page links to nothing; orphans are reachable only via sitemap.
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<html><body>home, no links here</body></html>`)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	has := func(urls []string, suffix string) bool {
		for _, u := range urls {
			if strings.HasSuffix(u, suffix) {
				return true
			}
		}
		return false
	}

	// sitemap on: orphans from both /sitemap.xml and the robots.txt directive are
	// crawled; the out-of-scope loc is ignored.
	on := runCrawl(t, Config{StartURL: srv.URL, Depth: 1, Workers: 4, Scope: ScopeDomain, Sitemap: true})
	for _, suffix := range []string{"/orphan-a", "/orphan-b", "/orphan-c"} {
		if !has(on.URLs(), suffix) {
			t.Errorf("sitemap on: %s should be crawled; got %v", suffix, on.URLs())
		}
	}
	for _, u := range on.URLs() {
		if strings.Contains(u, "external.invalid") {
			t.Errorf("sitemap on: out-of-scope loc was crawled: %q", u)
		}
	}

	// sitemap off (default): only the seed page (and its links, here none) crawl.
	off := runCrawl(t, Config{StartURL: srv.URL, Depth: 1, Workers: 4, Scope: ScopeDomain})
	if has(off.URLs(), "/orphan-a") || has(off.URLs(), "/orphan-c") {
		t.Errorf("sitemap off: orphan pages should not be crawled; got %v", off.URLs())
	}
}

// TestCrawlSitemapDoesNotFetchOutOfScopeDocs locks the scope-escape / SSRF fix:
// a sitemap DOCUMENT (a robots.txt Sitemap: directive, or a sitemap-index
// child) that points off-scope must never be fetched, since such a fetch would
// also carry the target's User-Agent and -H headers off-origin.
func TestCrawlSitemapDoesNotFetchOutOfScopeDocs(t *testing.T) {
	// An "evil" server reached by a DIFFERENT host string than the target
	// (localhost vs the target's 127.0.0.1) stands in for an attacker-controlled
	// sitemap document. A correct crawler never fetches it, so its counter is 0.
	var evilHits int32
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&evilHits, 1)
		w.Header().Set("Content-Type", "application/xml")
		io.WriteString(w, `<?xml version="1.0"?><urlset><url><loc>http://evil.invalid/x</loc></url></urlset>`)
	}))
	defer evil.Close()
	evilDoc := strings.Replace(evil.URL, "127.0.0.1", "localhost", 1) + "/evil.xml"

	h := func(w http.ResponseWriter, r *http.Request) {
		base := "http://" + r.Host
		switch r.URL.Path {
		case "/robots.txt":
			// An off-scope Sitemap: directive (must be ignored) + an in-scope one.
			fmt.Fprintf(w, "User-agent: *\nSitemap: %s\nSitemap: %s/sitemap.xml\n", evilDoc, base)
		case "/sitemap.xml":
			// A sitemap INDEX: an off-scope child (must not be fetched) + in-scope.
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprintf(w, `<?xml version="1.0"?>
<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
  <sitemap><loc>%s</loc></sitemap>
  <sitemap><loc>%s/sitemap-child.xml</loc></sitemap>
</sitemapindex>`, evilDoc, base)
		case "/sitemap-child.xml":
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprintf(w, `<?xml version="1.0"?>
<urlset><url><loc>%s/orphan-ok</loc></url></urlset>`, base)
		default:
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<html><body>home</body></html>`)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	res := runCrawl(t, Config{StartURL: srv.URL, Depth: 1, Workers: 4, Scope: ScopeDomain, Sitemap: true})

	if n := atomic.LoadInt32(&evilHits); n != 0 {
		t.Errorf("out-of-scope sitemap document was fetched %d time(s) (scope escape / SSRF)", n)
	}
	okSeen := false
	for _, u := range res.URLs() {
		if strings.HasSuffix(u, "/orphan-ok") {
			okSeen = true
		}
		if strings.Contains(u, "evil") || strings.Contains(u, "localhost") {
			t.Errorf("out-of-scope URL was crawled: %q", u)
		}
	}
	if !okSeen {
		t.Errorf("in-scope orphan via the sitemap index should still be crawled; got %v", res.URLs())
	}
}

// TestCrawlCancellationReturnsPartial checks that cancelling the context mid
// crawl (what Ctrl-C does) returns promptly with Stopped set and the pages
// already collected, rather than hanging or discarding work.
func TestCrawlCancellationReturnsPartial(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			var b strings.Builder
			for i := 0; i < 50; i++ {
				fmt.Fprintf(&b, `<a href="/p%d">x</a>`, i)
			}
			io.WriteString(w, "<html><body>"+b.String()+"</body></html>")
			return
		}
		// Child pages block until their request is cancelled, so the crawl is
		// guaranteed to still be in flight when the test cancels it.
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
		io.WriteString(w, "<html><body>late</body></html>")
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	c, err := New(Config{StartURL: srv.URL, Depth: 2, Workers: 5, Scope: ScopeDomain})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	done := make(chan *Result, 1)
	go func() {
		r, _ := c.Run(ctx)
		done <- r
	}()

	select {
	case res := <-done:
		if !res.Stopped {
			t.Error("Result.Stopped = false, want true after cancellation")
		}
		if len(res.Pages) >= 51 {
			t.Errorf("expected a partial result, got %d pages", len(res.Pages))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return within 5s of cancellation")
	}
}

// TestCrawlRespectsRobotsWhenEnabled checks that RespectRobots gates fetches on
// the host's robots.txt: a Disallowed path is never requested with it on, and
// is crawled normally with it off (the default).
func TestCrawlRespectsRobotsWhenEnabled(t *testing.T) {
	var mu sync.Mutex
	hits := map[string]int{}
	h := func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits[r.URL.Path]++
		mu.Unlock()
		if r.URL.Path == "/robots.txt" {
			io.WriteString(w, "User-agent: *\nDisallow: /private/\n")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			io.WriteString(w, `<html><body>`+
				`<a href="/public">pub</a><a href="/private/x">priv</a>`+
				`</body></html>`)
			return
		}
		io.WriteString(w, `<html><body>page</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	has := func(urls []string, suffix string) bool {
		for _, u := range urls {
			if strings.HasSuffix(u, suffix) {
				return true
			}
		}
		return false
	}

	// robots on: /private/x is gated out, /public is still crawled.
	on := runCrawl(t, Config{StartURL: srv.URL, Depth: 2, Workers: 4, Scope: ScopeDomain, RespectRobots: true})
	for _, u := range on.URLs() {
		if strings.Contains(u, "/private/") {
			t.Errorf("robots on: crawled a disallowed URL %q", u)
		}
	}
	if !has(on.URLs(), "/public") {
		t.Errorf("robots on: /public should still be crawled; got %v", on.URLs())
	}

	// robots off (the default): /private/x is crawled like any other link.
	off := runCrawl(t, Config{StartURL: srv.URL, Depth: 2, Workers: 4, Scope: ScopeDomain})
	if !has(off.URLs(), "/private/x") {
		t.Errorf("robots off: /private/x should be crawled; got %v", off.URLs())
	}

	// robots.txt was consulted, but is never itself counted as a crawled page.
	mu.Lock()
	defer mu.Unlock()
	if hits["/robots.txt"] == 0 {
		t.Error("robots on: expected robots.txt to be fetched")
	}
}

// TestCrawlRobotsGatesRedirectTarget checks that an allowed URL which redirects
// to a Disallowed same-host path is not harvested: the client follows the
// in-scope redirect, but the post-redirect robots check skips the response.
func TestCrawlRobotsGatesRedirectTarget(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			io.WriteString(w, "User-agent: *\nDisallow: /private\n")
		case "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<html><body><a href="/go">g</a></body></html>`)
		case "/go":
			http.Redirect(w, r, "/private", http.StatusFound)
		case "/private":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<html><body>secretword</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	res := runCrawl(t, Config{StartURL: srv.URL, Depth: 2, Workers: 4, Scope: ScopeDomain, RespectRobots: true})
	for _, p := range res.Pages {
		if strings.Contains(p.Text, "secretword") {
			t.Errorf("robots on: harvested a disallowed redirect target (page %q)", p.URL)
		}
	}
}

func TestCheckRedirectStripsCredentialsOnSchemeDowngrade(t *testing.T) {
	c, err := New(Config{
		StartURL: "https://example.com",
		Headers: http.Header{
			"Cookie":        []string{"session=secret"},
			"Authorization": []string{"Bearer tok"},
			"X-Api-Key":     []string{"k"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Same host, https -> http. Go's client strips Cookie/Authorization only on a
	// host change, not a same-host scheme downgrade, so checkRedirect must — and it
	// strips the operator's custom headers (X-Api-Key) too, since -H is where
	// secrets live.
	req, _ := http.NewRequest(http.MethodGet, "http://example.com/next", nil)
	req.Header.Set("Cookie", "session=secret")
	req.Header.Set("Authorization", "Bearer tok")
	req.Header.Set("X-Api-Key", "k")
	req.Header.Set("User-Agent", "kyoshin/test")
	prev, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)

	if err := c.checkRedirect(req, []*http.Request{prev}); err != nil {
		t.Fatalf("in-scope downgrade should be followed with headers stripped, got: %v", err)
	}
	for _, h := range []string{"Cookie", "Authorization", "X-Api-Key"} {
		if got := req.Header.Get(h); got != "" {
			t.Errorf("%s must be stripped on https->http downgrade, still present: %q", h, got)
		}
	}
	if req.Header.Get("User-Agent") == "" {
		t.Errorf("User-Agent is not a credential and must survive the downgrade")
	}
}

func TestCheckRedirectKeepsHeadersSameScheme(t *testing.T) {
	c, err := New(Config{
		StartURL: "https://example.com",
		Headers:  http.Header{"Cookie": []string{"session=secret"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// https -> https, same host: no downgrade, so credentials are preserved.
	req, _ := http.NewRequest(http.MethodGet, "https://example.com/next", nil)
	req.Header.Set("Cookie", "session=secret")
	prev, _ := http.NewRequest(http.MethodGet, "https://example.com/", nil)
	if err := c.checkRedirect(req, []*http.Request{prev}); err != nil {
		t.Fatal(err)
	}
	if req.Header.Get("Cookie") == "" {
		t.Errorf("same-scheme in-scope redirect must keep the Cookie header")
	}
}

func TestIsBlockedIP(t *testing.T) {
	blocked := []string{
		"127.0.0.1", "::1", // loopback
		"10.1.2.3", "192.168.0.1", "172.16.5.5", // RFC1918
		"fc00::1",         // ULA
		"169.254.169.254", // link-local (cloud metadata)
		"fe80::1",         // link-local v6
		"0.0.0.0", "::",   // unspecified
		"224.0.0.1", // multicast
	}
	for _, s := range blocked {
		if ip := net.ParseIP(s); ip == nil || !isBlockedIP(ip) {
			t.Errorf("isBlockedIP(%q) should be true", s)
		}
	}
	public := []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "2606:2800:220:1::1"}
	for _, s := range public {
		if ip := net.ParseIP(s); ip == nil || isBlockedIP(ip) {
			t.Errorf("isBlockedIP(%q) should be false (public)", s)
		}
	}
}

func TestIsBlockedIPExtraRanges(t *testing.T) {
	// Non-public ranges Go's stdlib predicates do NOT flag (the A2 review gap).
	blocked := []string{
		"100.64.0.1", "100.127.255.254", // CGNAT (RFC 6598)
		"192.0.0.1",                    // IETF protocol assignments
		"192.0.2.5",                    // TEST-NET-1
		"198.18.0.1", "198.19.255.254", // benchmarking
		"198.51.100.5",                 // TEST-NET-2
		"203.0.113.5",                  // TEST-NET-3
		"240.0.0.1", "255.255.255.255", // Class E / limited broadcast
		"2001:db8::1", // IPv6 documentation
	}
	for _, s := range blocked {
		if ip := net.ParseIP(s); ip == nil || !isBlockedIP(ip) {
			t.Errorf("isBlockedIP(%s) = false, want true (non-public)", s)
		}
	}
	public := []string{
		"93.184.216.34",      // example.com
		"8.8.8.8",            // public resolver
		"100.128.0.1",        // just above CGNAT 100.64/10
		"199.16.0.1",         // just above the benchmarking block
		"2606:2800:220:1::1", // public IPv6
	}
	for _, s := range public {
		if ip := net.ParseIP(s); ip == nil || isBlockedIP(ip) {
			t.Errorf("isBlockedIP(%s) = true, want false (public)", s)
		}
	}
}

func TestStartIsLocal(t *testing.T) {
	local := []string{"localhost", "app.localhost", "127.0.0.1", "10.0.0.5", "::1", "fc00::9"}
	for _, h := range local {
		if !startIsLocal(h) {
			t.Errorf("startIsLocal(%q) should be true (lab target)", h)
		}
	}
	remote := []string{"example.com", "sub.example.org", "1.1.1.1", "8.8.8.8"}
	for _, h := range remote {
		if startIsLocal(h) {
			t.Errorf("startIsLocal(%q) should be false (public)", h)
		}
	}
}

func TestNewInstallsSSRFGuardForPublicTargetOnly(t *testing.T) {
	cases := []struct {
		name  string
		cfg   Config
		guard bool
	}{
		{"public hostname", Config{StartURL: "http://example.com"}, true},
		{"localhost target", Config{StartURL: "http://127.0.0.1:8080"}, false},
		{"allow-private override", Config{StartURL: "http://example.com", AllowPrivate: true}, false},
		{"explicit proxy", Config{StartURL: "http://example.com", Proxy: "http://127.0.0.1:8080"}, false},
	}
	for _, c := range cases {
		cr, err := New(c.cfg)
		if err != nil {
			t.Fatalf("%s: New: %v", c.name, err)
		}
		tr := cr.client.Transport.(*http.Transport)
		if got := tr.DialContext != nil; got != c.guard {
			t.Errorf("%s: guard installed = %v, want %v", c.name, got, c.guard)
		}
	}
}

func TestDialGuardBlocksPrivateAddresses(t *testing.T) {
	cr, err := New(Config{StartURL: "http://example.com"}) // public target => guard on
	if err != nil {
		t.Fatal(err)
	}
	dial := cr.client.Transport.(*http.Transport).DialContext
	if dial == nil {
		t.Fatal("expected the SSRF guard to be installed for a public target")
	}
	// A literal loopback IP and a hostname that resolves to loopback must both be
	// refused before any connection is attempted.
	for _, addr := range []string{"127.0.0.1:80", "localhost:80"} {
		_, err := dial(context.Background(), "tcp", addr)
		if err == nil || !strings.Contains(err.Error(), "refusing to connect") {
			t.Errorf("dial(%q) = %v, want a refusal error", addr, err)
		}
	}
}

func TestFetchDecodesNonUTF8Charset(t *testing.T) {
	// A Latin-1 page: "é" is the single byte 0xE9. x/net/html assumes UTF-8, so
	// without charset decoding that byte becomes the replacement rune U+FFFD.
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=iso-8859-1")
		_, _ = io.WriteString(w, "<html><body>caf\xe9 r\xe9sum\xe9</body></html>")
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	res := runCrawl(t, Config{StartURL: srv.URL, Depth: 0, Workers: 1, Scope: ScopeDomain})
	if len(res.Pages) != 1 {
		t.Fatalf("want 1 page, got %d", len(res.Pages))
	}
	text := res.Pages[0].Text
	for _, want := range []string{"café", "résumé"} {
		if !strings.Contains(text, want) {
			t.Errorf("decoded text should contain %q; got %q", want, text)
		}
	}
	if strings.ContainsRune(text, '�') {
		t.Errorf("text has the replacement rune — charset was not decoded: %q", text)
	}
}

func TestToUTF8(t *testing.T) {
	cases := []struct {
		name string
		body []byte
		ct   string
		want string
	}{
		{"utf8 passthrough", []byte("café"), "text/html; charset=utf-8", "café"},
		{"no charset is utf8", []byte("plain"), "text/html", "plain"},
		{"latin1", []byte("caf\xe9"), "text/html; charset=iso-8859-1", "café"},
		{"windows-1252 euro", []byte("\x80 ok"), "text/html; charset=windows-1252", "€ ok"},
		{"utf16le bom", []byte{0xFF, 0xFE, 'h', 0, 'i', 0}, "", "hi"},
		{"utf16be bom", []byte{0xFE, 0xFF, 0, 'h', 0, 'i'}, "", "hi"},
		{"utf8 bom stripped", append([]byte{0xEF, 0xBB, 0xBF}, "hi"...), "", "hi"},
		{"unknown passthrough", []byte("rawbytes"), "text/html; charset=shift_jis", "rawbytes"},
	}
	for _, c := range cases {
		if got := string(toUTF8(c.body, c.ct)); got != c.want {
			t.Errorf("%s: toUTF8 = %q, want %q", c.name, got, c.want)
		}
	}
}
