package robots

import (
	"strings"
	"testing"
)

func TestAllowStarGroup(t *testing.T) {
	const body = `# a small robots.txt
User-agent: *
Disallow: /private/
Allow: /private/public
Disallow: /*.pdf$
Disallow: /tmp
`
	r := ParseRules([]byte(body), "somebot/1.0") // no specific group -> uses '*'
	cases := []struct {
		path string
		want bool
	}{
		{"/", true},
		{"/private/", false},
		{"/private/secret", false},
		{"/private/public", true},      // Allow is longer than the Disallow prefix
		{"/private/public/more", true}, // longer Allow still wins
		{"/doc.pdf", false},            // matched by /*.pdf$
		{"/a/b/c.pdf", false},
		{"/doc.pdf?x=1", true}, // '$' anchors to the end; a query means it no longer ends in .pdf
		{"/tmp", false},
		{"/tmpfile", false}, // /tmp is a prefix match, so it also blocks /tmpfile
	}
	for _, c := range cases {
		if got := r.Allowed(c.path); got != c.want {
			t.Errorf("Allowed(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestUserAgentGroupSelection(t *testing.T) {
	const body = `User-agent: *
Disallow: /

User-agent: kyo
Disallow: /nope

User-agent: kyoshin
Disallow: /secret
`
	// "kyoshin" is the longest User-agent prefix of our token, beating "kyo" and
	// "*"; only that group applies.
	r := ParseRules([]byte(body), "kyoshin/0.3.0")
	if r.Allowed("/secret") {
		t.Error("kyoshin group should disallow /secret")
	}
	if !r.Allowed("/nope") {
		t.Error("the 'kyo' group must not apply once 'kyoshin' matches")
	}
	if !r.Allowed("/anything") {
		t.Error("the '*' Disallow: / must not apply once a specific group matches")
	}

	// A crawler matching none of the named groups falls back to '*'.
	other := ParseRules([]byte(body), "googlebot")
	if other.Allowed("/x") {
		t.Error("googlebot falls back to '*', which disallows everything")
	}
}

func TestAllowWinsOnEqualLengthTie(t *testing.T) {
	r := ParseRules([]byte("User-agent: *\nDisallow: /folder\nAllow: /folder\n"), "bot")
	if !r.Allowed("/folder/page") {
		t.Error("an equal-length Allow and Disallow must resolve to Allow")
	}
}

func TestEmptyDisallowAllowsEverything(t *testing.T) {
	r := ParseRules([]byte("User-agent: *\nDisallow:\n"), "bot")
	if !r.Allowed("/anything") {
		t.Error("an empty Disallow imposes no restriction")
	}
}

func TestDirectiveCaseCommentsAndGroupedAgents(t *testing.T) {
	const body = `UseR-AgenT: alpha
User-agent: kyoshin      # grouped: both agents share the rule below
DISALLOW: /x            # a trailing comment is stripped
Sitemap: http://x.test/sitemap.xml
Disallow: /y
`
	r := ParseRules([]byte(body), "kyoshin")
	if r.Allowed("/x") {
		t.Error("grouped User-agent lines should share the Disallow for /x")
	}
	if r.Allowed("/y") {
		t.Error("a Sitemap line must not break the group; /y should still be disallowed")
	}
}

func TestWildcardAndEndAnchor(t *testing.T) {
	r := ParseRules([]byte("User-agent: *\nDisallow: /a/*/c\nDisallow: /end$\n"), "bot")
	cases := []struct {
		path string
		want bool
	}{
		{"/a/x/c", false},
		{"/a/x/y/c", false}, // '*' spans multiple segments
		{"/a/c", true},      // needs something between the two slashes
		{"/end", false},
		{"/ending", true}, // '$' pins /end to the exact end of the path
	}
	for _, c := range cases {
		if got := r.Allowed(c.path); got != c.want {
			t.Errorf("Allowed(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestNilAndEmptyRulesAllowAll(t *testing.T) {
	var r *Rules
	if !r.Allowed("/anything") {
		t.Error("a nil *Rules must allow everything")
	}
	empty := ParseRules(nil, "bot")
	if !empty.Allowed("/anything") {
		t.Error("an empty robots.txt must allow everything")
	}
}

func TestLeadingBOMIsIgnored(t *testing.T) {
	// A UTF-8 BOM (common from Notepad / some CMS exports) must not void the
	// file. RFC 9309 §2.3 requires crawlers to ignore a leading BOM.
	r := ParseRules(append([]byte{0xEF, 0xBB, 0xBF}, "User-agent: *\nDisallow: /admin\n"...), "kyoshin/0.3.0")
	if r.Allowed("/admin") {
		t.Error("a BOM-prefixed robots.txt should still disallow /admin")
	}
	if !r.Allowed("/") {
		t.Error("/ should remain allowed")
	}
}

func TestCRAndCRLFLineEndings(t *testing.T) {
	// RFC 9309 counts CR, LF and CRLF as record separators. A lone-CR file must
	// not collapse into one unparsed line.
	r := ParseRules([]byte("User-agent: *\r\nDisallow: /a\rDisallow: /b\r"), "bot")
	if r.Allowed("/a") || r.Allowed("/b") {
		t.Errorf("CR/CRLF-separated Disallow rules should both apply; /a=%v /b=%v",
			r.Allowed("/a"), r.Allowed("/b"))
	}
}

func TestLongLineDoesNotDropLaterRules(t *testing.T) {
	// A very long line (here a 300 KiB comment) must not silently truncate the
	// parse and drop the Disallow that follows it.
	body := "User-agent: *\nDisallow: /a\n#" + strings.Repeat("x", 300<<10) + "\nDisallow: /b\n"
	r := ParseRules([]byte(body), "bot")
	if r.Allowed("/a") || r.Allowed("/b") {
		t.Errorf("rules on both sides of a long line should survive; /a=%v /b=%v",
			r.Allowed("/a"), r.Allowed("/b"))
	}
}

func TestNonASCIIRuleMatchesEncodedPath(t *testing.T) {
	// "Disallow: /会員/" written in literal UTF-8 must block the percent-encoded
	// request path that url.EscapedPath produces (/%E4%BC%9A%E5%93%A1/...).
	r := ParseRules([]byte("User-agent: *\nDisallow: /会員/\n"), "bot")
	if r.Allowed("/%E4%BC%9A%E5%93%A1/login") {
		t.Error("a non-ASCII Disallow should block the encoded request path")
	}
	if !r.Allowed("/public") {
		t.Error("an unrelated ASCII path should stay allowed")
	}
}

func TestProductToken(t *testing.T) {
	cases := map[string]string{
		"kyoshin/0.3.0":       "kyoshin",
		"Kyoshin":             "kyoshin",
		"kyoshin (+http://x)": "kyoshin",
		"  spaced/1 ":         "spaced",
		"":                    "",
	}
	for in, want := range cases {
		if got := productToken(in); got != want {
			t.Errorf("productToken(%q) = %q, want %q", in, got, want)
		}
	}
}
