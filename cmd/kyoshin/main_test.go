package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHeaderFlagSet(t *testing.T) {
	cases := []struct {
		in      string
		wantErr bool
		name    string
		val     string
	}{
		{"X-Token: abc123", false, "X-Token", "abc123"},
		{"X-Empty:", false, "X-Empty", ""},
		{"  Spaced  :  value  ", false, "Spaced", "value"},
		{"noseparator", true, "", ""},
		{": novalue", true, "", ""},
	}
	for _, c := range cases {
		f := &headerFlag{}
		err := f.Set(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("Set(%q): want error, got nil", c.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("Set(%q): %v", c.in, err)
		}
		if got := f.h.Get(c.name); got != c.val {
			t.Errorf("Set(%q): header %q = %q, want %q", c.in, c.name, got, c.val)
		}
	}
}

func TestRunNoArgsShowsSplash(t *testing.T) {
	var out, errb strings.Builder
	code := run(context.Background(), nil, &out, &errb)
	if code != 0 {
		t.Fatalf("no args: exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	// The splash is informational; the wordlist channel (stdout) must stay empty.
	if out.Len() != 0 {
		t.Errorf("no args: stdout must stay empty, got:\n%s", out.String())
	}
	se := errb.String()
	if !strings.Contains(se, "kyoshin") || !strings.Contains(se, "-h") {
		t.Errorf("splash should name the tool and point at -h, got:\n%s", se)
	}
	// It must NOT be the -h dump: no "Flags:" header, no flag definitions leaking in.
	if strings.Contains(se, "Flags:") || strings.Contains(se, "-mutate") {
		t.Errorf("splash leaked the full -h usage, got:\n%s", se)
	}
}

func TestRunTooManyURLsIsUsageError(t *testing.T) {
	var out, errb strings.Builder
	code := run(context.Background(), []string{"https://a.example", "https://b.example"}, &out, &errb)
	if code != 2 {
		t.Fatalf("two URLs: exit = %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "start URL") {
		t.Errorf("expected a usage error mentioning the start URL, got:\n%s", errb.String())
	}
}

func TestRunVersionFlag(t *testing.T) {
	var out, errb strings.Builder
	code := run(context.Background(), []string{"-version"}, &out, &errb)
	if code != 0 {
		t.Fatalf("-version exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	if got := strings.TrimSpace(out.String()); got != resolveVersion() {
		t.Errorf("-version printed %q, want %q", got, resolveVersion())
	}
}

func TestResolveVersionRejectsPseudoVersions(t *testing.T) {
	// containsTimestamp keeps ugly VCS pseudo-versions out of the User-Agent.
	if !containsTimestamp("v0.7.1-0.20261211131914-6b9e440cbcc2") {
		t.Errorf("a pseudo-version timestamp should be detected")
	}
	for _, clean := range []string{"v1.0.0", "1.2.3-rc1", "0.8.0"} {
		if containsTimestamp(clean) {
			t.Errorf("clean release tag %q must not look like a pseudo-version", clean)
		}
	}
}

func TestRunRejectsBadScope(t *testing.T) {
	var out, errb strings.Builder
	code := run(context.Background(), []string{"-scope", "nope", "http://example.com"}, &out, &errb)
	if code != 2 {
		t.Errorf("bad scope: exit = %d, want 2", code)
	}
}

func wordLines(s string) []string {
	return strings.Split(strings.TrimSpace(s), "\n")
}

func lineIndex(lines []string, w string) int {
	for i, l := range lines {
		if f := strings.Fields(l); len(f) > 0 && f[len(f)-1] == w {
			return i
		}
	}
	return -1
}

func TestRunCrawlsAndExtractsWords(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			// "home" is a common/stopword (must be dropped), the rest are coined.
			io.WriteString(w, `<html><body>swiftsort swiftsort palletizer `+
				`<a href="/a">home</a></body></html>`)
		case "/a":
			io.WriteString(w, `<html><body>zephyr conveyor hi</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "1", "-min", "3", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}

	got := out.String()
	for _, want := range []string{"swiftsort", "palletizer", "zephyr", "conveyor"} {
		if !strings.Contains(got, want) {
			t.Errorf("wordlist missing %q; got:\n%s", want, got)
		}
	}
	// "home" is generic and must be dropped by the blocklist, even as anchor text.
	if strings.Contains(got, "home") {
		t.Errorf("blocklist should drop the common word \"home\"; got:\n%s", got)
	}
	// "hi" is two characters, below -min 3, so it must be filtered out.
	if strings.Contains(got, "hi") {
		t.Errorf("wordlist should not contain the 2-letter word \"hi\"; got:\n%s", got)
	}
	// Ordered by frequency: swiftsort (2) leads.
	if lines := wordLines(got); lines[0] != "swiftsort" {
		t.Errorf("most frequent word should lead; got first line %q\n%s", lines[0], got)
	}
}

func TestRunCollectsEmails(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body>Reach us at sales@acme.test or `+
			`<a href="mailto:admin@acme.test">admin</a></body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "0", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	es := errb.String()
	for _, want := range []string{"sales@acme.test", "admin@acme.test"} {
		if !strings.Contains(es, want) {
			t.Errorf("stderr missing email %q; got:\n%s", want, es)
		}
	}
}

func TestRunHarvestsEmailsFromCommentsAndScripts(t *testing.T) {
	// Emails frequently live only in HTML comments and inline JS/JSON config, never
	// in the visible body. They must still be collected — and, because usernames are
	// derived from the collected emails, their local parts must become usernames too.
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body>swiftsort logistics`+
			`<!-- deploy note: ping devops@acme.test before cutover -->`+
			`<script>var cfg = {"owner":"ci-bot@acme.test"};</script>`+
			`</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	dir := t.TempDir()
	eFile := filepath.Join(dir, "emails.txt")
	uFile := filepath.Join(dir, "users.txt")

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "0", "-e", eFile, "-u", uFile, srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}

	em, err := os.ReadFile(eFile)
	if err != nil {
		t.Fatalf("read email file: %v", err)
	}
	// devops@ is only in a comment; ci-bot@ is only in an inline script literal.
	for _, want := range []string{"devops@acme.test", "ci-bot@acme.test"} {
		if !strings.Contains(string(em), want) {
			t.Errorf("email buried in comment/script not collected: %q; got:\n%s", want, string(em))
		}
	}

	ub, err := os.ReadFile(uFile)
	if err != nil {
		t.Fatalf("read usernames file: %v", err)
	}
	for _, want := range []string{"devops", "ci-bot"} {
		if !strings.Contains(string(ub), want) {
			t.Errorf("username derived from a buried email missing: %q; got:\n%s", want, string(ub))
		}
	}
}

func TestSPALikely(t *testing.T) {
	cases := []struct {
		words, pages int
		want         bool
	}{
		{0, 0, false},    // nothing crawled
		{1, 1, true},     // a single empty shell
		{9, 1, true},     // sparse single page (<10 words/page)
		{10, 1, false},   // exactly at the floor is not below it
		{200, 1, false},  // a rich single page
		{20, 20, true},   // 20 shells, 1 word each: cumulative 20 but avg 1 -> still warns
		{300, 20, false}, // 20 content pages, 15 words each
	}
	for _, c := range cases {
		if got := spaLikely(c.words, c.pages); got != c.want {
			t.Errorf("spaLikely(%d, %d) = %v, want %v", c.words, c.pages, got, c.want)
		}
	}
}

func TestRunWarnsOnLikelySPA(t *testing.T) {
	// A JS shell: a title, an empty root div, an external bundle — no
	// server-rendered body text. kyoshin cannot run the script, so it should warn.
	shell := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><head><title>App</title></head><body>`+
			`<div id="root"></div><script src="/static/app.4f2c.js"></script></body></html>`)
	}
	ss := httptest.NewServer(http.HandlerFunc(shell))
	defer ss.Close()
	var out, errb strings.Builder
	if code := run(context.Background(), []string{"-depth", "0", ss.URL}, &out, &errb); code != 0 {
		t.Fatalf("exit = %d; stderr:\n%s", code, errb.String())
	}
	if !strings.Contains(errb.String(), "does not execute JS") {
		t.Errorf("shell page should trigger the SPA warning; stderr:\n%s", errb.String())
	}

	// A content-rich page (>20 words) must NOT warn.
	rich := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body>swiftsort palletizer logistics conveyor zephyr gizmo gadget widget `+
			`sprocket cornerstone warehouse robotics automation pipeline throughput cartons pallets forklift `+
			`scanner barcode inventory dispatch routing manifest shipment</body></html>`)
	}
	rs := httptest.NewServer(http.HandlerFunc(rich))
	defer rs.Close()
	var out2, errb2 strings.Builder
	if code := run(context.Background(), []string{"-depth", "0", rs.URL}, &out2, &errb2); code != 0 {
		t.Fatalf("exit = %d; stderr:\n%s", code, errb2.String())
	}
	if strings.Contains(errb2.String(), "does not execute JS") {
		t.Errorf("content-rich page should not warn; stderr:\n%s", errb2.String())
	}
}

func TestRunWritesWordlistAndEmailFiles(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		// "contact" is generic (dropped); gizmo/gadget are coined (kept).
		io.WriteString(w, `<html><body>gizmo gizmo gadget contact ops@acme.test</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	dir := t.TempDir()
	wFile := filepath.Join(dir, "words.txt")
	eFile := filepath.Join(dir, "emails.txt")

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "0", "-min", "3", "-count", "-w", wFile, "-e", eFile, srv.URL},
		&out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}

	// -w redirects the wordlist off stdout.
	if out.Len() != 0 {
		t.Errorf("stdout should be empty when -w is set, got:\n%s", out.String())
	}
	wl, err := os.ReadFile(wFile)
	if err != nil {
		t.Fatalf("read wordlist file: %v", err)
	}
	// "gizmo" occurs twice, so with -count and the frequency order it leads.
	if !strings.HasPrefix(string(wl), "2 gizmo\n") {
		t.Errorf("wordlist file should start with \"2 gizmo\"; got:\n%s", wl)
	}
	// "contact" is generic and must not survive.
	if strings.Contains(string(wl), "contact") {
		t.Errorf("blocklist should drop \"contact\"; got:\n%s", wl)
	}
	em, err := os.ReadFile(eFile)
	if err != nil {
		t.Fatalf("read email file: %v", err)
	}
	if strings.TrimSpace(string(em)) != "ops@acme.test" {
		t.Errorf("email file = %q, want \"ops@acme.test\"", string(em))
	}
}

func TestRunWordlistOutputContract(t *testing.T) {
	// The stdout wordlist is piped straight into hashcat/john, so its shape is a
	// contract: LF line endings, exactly one token per line, no blank lines, no
	// surrounding whitespace, and no duplicates. Lock it here.
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body>swiftsort swiftsort palletizer palletizer gizmo `+
			`gadget zephyr conveyor logistics warehouse</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var out, errb strings.Builder
	if code := run(context.Background(), []string{"-depth", "0", srv.URL}, &out, &errb); code != 0 {
		t.Fatalf("exit = %d; stderr:\n%s", code, errb.String())
	}
	s := out.String()
	if s == "" {
		t.Fatal("wordlist is empty")
	}
	if strings.Contains(s, "\r") {
		t.Errorf("wordlist must use LF line endings, found a CR")
	}
	if !strings.HasSuffix(s, "\n") {
		t.Errorf("wordlist must end with a trailing newline")
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		if line == "" {
			t.Errorf("wordlist must not contain blank lines")
		}
		if strings.ContainsAny(line, " \t") {
			t.Errorf("wordlist line %q must be a single token with no whitespace", line)
		}
		if seen[line] {
			t.Errorf("wordlist must not contain the duplicate line %q", line)
		}
		seen[line] = true
	}
}

func TestRunWritesUsernames(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body>Contact `+
			`<a href="mailto:jane.doe@acme.test">Jane</a> or admin@acme.test</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	dir := t.TempDir()
	uFile := filepath.Join(dir, "users.txt")

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "0", "-u", uFile, "-names", "John Smith", srv.URL},
		&out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}

	data, err := os.ReadFile(uFile)
	if err != nil {
		t.Fatalf("read usernames file: %v", err)
	}
	got := string(data)
	// From emails: jane.doe (local part) and admin. From -names "John Smith":
	// john.smith, jsmith, j.smith, johns.
	for _, want := range []string{"jane.doe", "admin", "john.smith", "jsmith", "j.smith", "johns"} {
		if !strings.Contains(got, want) {
			t.Errorf("usernames file missing %q; got:\n%s", want, got)
		}
	}
	// Usernames go to the -u file, never to the stdout wordlist.
	if strings.Contains(out.String(), "john.smith") {
		t.Errorf("usernames leaked into stdout wordlist:\n%s", out.String())
	}
}

