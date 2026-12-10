// sitemap.go discovers extra seed URLs from the start host's sitemap(s), so the
// crawl can reach pages that are not linked from the seed page — orphan and
// deep pages, which often hold the richest org-specific vocabulary. It is
// opt-in via cfg.Sitemap (the -sitemap flag): like -robots it makes extra
// requests the user may not want, and it can widen a crawl considerably.
package crawl

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	// maxSitemapBytes caps a single sitemap document read.
	maxSitemapBytes = 10 << 20 // 10 MiB
	// maxSitemapURLs caps the page URLs seeded from sitemaps, so a site with a
	// huge sitemap cannot blow up the frontier.
	maxSitemapURLs = 5000
	// maxSitemapIndexFetches caps how many child sitemaps a <sitemapindex> pulls,
	// bounding the request fan-out of this one feature.
	maxSitemapIndexFetches = 50
	// maxSitemapDocs caps the TOTAL sitemap documents fetched in one crawl —
	// robots.txt Sitemap: directives, the conventional /sitemap.xml and
	// sitemap-index children combined. Without it a robots.txt listing tens of
	// thousands of Sitemap: lines (robots.txt is capped at maxRobotsBytes, not by
	// line count) would turn into that many HTTP requests, none counted against
	// maxSitemapIndexFetches (which bounds index children only).
	maxSitemapDocs = 100
)

// sitemapSeeds returns in-scope page URLs discovered from the start host's
// sitemaps: the Sitemap: directives in robots.txt plus the conventional
// /sitemap.xml. Results are normalized, de-duplicated, scope-checked and capped.
// All network and parse errors are swallowed (logged by the caller's absence of
// a result): a missing or malformed sitemap is normal, never fatal to a crawl.
func (c *Crawler) sitemapSeeds(ctx context.Context) []string {
	start, err := url.Parse(c.start)
	if err != nil {
		return nil
	}

	seen := make(map[string]struct{})
	var out []string
	addPage := func(loc string) {
		if len(out) >= maxSitemapURLs {
			return
		}
		abs := resolveLink(start, loc)
		if abs == "" || !c.scope.inScope(abs) {
			return
		}
		if _, dup := seen[abs]; dup {
			return
		}
		seen[abs] = struct{}{}
		out = append(out, abs)
	}

	// The sitemap documents to read: robots.txt Sitemap: lines first, then the
	// conventional /sitemap.xml at the start origin.
	docs := c.robotsSitemapDirectives(ctx, start)
	conventional := *start
	conventional.Path = "/sitemap.xml"
	conventional.RawQuery = ""
	docs = append(docs, conventional.String())

	indexFetches, docFetches := 0, 0
	readDoc := func(docURL string) {
		docBase, err := url.Parse(docURL)
		if err != nil {
			return
		}
		docFetches++
		body, ok := c.getBytes(ctx, docURL, maxSitemapBytes)
		if !ok {
			return
		}
		locs, isIndex := parseSitemapLocs(bytes.NewReader(maybeGunzip(body)))
		if !isIndex {
			for _, loc := range locs {
				addPage(loc)
			}
			return
		}
		// A sitemap index points at child sitemaps; fetch them one level deep.
		// Each child URL is resolved against this document and scope-checked
		// BEFORE it is fetched: a hostile index must not make the crawler GET an
		// off-scope host (an SSRF that would also leak the target's configured
		// headers off-origin).
		for _, sub := range locs {
			if indexFetches >= maxSitemapIndexFetches || docFetches >= maxSitemapDocs || len(out) >= maxSitemapURLs {
				break
			}
			subAbs := c.inScopeDoc(docBase, sub)
			if subAbs == "" {
				continue
			}
			indexFetches++
			docFetches++
			subBody, ok := c.getBytes(ctx, subAbs, maxSitemapBytes)
			if !ok {
				continue
			}
			subLocs, _ := parseSitemapLocs(bytes.NewReader(maybeGunzip(subBody)))
			for _, loc := range subLocs {
				addPage(loc)
			}
		}
	}

	docsSeen := make(map[string]struct{})
	for _, d := range docs {
		if docFetches >= maxSitemapDocs || len(out) >= maxSitemapURLs {
			break
		}
		if _, dup := docsSeen[d]; dup {
			continue
		}
		docsSeen[d] = struct{}{}
		readDoc(d)
	}
	return out
}

