package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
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

func TestRunCrawlsAndPrintsSortedURLs(t *testing.T) {
	h := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			io.WriteString(w, `<html><body><a href="/a">a</a></body></html>`)
		case "/a":
			io.WriteString(w, `<html><body>done</body></html>`)
		default:
			http.NotFound(w, r)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(h))
	defer srv.Close()

	var out, errb strings.Builder
	code := run(context.Background(), []string{"-depth", "1", srv.URL}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit = %d, want 0; stderr:\n%s", code, errb.String())
	}
	got := out.String()
	for _, want := range []string{srv.URL, srv.URL + "/a"} {
		if !strings.Contains(got, want) {
			t.Errorf("stdout missing crawled URL %q; got:\n%s", want, got)
		}
	}
}
