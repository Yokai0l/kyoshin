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