// inScopeDoc resolves ref against base and returns the absolute URL only if it
// is in crawl scope, else "". It gates sitemap DOCUMENT fetches (robots.txt
// Sitemap: directives and sitemap-index children) so a hostile or compromised
// sitemap cannot steer the crawler into fetching an arbitrary host — a
// scope-escape / SSRF that would also carry the target's User-Agent and any
// -H headers off-origin. (Page URLs go through addPage, which scope-checks too.)
func (c *Crawler) inScopeDoc(base *url.URL, ref string) string {
	abs := resolveLink(base, ref)
	if abs == "" || !c.scope.inScope(abs) {
		return ""
	}
	return abs
}

// maybeGunzip transparently decompresses a gzip-encoded sitemap (the common
// .xml.gz case: served as content, not transfer-encoding, so the HTTP client
// does not auto-decompress it). Non-gzip input and any decompression error fall
// back to the original bytes, so a mislabelled body is still parsed as-is.
func maybeGunzip(b []byte) []byte {
	if len(b) < 2 || b[0] != 0x1f || b[1] != 0x8b {
		return b
	}
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return b
	}
	defer func() { _ = zr.Close() }()
	out, err := io.ReadAll(io.LimitReader(zr, maxSitemapBytes))
	if err != nil || len(out) == 0 {
		return b
	}
	return out
}

// robotsSitemapDirectives fetches the start host's robots.txt and returns the
// in-scope sitemap URLs on its "Sitemap:" lines (case-insensitive key). Each
// value is resolved against the robots.txt URL (so a relative directive works)
// and scope-checked, so an off-host directive is dropped before it is ever
// fetched. This reads robots.txt only for its sitemap hints; it does NOT enforce
// Disallow rules — that is the separate, opt-in job of cfg.RespectRobots. Errors
// yield nothing.
func (c *Crawler) robotsSitemapDirectives(ctx context.Context, start *url.URL) []string {
	ru := *start
	ru.Path = "/robots.txt"
	ru.RawQuery = ""
	body, ok := c.getBytes(ctx, ru.String(), maxRobotsBytes)
	if !ok {
		return nil
	}
	const key = "sitemap:"
	var out []string
	for _, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if len(line) < len(key) || !strings.EqualFold(line[:len(key)], key) {
			continue
		}
		v := strings.TrimSpace(line[len(key):])
		if v == "" {
			continue
		}
		if abs := c.inScopeDoc(&ru, v); abs != "" {
			out = append(out, abs)
		}
	}
	return out
}

// getBytes GETs rawURL with the crawl's own client (same UA, headers, timeout,
// proxy and TLS as a page fetch) and returns the body capped at limit on a 200
// OK. ok is false on any transport error, non-200 status, or read error. It
// backs sitemap and robots-directive discovery.
func (c *Crawler) getBytes(ctx context.Context, rawURL string, limit int64) ([]byte, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	for k, vs := range c.cfg.Headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, false
	}
	return body, true
}

// parseSitemapLocs extracts the <loc> values from a sitemap or sitemap-index
// document. It matches element local names, so it is tolerant of the XML
// namespaces real sitemaps carry, and reports whether the root is a
// <sitemapindex> (so the caller treats the locs as child-sitemap URLs rather
// than page URLs). Parsing stops once maxSitemapURLs locs are collected.
func parseSitemapLocs(r io.Reader) (locs []string, isIndex bool) {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	var inLoc bool
	var cur strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			break // EOF or malformed tail: return what we have
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch strings.ToLower(t.Name.Local) {
			case "sitemapindex":
				isIndex = true
			case "loc":
				inLoc = true
				cur.Reset()
			}
		case xml.CharData:
			if inLoc {
				cur.Write(t)
			}
		case xml.EndElement:
			if inLoc && strings.ToLower(t.Name.Local) == "loc" {
				if s := strings.TrimSpace(cur.String()); s != "" {
					locs = append(locs, s)
				}
				inLoc = false
			}
		}
		if len(locs) >= maxSitemapURLs {
			break
		}
	}
	return locs, isIndex
}
