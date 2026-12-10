package crawl

import (
	"net/url"
	"strings"
	"testing"
)

// mustURL parses s or fails the test. Shared by the crawl-package tests.
func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return u
}

func containsExact(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func TestExtractPageText(t *testing.T) {
	const doc = `<!doctype html><html><head><title>Widgets Inc</title>
<style>.x{color:crimson}</style><script>var secret='donotharvest'</script></head>
<body><h1>Acme Widgets</h1><p>Durable gadgets for everyone.</p>
<noscript>please enable javascript</noscript></body></html>`

	text, _, _, _, _, err := extractPage(mustURL(t, "http://example.com/"), strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Widgets Inc", "Acme Widgets", "Durable gadgets"} {
		if !strings.Contains(text, want) {
			t.Errorf("visible text missing %q; got:\n%s", want, text)
		}
	}
	for _, bad := range []string{"donotharvest", "crimson", "enable javascript"} {
		if strings.Contains(text, bad) {
			t.Errorf("text should not contain %q (script/style/noscript); got:\n%s", bad, text)
		}
	}
}

func TestExtractPageSignal(t *testing.T) {
	const doc = `<!doctype html><html><head>
<title>Palletizer Pro</title>
<meta name="description" content="The Swiftsort conveyor">
<meta name="keywords" content="logistics, codename-zephyr">
<meta name="author" content="Jane Roe">
<meta property="og:site_name" content="AcmeCorp">
<meta name="viewport" content="width=device-width">
</head><body>
<h1>Gadgetron</h1><h2>Subsystems</h2><h4>Fine Print</h4>
<img src="x.png" alt="widget diagram">
<p>Ordinary body copy here.</p>
</body></html>`

	text, signal, _, _, _, err := extractPage(mustURL(t, "http://example.com/"), strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	// High-signal tokens land in signal: title, description/keywords/author/og
	// content, h1-h3 text, and image alt.
	for _, want := range []string{
		"Palletizer Pro", "Swiftsort conveyor", "codename-zephyr",
		"Jane Roe", "AcmeCorp", "Gadgetron", "Subsystems", "widget diagram",
	} {
		if !strings.Contains(signal, want) {
			t.Errorf("signal missing %q; got:\n%s", want, signal)
		}
	}
	// Not high-signal: ordinary body copy, the viewport meta, and deep headings.
	for _, bad := range []string{"Ordinary body copy", "device-width", "Fine Print"} {
		if strings.Contains(signal, bad) {
			t.Errorf("signal should not contain %q; got:\n%s", bad, signal)
		}
	}
	// The body text still contains the visible copy and headings (signal is
	// additive, it does not remove anything from the main text).
	if !strings.Contains(text, "Ordinary body copy") || !strings.Contains(text, "Gadgetron") {
		t.Errorf("body text should still carry visible copy and headings; got:\n%s", text)
	}
}

func TestExtractPageSignalSkipsInertContainers(t *testing.T) {
	// <meta>/<img> inside an inert container (<template>, <svg>) must not be
	// harvested into signal — same invariant the text path already honours.
	const doc = `<!doctype html><html><head>
<template><meta name="description" content="inerttemplatemeta"></template>
</head><body>
<template><img alt="inerttemplatealt"></template>
<svg><foreignObject><img alt="inertsvgalt"></foreignObject></svg>
<img alt="realbodyalt">
</body></html>`

	_, signal, _, _, _, err := extractPage(mustURL(t, "http://example.com/"), strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(signal, "realbodyalt") {
		t.Errorf("a real body <img alt> should reach signal; got:\n%s", signal)
	}
	for _, bad := range []string{"inerttemplatemeta", "inerttemplatealt", "inertsvgalt"} {
		if strings.Contains(signal, bad) {
			t.Errorf("inert-container content %q leaked into signal; got:\n%s", bad, signal)
		}
	}
}

func TestExtractPageAuthors(t *testing.T) {
	const doc = `<!doctype html><html><head>
<meta name="author" content="Jane Roe">
<meta name="author" content="  ">
<meta name="description" content="not a person">
</head><body><p>copy</p></body></html>`

	_, _, _, _, authors, err := extractPage(mustURL(t, "http://example.com/"), strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(authors) != 1 || authors[0] != "Jane Roe" {
		t.Errorf("authors = %v, want [\"Jane Roe\"] (blank author dropped, non-author meta ignored)", authors)
	}
}

func TestExtractPageHarvestsCommentsAndInlineScripts(t *testing.T) {
	const doc = `<!doctype html><html><head>
<script type="application/json">{"project":"bluefin","env":"staging"}</script>
<script src="/app.js"></script>
</head><body>
<!-- TODO: migrate legacy KestroVault auth before Q3 -->
<p>Ordinary copy.</p>
<template><!-- inerttemplatecomment --><script>var x='inerttemplatestr'</script></template>
</body></html>`

	text, signal, _, _, _, err := extractPage(mustURL(t, "http://example.com/"), strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	// Inline JSON/JS string literals and HTML comment text reach signal.
	for _, want := range []string{"bluefin", "staging", "KestroVault"} {
		if !strings.Contains(signal, want) {
			t.Errorf("signal missing %q; got:\n%s", want, signal)
		}
	}
	// Harvested script literals and comments must NOT enter the visible body text
	// (that would pollute phrase extraction, which reads only the body).
	for _, bad := range []string{"bluefin", "KestroVault"} {
		if strings.Contains(text, bad) {
			t.Errorf("body text should not contain harvested %q; got:\n%s", bad, text)
		}
	}
	// Inert containers are still skipped, for both comments and inline scripts.
	for _, bad := range []string{"inerttemplatecomment", "inerttemplatestr"} {
		if strings.Contains(signal, bad) {
			t.Errorf("inert-container content %q leaked into signal; got:\n%s", bad, signal)
		}
	}
}

func TestScriptStrings(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`var a="one", b='two';`, []string{"one", "two"}},
		{"const c=`three`;", []string{"three"}},
		{`x="esc\"aped"`, []string{`esc"aped`}},
		{`noStringsHere()`, nil},
		{`"unterminated`, nil},
		{`{"k":"v"}`, []string{"k", "v"}},
	}
	for _, c := range cases {
		got := scriptStrings(c.in)
		if len(got) != len(c.want) {
			t.Errorf("scriptStrings(%q) = %v, want %v", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("scriptStrings(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}

func TestExtractPageLinks(t *testing.T) {
	const doc = `<html><head><base href="http://example.com/base/"></head><body>
<a href="foo.html">rel</a>
<a href="/abs">abs</a>
<a href="foo.html">dup</a>
<a href="http://other.com/x">ext</a>
<a href="mailto:a@b.com">mail</a>
<a href="javascript:void(0)">js</a>
</body></html>`

	_, _, links, mailtos, _, err := extractPage(mustURL(t, "http://example.com/page.html"), strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}

	// Relative links resolve against <base href>, not the page URL.
	for _, want := range []string{
		"http://example.com/base/foo.html",
		"http://example.com/abs",
		"http://other.com/x",
	} {
		if !containsExact(links, want) {
			t.Errorf("links missing %q; got %v", want, links)
		}
	}
	// mailto / javascript are not followable web links.
	joined := strings.Join(links, " ")
	for _, bad := range []string{"mailto:", "javascript:"} {
		if strings.Contains(joined, bad) {
			t.Errorf("links should not contain %q; got %v", bad, links)
		}
	}
	// The duplicate foo.html must collapse to a single entry.
	n := 0
	for _, l := range links {
		if l == "http://example.com/base/foo.html" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("foo.html should appear once after de-dup, got %d", n)
	}

	// The mailto: link is surfaced separately for email extraction, not as a link.
	if !containsExact(mailtos, "mailto:a@b.com") {
		t.Errorf("mailtos missing \"mailto:a@b.com\"; got %v", mailtos)
	}
}
