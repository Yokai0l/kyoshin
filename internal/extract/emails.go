// emails.go collects email addresses from a crawled page, from two sources: a
// pragmatic regex over the visible text, and the targets of mailto: links. An
// EmailSet de-duplicates the addresses across the whole crawl.
package extract

import (
	"net/url"
	"regexp"
	"strings"
)

// emailRE matches email-like strings. It is deliberately pragmatic, not RFC
// 5322 complete: a local part of common characters, an @, a dotted domain, and
// a TLD of at least two letters. This favours few false positives on real page
// text over catching every exotic-but-legal address. See DECISIONS.md.
var emailRE = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)

// EmailsFromText returns the email-like strings found in free text, lowercased
// and in order of appearance. Duplicates are not removed here; use an EmailSet.
func EmailsFromText(text string) []string {
	matches := emailRE.FindAllString(text, -1)
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		out = append(out, strings.ToLower(m))
	}
	return out
}

// EmailsFromMailto extracts the address(es) from a mailto: href. A mailto URL
// may carry a ?subject=... query and may list several comma-separated
// recipients (mailto:a@x.com,b@y.com), and addresses may be percent-encoded;
// all three are handled. Non-mailto hrefs and junk yield nil.
func EmailsFromMailto(href string) []string {
	u, err := url.Parse(strings.TrimSpace(href))
	if err != nil || !strings.EqualFold(u.Scheme, "mailto") {
		return nil
	}
	// Recipients are the opaque part, before any ?query, comma-separated.
	raw := u.Opaque
	if raw == "" {
		raw = u.Path // tolerate odd inputs the parser puts in Path
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		addr, err := url.QueryUnescape(strings.TrimSpace(part))
		if err != nil {
			addr = strings.TrimSpace(part)
		}
		if m := emailRE.FindString(addr); m != "" {
			out = append(out, strings.ToLower(m))
		}
	}
	return out
}

// EmailSet collects unique email addresses across a crawl, preserving
// first-seen order. Addresses are already lowercased by the extractors, so
// de-duplication is case-insensitive.
type EmailSet struct {
	seen  map[string]struct{}
	order []string
}

// NewEmailSet returns an empty EmailSet.
func NewEmailSet() *EmailSet {
	return &EmailSet{seen: make(map[string]struct{})}
}

func (s *EmailSet) add(addr string) {
	if addr == "" {
		return
	}
	if _, ok := s.seen[addr]; ok {
		return
	}
	s.seen[addr] = struct{}{}
	s.order = append(s.order, addr)
}

// AddText finds emails in free text and records the new ones.
func (s *EmailSet) AddText(text string) {
	for _, e := range EmailsFromText(text) {
		s.add(e)
	}
}

// AddMailto finds emails in a mailto: href and records the new ones.
func (s *EmailSet) AddMailto(href string) {
	for _, e := range EmailsFromMailto(href) {
		s.add(e)
	}
}

// Emails returns the unique addresses in first-seen order. Callers that need
// stable output across runs should sort the result (crawl order is not fixed).
func (s *EmailSet) Emails() []string {
	out := make([]string, len(s.order))
	copy(out, s.order)
	return out
}

// Total returns the number of unique addresses collected.
func (s *EmailSet) Total() int { return len(s.order) }