func TestRunPreviewsUsernamesOnStderr(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body>no emails here</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	// -names without -u: usernames are previewed on stderr, not written to a file.
	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "0", "-names", "Jane Doe", srv.URL},
		&out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	es := errb.String()
	if !strings.Contains(es, "usernames (4):") {
		t.Errorf("stderr should preview a usernames count; got:\n%s", es)
	}
	for _, want := range []string{"jane.doe", "jdoe", "j.doe", "janed"} {
		if !strings.Contains(es, want) {
			t.Errorf("stderr preview missing %q; got:\n%s", want, es)
		}
	}
	// No -u, so usernames never reach the stdout wordlist.
	if strings.Contains(out.String(), "jane.doe") {
		t.Errorf("usernames leaked into stdout:\n%s", out.String())
	}
}

// blockSite serves three pages mixing generic words (the, home, about, with —
// all blocked) with coined, site-specific terms. "swiftsort" recurs across
// pages and in an <h1>; "palletizer" is on one page twice; "gizmo" appears once.
// It drives the blocklist/ordering tests.
func blockSite() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			io.WriteString(w, `<html><body><h1>swiftsort</h1> the home about with `+
				`<a href="/a">a</a> <a href="/b">b</a></body></html>`)
		case "/a":
			io.WriteString(w, `<html><body>swiftsort palletizer palletizer</body></html>`)
		case "/b":
			io.WriteString(w, `<html><body>swiftsort gizmo</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}
}

func TestRunBlocklistDropsCommonKeepsDistinctive(t *testing.T) {
	srv := httptest.NewServer(blockSite())
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "1", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	got := out.String()
	// Every generic word must be gone.
	for _, bad := range []string{"the", "home", "about", "with"} {
		if strings.Contains(got, bad) {
			t.Errorf("blocklist should drop the common word %q; got:\n%s", bad, got)
		}
	}
	// The site-specific vocabulary must survive.
	for _, good := range []string{"swiftsort", "palletizer", "gizmo"} {
		if !strings.Contains(got, good) {
			t.Errorf("distinctive word %q should survive; got:\n%s", good, got)
		}
	}
	// Ordered by frequency: swiftsort (most frequent) first, then palletizer (2),
	// then gizmo (1).
	lines := wordLines(got)
	si, pi, gi := lineIndex(lines, "swiftsort"), lineIndex(lines, "palletizer"), lineIndex(lines, "gizmo")
	if si < 0 || pi < 0 || gi < 0 || si >= pi || pi >= gi {
		t.Errorf("frequency order wrong: swiftsort=%d palletizer=%d gizmo=%d\n%s", si, pi, gi, got)
	}
}

func TestRunExcludeSubtractsBaseline(t *testing.T) {
	srv := httptest.NewServer(blockSite())
	defer srv.Close()

	dir := t.TempDir()
	baseline := filepath.Join(dir, "baseline.txt")
	if err := os.WriteFile(baseline, []byte("SWIFTSORT\ngizmo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "1", "-exclude", baseline, srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	got := out.String()
	// Case-insensitive: "SWIFTSORT" in the baseline removes "swiftsort".
	if strings.Contains(got, "swiftsort") || strings.Contains(got, "gizmo") {
		t.Errorf("excluded words leaked into output:\n%s", got)
	}
	if !strings.Contains(got, "palletizer") {
		t.Errorf("non-excluded word palletizer should survive:\n%s", got)
	}
	if !strings.Contains(errb.String(), "excluded baseline") {
		t.Errorf("summary should note the baseline; got:\n%s", errb.String())
	}
}

func TestRunTopLimitsOutput(t *testing.T) {
	srv := httptest.NewServer(blockSite())
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "1", "-top", "1", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	if got := strings.TrimSpace(out.String()); got != "swiftsort" {
		t.Errorf("-top 1 should keep only the most frequent word; got:\n%s", got)
	}
}

func TestRunMutateCuratesThenMutates(t *testing.T) {
	srv := httptest.NewServer(blockSite())
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "1", "-top", "1", "-mutate", "-years", "2024", srv.URL},
		&out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	got := out.String()
	lines := wordLines(got)
	// Only the single curated survivor (swiftsort) is mutated — base first, then
	// its variants.
	if lines[0] != "swiftsort" {
		t.Errorf("curated base should lead the mutated output; got first line %q\n%s", lines[0], got)
	}
	for _, want := range []string{"swiftsort", "Swiftsort", "swiftsort2024", "swiftsort!", "swiftsort123"} {
		if !strings.Contains(got, want) {
			t.Errorf("mutated output missing %q; got:\n%s", want, got)
		}
	}
	// Words that did not survive curation must not be mutated (or present).
	if strings.Contains(got, "palletizer") || strings.Contains(got, "gizmo") {
		t.Errorf("curate-then-mutate leaked a non-survivor:\n%s", got)
	}
}

func TestRunSummaryCountMatchesOutputWithTop(t *testing.T) {
	// The stderr "N words" count must equal the number of words actually written,
	// including when -top caps the output. Uses coined words so the blocklist
	// does not interfere with the count.
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body>gizmo gizmo gizmo gadget gadget zephyr quxbot zephyrine</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "0", "-min", "3", "-top", "2", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	gotLines := len(wordLines(out.String()))
	if gotLines != 2 {
		t.Fatalf("-top 2 should write 2 words; wrote %d:\n%s", gotLines, out.String())
	}
	if !strings.Contains(errb.String(), "2 words") {
		t.Errorf("summary should report 2 words to match the output; got:\n%s", errb.String())
	}
}

func TestRunHarvestsMetaKeywords(t *testing.T) {
	// A coined term living only in a <meta keywords> tag — never in the visible
	// body — must still be harvested, because cmd folds each page's structural
	// text (title/meta/headings/alt) into the word count.
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><head>`+
			`<meta name="keywords" content="zephyrcodename">`+
			`</head><body>gizmo gizmo gadget</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var out, errb strings.Builder
	if code := run(context.Background(), []string{"-depth", "0", srv.URL}, &out, &errb); code != 0 {
		t.Fatalf("exit = %d; stderr:\n%s", code, errb.String())
	}
	if !strings.Contains(out.String(), "zephyrcodename") {
		t.Errorf("meta-keyword term should be harvested into the wordlist; got:\n%s", out.String())
	}
}

func TestRunCustomCommonList(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		// "water" is a built-in common word (in common.txt) but NOT a stopword;
		// "the" is a function-word stopword; gizmo/gadget/zephyr are coined.
		io.WriteString(w, `<html><body>gizmo gadget zephyr water the</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	// -common REPLACES the built-in common list (it does not add to it). This
	// custom list blocks only "gizmo"; the built-in web-chrome/stopword set still
	// applies on top (blocklist.IsStopword).
	dir := t.TempDir()
	common := filepath.Join(dir, "common.txt")
	if err := os.WriteFile(common, []byte("gizmo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "0", "-common", common, srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	got := out.String()
	lines := wordLines(got)
	// The custom list is consulted: "gizmo" is blocked.
	if lineIndex(lines, "gizmo") >= 0 {
		t.Errorf("-common list should block \"gizmo\"; got:\n%s", got)
	}
	// The built-in common list is REPLACED, not added to: "water" is in the
	// built-in common.txt but not in the custom list and not a stopword, so it
	// must SURVIVE. Under a buggy add-to-built-in it would be dropped — this is
	// the assertion that actually proves replacement.
	if lineIndex(lines, "water") < 0 {
		t.Errorf("-common should REPLACE the built-in list, so \"water\" must survive; got:\n%s", got)
	}
	// The built-in stopword set still applies on top: "the" stays blocked.
	if lineIndex(lines, "the") >= 0 {
		t.Errorf("function-word stopword \"the\" should stay blocked under -common; got:\n%s", got)
	}
	// Coined words survive either way.
	for _, want := range []string{"gadget", "zephyr"} {
		if lineIndex(lines, want) < 0 {
			t.Errorf("-common run dropped %q unexpectedly; got:\n%s", want, got)
		}
	}
	if !strings.Contains(errb.String(), "custom common list") {
		t.Errorf("summary should note the custom common list; got:\n%s", errb.String())
	}
}

func TestRunAuthorBylinesBecomeUsernames(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		// A byline author whose surname also appears in the body, plus distinctive
		// site vocabulary that must survive.
		io.WriteString(w, `<html><head><meta name="author" content="Jane Okafor"></head>`+
			`<body><h1>Swiftsort palletizing</h1><p>Led by Jane Okafor, palletizing lead.</p></body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	dir := t.TempDir()
	uFile := filepath.Join(dir, "users.txt")
	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "0", "-lower", "-u", uFile, srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}

	// The byline is derived INTO the username candidates.
	ub, err := os.ReadFile(uFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"jane.okafor", "jokafor"} {
		if !strings.Contains(string(ub), want) {
			t.Errorf("usernames missing %q; got:\n%s", want, string(ub))
		}
	}
	// ...but author meta is a weak "person" signal (often a brand/team), so it is
	// NOT subtracted from the wordlist. This matters most on this IP target, where
	// targetKeepSet is empty and a force-keep could not protect a brand token — so
	// the byline surname must still appear in the wordlist. Only -names removes.
	lines := wordLines(out.String())
	if lineIndex(lines, "okafor") < 0 {
		t.Errorf("author byline token \"okafor\" must remain in the wordlist (not auto-dropped); got:\n%s", out.String())
	}
	if lineIndex(lines, "swiftsort") < 0 {
		t.Errorf("distinctive word \"swiftsort\" should remain; got:\n%s", out.String())
	}
}

func TestRunNamesFlagRoutesOutOfWordlist(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body><h1>palletizing robotics</h1><p>led by Dmitri Volkov</p></body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "0", "-lower", "-names", "Dmitri Volkov", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	lines := wordLines(out.String())
	for _, bad := range []string{"dmitri", "volkov"} {
		if lineIndex(lines, bad) >= 0 {
			t.Errorf("-names token %q should leave the wordlist; got:\n%s", bad, out.String())
		}
	}
	if lineIndex(lines, "palletizing") < 0 {
		t.Errorf("distinctive word \"palletizing\" should remain; got:\n%s", out.String())
	}
}

func TestTargetKeepSet(t *testing.T) {
	// Only the registrable domain's leftmost label is kept — never subdomains,
	// "www", or (multi-part) public-suffix labels.
	cases := []struct {
		url  string
		keep string   // the single label expected kept
		drop []string // labels that must NOT be kept
	}{
		{"http://apple.example/path", "apple", []string{"example"}},
		{"https://www.acme.co/", "acme", []string{"www", "co"}},
		{"https://blog.example.com", "example", []string{"blog", "com"}},
		{"https://shop.example.co.uk", "example", []string{"shop", "co", "uk"}},
	}
	for _, c := range cases {
		keep := targetKeepSet(c.url)
		if !keep[c.keep] {
			t.Errorf("%s: want %q kept; got %v", c.url, c.keep, keep)
		}
		for _, d := range c.drop {
			if keep[d] {
				t.Errorf("%s: label %q should not be kept; got %v", c.url, d, keep)
			}
		}
	}
}

func TestRunRejectsEmptyCommonFile(t *testing.T) {
	// An empty/blank/comment-only -common file is a user error, not a silent
	// fall-back to the full built-in list.
	dir := t.TempDir()
	for name, content := range map[string]string{
		"empty.txt":    "",
		"blankish.txt": "\n   \n\t\n",
		"comment.txt":  "# only a comment, no words\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		var out, errb strings.Builder
		code := run(context.Background(), []string{"-depth", "0", "-common", p, "http://example.com"}, &out, &errb)
		if code != 2 {
			t.Errorf("-common %s: exit = %d, want 2", name, code)
		}
		if !strings.Contains(errb.String(), "no words") {
			t.Errorf("-common %s: want a \"no words\" error; got:\n%s", name, errb.String())
		}
	}
}

func TestPhraseKeepDropsEdgeFunctionWords(t *testing.T) {
	cases := []struct {
		words []string
		keep  bool
	}{
		{[]string{"cold", "chain"}, true},          // content words both ends
		{[]string{"real", "time"}, true},           // content words both ends
		{[]string{"swift", "sort"}, true},          // "sort" is web-chrome, NOT a function word
		{[]string{"the", "swift"}, false},          // leading function word
		{[]string{"team", "at"}, false},            // trailing function word
		{[]string{"of", "the"}, false},             // all function words
		{[]string{"cash", "on", "delivery"}, true}, // interior function word is fine
		{nil, false}, // empty
	}
	for _, c := range cases {
		if got := phraseKeep(c.words); got != c.keep {
			t.Errorf("phraseKeep(%v) = %v, want %v", c.words, got, c.keep)
		}
	}
}

// phraseSite serves a page where "Swift Sort" recurs (h1 + body) and the body
// also contains an all-function-word adjacency ("contact us"). It drives the
// phrase tests.
func phraseSite() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body><h1>Swift Sort</h1>`+
			`<p>The Swift Sort system. Contact us about Swift Sort.</p></body></html>`)
	}
}

func TestRunPhrasesToFile(t *testing.T) {
	srv := httptest.NewServer(phraseSite())
	defer srv.Close()
	dir := t.TempDir()
	pFile := filepath.Join(dir, "phrases.txt")

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "0", "-lower", "-phrases", "2", "-p", pFile, srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	data, err := os.ReadFile(pFile)
	if err != nil {
		t.Fatalf("read phrases file: %v", err)
	}
	ph := string(data)
	// "swift sort" occurs 3 times (h1 + twice in the paragraph), so with the
	// frequency order it leads the file. (phraseKeep uses the SMALL stopword set,
	// so "swift sort" survives even though "sort" is a common word.)
	if !strings.HasPrefix(ph, "swift sort\n") {
		t.Errorf("most frequent phrase should lead the phrases file; got:\n%s", ph)
	}
	// "contact us" is all function words and must be dropped.
	if strings.Contains(ph, "contact us") {
		t.Errorf("all-function-word phrase should be dropped; got:\n%s", ph)
	}
	// Phrases are a separate stream — never in the stdout wordlist.
	if strings.Contains(out.String(), "swift sort") {
		t.Errorf("phrase leaked into the stdout wordlist:\n%s", out.String())
	}
	if !strings.Contains(errb.String(), "phrases") {
		t.Errorf("summary should mention phrases; got:\n%s", errb.String())
	}
}

func TestRunPhrasesPreviewOnStderr(t *testing.T) {
	srv := httptest.NewServer(phraseSite())
	defer srv.Close()

	// -phrases without -p: a top-N preview on stderr, never on stdout.
	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "0", "-lower", "-phrases", "2", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	es := errb.String()
	if !strings.Contains(es, "phrases (") || !strings.Contains(es, "swift sort") {
		t.Errorf("stderr should preview phrases incl. \"swift sort\"; got:\n%s", es)
	}
	if strings.Contains(out.String(), "swift sort") {
		t.Errorf("phrase leaked into stdout:\n%s", out.String())
	}
}

func TestRunPFileImpliesPhrases(t *testing.T) {
	srv := httptest.NewServer(phraseSite())
	defer srv.Close()
	dir := t.TempDir()
	pFile := filepath.Join(dir, "phrases.txt")

	// -p without -phrases defaults the group size to 2.
	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "0", "-lower", "-p", pFile, srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	data, err := os.ReadFile(pFile)
	if err != nil {
		t.Fatalf("read phrases file: %v", err)
	}
	if !strings.Contains(string(data), "swift sort") {
		t.Errorf("-p alone should produce bigrams; got:\n%s", string(data))
	}
}

func TestRunRejectsPhrasesBelow2(t *testing.T) {
	// 0 is "off"; 1 and negatives are a misuse and must fail fast.
	for _, n := range []string{"1", "-1", "-5"} {
		var out, errb strings.Builder
		code := run(context.Background(), []string{"-depth", "0", "-phrases", n, "http://example.com"}, &out, &errb)
		if code != 2 {
			t.Errorf("-phrases %s: exit = %d, want 2", n, code)
		}
		if !strings.Contains(errb.String(), ">= 2") {
			t.Errorf("-phrases %s: error should explain the >= 2 requirement; got:\n%s", n, errb.String())
		}
	}
}

func TestRunRespectsRobotsFlag(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			io.WriteString(w, "User-agent: *\nDisallow: /private/\n")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			io.WriteString(w, `<html><body>homeword <a href="/private/x">x</a></body></html>`)
		case "/private/x":
			io.WriteString(w, `<html><body>secretword</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "1", "-robots", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	// The disallowed page's unique word must never reach the wordlist.
	if strings.Contains(out.String(), "secretword") {
		t.Errorf("-robots: a word from a Disallowed page leaked into the wordlist:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "homeword") {
		t.Errorf("-robots: the homepage word should be present:\n%s", out.String())
	}
	// The crawl banner notes that robots is active.
	if !strings.Contains(errb.String(), "robots=on") {
		t.Errorf("-robots: expected the banner to note robots=on; got:\n%s", errb.String())
	}
}

func TestPrintBannerOnlyOnTTY(t *testing.T) {
	// A non-*os.File writer (the test, and the piped-stdout case) must never
	// receive the banner — otherwise a piped wordlist would be corrupted.
	var buf bytes.Buffer
	printBanner(&buf)
	if buf.Len() != 0 {
		t.Errorf("printBanner wrote to a non-terminal writer: %q", buf.String())
	}

	// A real *os.File that is a pipe (not a TTY) must also stay silent, so a
	// redirected stderr never corrupts downstream output either.
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	printBanner(w)
	_ = w.Close()
	got, _ := io.ReadAll(r)
	if len(got) != 0 {
		t.Errorf("printBanner wrote to a non-TTY pipe: %q", got)
	}
}

func TestBannerEmbedded(t *testing.T) {
	if strings.TrimSpace(bannerArt) == "" {
		t.Fatal("banner.txt did not embed (bannerArt is empty)")
	}
	if !strings.Contains(bannerArt, "kyoshin") {
		t.Errorf("banner should mention the tool name; got:\n%s", bannerArt)
	}
}
