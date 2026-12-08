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

	text, _, _, err := extractPage(mustURL(t, "http://example.com/"), strings.NewReader(doc))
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

func TestExtractPageLinks(t *testing.T) {
	const doc = `<html><head><base href="http://example.com/base/"></head><body>
<a href="foo.html">rel</a>
<a href="/abs">abs</a>
<a href="foo.html">dup</a>
<a href="http://other.com/x">ext</a>
<a href="mailto:a@b.com">mail</a>
<a href="javascript:void(0)">js</a>
</body></html>`

	_, links, mailtos, err := extractPage(mustURL(t, "http://example.com/page.html"), strings.NewReader(doc))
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
