package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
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

func TestRunRequiresExactlyOneURL(t *testing.T) {
	var out, errb strings.Builder
	if code := run(context.Background(), nil, &out, &errb); code != 2 {
		t.Errorf("no URL: exit = %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "start URL") {
		t.Errorf("expected a usage/error message mentioning the start URL, got:\n%s", errb.String())
	}
}

func TestRunRejectsBadScope(t *testing.T) {
	var out, errb strings.Builder
	code := run(context.Background(), []string{"-scope", "nope", "http://example.com"}, &out, &errb)
	if code != 2 {
		t.Errorf("bad scope: exit = %d, want 2", code)
	}
}

func TestRunCrawlsAndExtractsWords(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			io.WriteString(w, `<html><body><h1>Alpha Bravo</h1><a href="/a">link</a></body></html>`)
		case "/a":
			io.WriteString(w, `<html><body>Charlie Delta Hi</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "1", "-min", "3", "-sort", "alpha", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}

	got := out.String()
	for _, want := range []string{"Alpha", "Bravo", "Charlie", "Delta", "link"} {
		if !strings.Contains(got, want) {
			t.Errorf("wordlist missing %q; got:\n%s", want, got)
		}
	}
	// "Hi" is two characters, below -min 3, so it must be filtered out.
	if strings.Contains(got, "Hi") {
		t.Errorf("wordlist should not contain the 2-letter word \"Hi\"; got:\n%s", got)
	}
	// Output is one word per line, alphabetically sorted.
	lines := strings.Fields(got)
	if !sort.StringsAreSorted(lines) {
		t.Errorf("wordlist is not alphabetically sorted: %v", lines)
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

func TestRunWritesWordlistAndEmailFiles(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body>alpha alpha beta contact ops@acme.test</body></html>`)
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
	// "alpha" occurs twice, so with -count and the default freq sort it leads.
	if !strings.HasPrefix(string(wl), "2 alpha\n") {
		t.Errorf("wordlist file should start with \"2 alpha\"; got:\n%s", wl)
	}
	em, err := os.ReadFile(eFile)
	if err != nil {
		t.Fatalf("read email file: %v", err)
	}
	if strings.TrimSpace(string(em)) != "ops@acme.test" {
		t.Errorf("email file = %q, want \"ops@acme.test\"", string(em))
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

func TestRunMutateExpandsWordlist(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body>acme acme secret</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "0", "-min", "3", "-mutate", "-years", "2024", "-sort", "alpha", srv.URL},
		&out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}

	lines := map[string]bool{}
	for _, l := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		lines[l] = true
	}
	// Each base word plus its independent mutations (capitalize, leet, year, !/123).
	for _, want := range []string{
		"acme", "Acme", "@cm3", "acme2024", "acme!", "acme123",
		"secret", "Secret", "$3cr3t", "secret2024", "secret!", "secret123",
	} {
		if !lines[want] {
			t.Errorf("mutated wordlist missing %q; got:\n%s", want, out.String())
		}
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

// signalSite serves three pages where "widget" is boilerplate (on every page)
// while "palletizer" and "gizmo" are concentrated on one. "contact" is a
// built-in stopword. It drives the -sort signal tests.
func signalSite() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			io.WriteString(w, `<html><body>widget widget contact `+
				`<a href="/a">a</a> <a href="/b">b</a></body></html>`)
		case "/a":
			io.WriteString(w, `<html><body>widget palletizer palletizer palletizer</body></html>`)
		case "/b":
			io.WriteString(w, `<html><body>widget gizmo</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}
}

func wordLines(s string) []string {
	return strings.Split(strings.TrimSpace(s), "\n")
}

func lineIndex(lines []string, w string) int {
	for i, l := range lines {
		if strings.Fields(l)[0] == w {
			return i
		}
	}
	return -1
}

func TestRunSignalRanksDistinctiveAndDropsStopwords(t *testing.T) {
	srv := httptest.NewServer(signalSite())
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "1", "-sort", "signal", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	got := out.String()
	// "contact" is a built-in stopword and must be dropped by signal ranking.
	if strings.Contains(got, "contact") {
		t.Errorf("signal mode should drop the stopword \"contact\"; got:\n%s", got)
	}
	lines := wordLines(got)
	pi, wi, gi := lineIndex(lines, "palletizer"), lineIndex(lines, "widget"), lineIndex(lines, "gizmo")
	if pi < 0 || wi < 0 || gi < 0 {
		t.Fatalf("expected palletizer, widget and gizmo in output; got:\n%s", got)
	}
	// palletizer (distinctive, repeated on one page) ranks first; gizmo
	// (distinctive, one page) next; widget — on *every* page — is site-wide
	// boilerplate and sinks to the bottom despite its higher raw frequency.
	if pi >= gi || gi >= wi {
		t.Errorf("ranking order wrong: palletizer=%d gizmo=%d widget=%d\n%s", pi, gi, wi, got)
	}
	if !strings.Contains(errb.String(), "signal-ranked") {
		t.Errorf("summary should note signal-ranked; got:\n%s", errb.String())
	}
}

func TestRunExcludeSubtractsBaseline(t *testing.T) {
	srv := httptest.NewServer(signalSite())
	defer srv.Close()

	dir := t.TempDir()
	baseline := filepath.Join(dir, "baseline.txt")
	if err := os.WriteFile(baseline, []byte("WIDGET\ngizmo\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "1", "-sort", "signal", "-exclude", baseline, srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	got := out.String()
	// Case-insensitive: "WIDGET" in the baseline removes "widget".
	if strings.Contains(got, "widget") || strings.Contains(got, "gizmo") {
		t.Errorf("excluded words leaked into output:\n%s", got)
	}
	if !strings.Contains(got, "palletizer") {
		t.Errorf("non-excluded word palletizer should survive:\n%s", got)
	}
	if !strings.Contains(errb.String(), "excluded baseline") {
		t.Errorf("summary should note the baseline; got:\n%s", errb.String())
	}
}

func TestRunTopLimitsSignalOutput(t *testing.T) {
	srv := httptest.NewServer(signalSite())
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "1", "-sort", "signal", "-top", "1", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	if got := strings.TrimSpace(out.String()); got != "palletizer" {
		t.Errorf("-top 1 should keep only the top-ranked word; got:\n%s", got)
	}
}

func TestRunSignalMutateCuratesThenMutates(t *testing.T) {
	srv := httptest.NewServer(signalSite())
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(),
		[]string{"-depth", "1", "-sort", "signal", "-top", "1", "-mutate", "-years", "2024", srv.URL},
		&out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	got := out.String()
	lines := wordLines(got)
	// Only the single curated survivor (palletizer) is mutated — its base comes
	// first, followed by its variants.
	if lines[0] != "palletizer" {
		t.Errorf("curated base should lead the mutated output; got first line %q\n%s", lines[0], got)
	}
	for _, want := range []string{"palletizer", "Palletizer", "palletizer2024", "palletizer!", "palletizer123"} {
		if !strings.Contains(got, want) {
			t.Errorf("mutated output missing %q; got:\n%s", want, got)
		}
	}
	// Words that did not survive curation must not be mutated (or present).
	if strings.Contains(got, "widget") || strings.Contains(got, "gizmo") {
		t.Errorf("curate-then-mutate leaked a non-survivor:\n%s", got)
	}
}

func TestRunSummaryCountMatchesOutputWithTop(t *testing.T) {
	// The stderr "N words" count must equal the number of words actually
	// written, including in freq mode when -top caps the output.
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><body>alpha alpha alpha beta beta gamma delta epsilon</body></html>`)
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

func TestRunSignalHarvestsMetaKeywords(t *testing.T) {
	// "zephyrcodename" lives only in a meta keywords tag — never in the visible
	// body — so body-only harvesting (freq) misses it, while signal mode picks
	// it up as high-signal structural vocabulary.
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<html><head>`+
			`<meta name="keywords" content="zephyrcodename">`+
			`</head><body>widget widget gadget</body></html>`)
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var freqOut, freqErr strings.Builder
	if code := run(context.Background(), []string{"-depth", "0", srv.URL}, &freqOut, &freqErr); code != 0 {
		t.Fatalf("freq exit = %d; stderr:\n%s", code, freqErr.String())
	}
	if strings.Contains(freqOut.String(), "zephyrcodename") {
		t.Errorf("freq mode should not see the meta-only keyword; got:\n%s", freqOut.String())
	}

	var sigOut, sigErr strings.Builder
	if code := run(context.Background(), []string{"-depth", "0", "-sort", "signal", srv.URL}, &sigOut, &sigErr); code != 0 {
		t.Fatalf("signal exit = %d; stderr:\n%s", code, sigErr.String())
	}
	if !strings.Contains(sigOut.String(), "zephyrcodename") {
		t.Errorf("signal mode should harvest the meta keyword; got:\n%s", sigOut.String())
	}
}

// phraseSite serves a page where "Swift Sort" recurs (h1 + body) and the body
// also contains an all-stopword adjacency ("contact us"). It drives the phrase
// tests.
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
	// frequency sort it leads the file.
	if !strings.HasPrefix(ph, "swift sort\n") {
		t.Errorf("most frequent phrase should lead the phrases file; got:\n%s", ph)
	}
	// "contact us" is all-stopword and must be dropped.
	if strings.Contains(ph, "contact us") {
		t.Errorf("all-stopword phrase should be dropped; got:\n%s", ph)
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
