// sitemap.go discovers extra seed URLs from the start host's sitemap(s), so the
// crawl can reach pages that are not linked from the seed page — orphan and
// deep pages, which often hold the richest org-specific vocabulary. It is
// opt-in via cfg.Sitemap (the -sitemap flag): like -robots it makes extra
// requests the user may not want, and it can widen a crawl considerably.
package crawl

import (
	"bytes"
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

	indexFetches := 0
	readDoc := func(docURL string) {
		body, ok := c.getBytes(ctx, docURL, maxSitemapBytes)
		if !ok {
			return
		}
		locs, isIndex := parseSitemapLocs(bytes.NewReader(body))
		if !isIndex {
			for _, loc := range locs {
				addPage(loc)
			}
			return
		}
		// A sitemap index points at child sitemaps; fetch them one level deep.
		for _, sub := range locs {
			if indexFetches >= maxSitemapIndexFetches || len(out) >= maxSitemapURLs {
				break
			}
			indexFetches++
			subBody, ok := c.getBytes(ctx, sub, maxSitemapBytes)
			if !ok {
				continue
			}
			subLocs, _ := parseSitemapLocs(bytes.NewReader(subBody))
			for _, loc := range subLocs {
				addPage(loc)
			}
		}
	}

	docsSeen := make(map[string]struct{})
	for _, d := range docs {
		if _, dup := docsSeen[d]; dup {
			continue
		}
		docsSeen[d] = struct{}{}
		readDoc(d)
		if len(out) >= maxSitemapURLs {
			break
		}
	}
	return out
}

// robotsSitemapDirectives fetches the start host's robots.txt and returns the
// absolute URLs on its "Sitemap:" lines (case-insensitive key). This reads
// robots.txt only for its sitemap hints; it does NOT enforce Disallow rules —
// that is the separate, opt-in job of cfg.RespectRobots. Errors yield nothing.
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
		if v := strings.TrimSpace(line[len(key):]); v != "" {
			out = append(out, v)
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
