package robots

import (
	"regexp"
	"strings"
)

// Rules is the set of path rules from a robots.txt file that apply to one
// crawler, already distilled down to the single User-agent group that matched.
// Its zero value, and a nil *Rules, allow every path — the correct behaviour
// when a site publishes no robots.txt or none of its groups apply to us.
type Rules struct {
	rules []rule
}

// rule is one Allow or Disallow line with its path pattern precompiled. length
// is the character count of the original pattern and drives the "most specific
// match wins" tie-break in Allowed.
type rule struct {
	allow   bool
	length  int
	pattern *regexp.Regexp
}

// rawRule is an Allow/Disallow line before its pattern is compiled.
type rawRule struct {
	allow bool
	path  string
}

// agentGroup is one group of User-agent lines and the rules that follow them.
type agentGroup struct {
	agents []string
	lines  []rawRule
}

// utf8BOM is the UTF-8 byte order mark. RFC 9309 §2.3 requires crawlers to
// ignore a leading one; some editors (Notepad) and CMSes emit it.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// ParseRules parses a robots.txt body and returns the rules that apply to
// userAgent. It never returns nil: an empty or unparseable body yields a *Rules
// that allows everything.
//
// Grouping follows RFC 9309: consecutive User-agent lines share the Allow and
// Disallow lines that follow them, until the next User-agent line that comes
// after a rule starts a fresh group. Non-group directives (Sitemap, etc.) do
// not break a group. We then select the group whose User-agent token is the
// longest case-insensitive prefix of our product token, falling back to the
// "*" group; only that one group applies, exactly as the standard requires.
func ParseRules(body []byte, userAgent string) *Rules {
	token := productToken(userAgent)

	var groups []*agentGroup
	var cur *agentGroup
	// inAgents is true while we are still in the User-agent block of the current
	// group. The first Allow/Disallow ends it, so a later User-agent line opens a
	// new group rather than extending this one.
	inAgents := false

	// RFC 9309: ignore a leading UTF-8 BOM, and treat CR, LF or CRLF as record
	// separators. Normalizing the line endings and reading the whole (already
	// size-capped) body — rather than using bufio.Scanner — avoids silently
	// dropping every rule after an over-long line, and handles lone-CR files.
	text := string(body)
	if strings.HasPrefix(text, string(utf8BOM)) {
		text = text[len(utf8BOM):]
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	for _, line := range strings.Split(text, "\n") {
		if i := strings.IndexByte(line, '#'); i >= 0 {
			line = line[:i] // a '#' starts a comment anywhere on the line
		}
		field, value, ok := splitDirective(line)
		if !ok {
			continue
		}
		switch strings.ToLower(field) {
		case "user-agent":
			if cur == nil || !inAgents {
				cur = &agentGroup{}
				groups = append(groups, cur)
			}
			inAgents = true
			if value != "" {
				cur.agents = append(cur.agents, strings.ToLower(value))
			}
		case "allow", "disallow":
			if cur == nil {
				continue // a rule before any User-agent line applies to no one
			}
			inAgents = false
			if value == "" {
				// An empty Disallow (or Allow) imposes no restriction. Skipping it
				// keeps it from matching every path as a zero-length pattern.
				continue
			}
			cur.lines = append(cur.lines, rawRule{allow: strings.EqualFold(field, "allow"), path: value})
		default:
			// Sitemap, Crawl-delay, Host, and anything else: not honoured, and
			// not treated as breaking the current group.
		}
	}

	rs := &Rules{}
	for _, rr := range selectGroup(groups, token) {
		pat, err := compilePattern(rr.path)
		if err != nil {
			continue // an uncompilable pattern is simply ignored
		}
		rs.rules = append(rs.rules, rule{allow: rr.allow, length: len(rr.path), pattern: pat})
	}
	return rs
}

// Allowed reports whether path (the request path, plus query string if any) may
// be fetched. The most specific matching rule wins, where specificity is the
// length of the rule's path pattern; an Allow and a Disallow of equal length
// resolve in favour of Allow, as the standard requires. A path that no rule
// matches is allowed.
func (r *Rules) Allowed(path string) bool {
	if r == nil {
		return true
	}
	bestAllow, bestDisallow := -1, -1
	for i := range r.rules {
		ru := &r.rules[i]
		if !ru.pattern.MatchString(path) {
			continue
		}
		if ru.allow {
			if ru.length > bestAllow {
				bestAllow = ru.length
			}
		} else if ru.length > bestDisallow {
			bestDisallow = ru.length
		}
	}
	if bestDisallow < 0 {
		return true // nothing disallows it
	}
	return bestAllow >= bestDisallow // ties go to Allow
}

// selectGroup returns the rule lines of the one group that applies to token:
// the group declaring the longest User-agent token that is a prefix of token,
// or the "*" group if none is more specific. Duplicate groups for the winning
// agent are merged. An empty result (no applicable group) allows everything.
func selectGroup(groups []*agentGroup, token string) []rawRule {
	winning := ""
	winLen := -1
	for _, g := range groups {
		for _, a := range g.agents {
			if a == "*" {
				continue
			}
			if strings.HasPrefix(token, a) && len(a) > winLen {
				winLen = len(a)
				winning = a
			}
		}
	}
	useStar := winning == ""

	var out []rawRule
	for _, g := range groups {
		for _, a := range g.agents {
			if (useStar && a == "*") || (!useStar && a == winning) {
				out = append(out, g.lines...)
				break // this group has contributed; don't add it twice
			}
		}
	}
	return out
}

// productToken extracts the bare product token from a User-Agent header:
// "kyoshin/0.3.0 (+url)" -> "kyoshin", lowercased. robots.txt matches against
// this token, not the full header.
func productToken(userAgent string) string {
	t := strings.ToLower(strings.TrimSpace(userAgent))
	if i := strings.IndexAny(t, "/ \t"); i >= 0 {
		t = t[:i]
	}
	return t
}

// splitDirective splits a robots.txt line into its field name and value at the
// first colon, trimming surrounding space. ok is false for a line with no colon
// or an empty field name.
func splitDirective(line string) (field, value string, ok bool) {
	i := strings.IndexByte(line, ':')
	if i < 0 {
		return "", "", false
	}
	field = strings.TrimSpace(line[:i])
	value = strings.TrimSpace(line[i+1:])
	if field == "" {
		return "", "", false
	}
	return field, value, true
}

// compilePattern turns a robots.txt path pattern into an anchored regexp: '*'
// becomes ".*" (any run of characters), a trailing '$' anchors the match to the
// end of the path, and every other character is matched literally. The result
// is anchored at the start, because a robots.txt rule matches from the
// beginning of the path.
//
// Non-ASCII bytes in the pattern are percent-encoded first (RFC 9309 §2.2.2), so
// the pattern is compared against paths in the same encoding pathForMatch
// produces via url.EscapedPath. Without this, a rule written in literal UTF-8
// would never match an encoded request path and would be silently inert.
//
// We compile to Go's regexp (RE2), whose matching is guaranteed linear in the
// input length. That matters here: the pattern comes from the target's
// robots.txt, and RE2 cannot be driven into catastrophic backtracking the way a
// PCRE-style matcher could by a hostile file.
func compilePattern(pattern string) (*regexp.Regexp, error) {
	pattern = encodeNonASCII(pattern)
	var b strings.Builder
	b.WriteByte('^')
	anchorEnd := strings.HasSuffix(pattern, "$")
	if anchorEnd {
		pattern = pattern[:len(pattern)-1]
	}
	for i, part := range strings.Split(pattern, "*") {
		if i > 0 {
			b.WriteString(".*")
		}
		b.WriteString(regexp.QuoteMeta(part))
	}
	if anchorEnd {
		b.WriteByte('$')
	}
	return regexp.Compile(b.String())
}

// encodeNonASCII percent-encodes every byte >= 0x80 as uppercase %XX and leaves
// ASCII untouched, mirroring how url.EscapedPath encodes a request path. That
// lets a robots.txt rule written in literal UTF-8 compare equal to an encoded
// request path. An ASCII-only string (the common case) is returned unchanged.
func encodeNonASCII(s string) string {
	ascii := true
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
		return s
	}
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 0x80 {
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&0x0f])
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}
