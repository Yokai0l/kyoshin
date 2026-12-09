package robots

import "testing"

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

User-agent: cob
Disallow: /nope

User-agent: cobweb
Disallow: /secret
`
	// "cobweb" is the longest User-agent prefix of our token, beating "cob" and
	// "*"; only that group applies.
	r := ParseRules([]byte(body), "cobweb/0.3.0")
	if r.Allowed("/secret") {
		t.Error("cobweb group should disallow /secret")
	}
	if !r.Allowed("/nope") {
		t.Error("the 'cob' group must not apply once 'cobweb' matches")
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
User-agent: cobweb      # grouped: both agents share the rule below
DISALLOW: /x            # a trailing comment is stripped
Sitemap: http://x.test/sitemap.xml
Disallow: /y
`
	r := ParseRules([]byte(body), "cobweb")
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

func TestProductToken(t *testing.T) {
	cases := map[string]string{
		"cobweb/0.3.0":       "cobweb",
		"Cobweb":             "cobweb",
		"cobweb (+http://x)": "cobweb",
		"  spaced/1 ":        "spaced",
		"":                   "",
	}
	for in, want := range cases {
		if got := productToken(in); got != want {
			t.Errorf("productToken(%q) = %q, want %q", in, got, want)
		}
	}
}
