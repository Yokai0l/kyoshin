package crawl

import "testing"

func TestParseScopeMode(t *testing.T) {
	cases := []struct {
		in      string
		want    ScopeMode
		wantErr bool
	}{
		{"domain", ScopeDomain, false},
		{"", ScopeDomain, false},
		{"subdomains", ScopeSubdomains, false},
		{"SubDomain", ScopeSubdomains, false},
		{"bogus", ScopeDomain, true},
	}
	for _, c := range cases {
		got, err := ParseScopeMode(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseScopeMode(%q): want error, got nil", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseScopeMode(%q): %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("ParseScopeMode(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestInScope(t *testing.T) {
	cases := []struct {
		name  string
		start string
		mode  ScopeMode
		url   string
		want  bool
	}{
		{"domain: same host", "http://www.example.com/", ScopeDomain, "http://www.example.com/x", true},
		{"domain: https same host", "http://www.example.com/", ScopeDomain, "https://www.example.com/x", true},
		{"domain: apex is a different host", "http://www.example.com/", ScopeDomain, "http://example.com/x", false},
		{"domain: subdomain excluded", "http://www.example.com/", ScopeDomain, "http://blog.example.com/x", false},
		{"domain: offsite", "http://www.example.com/", ScopeDomain, "http://evil.com/x", false},
		{"domain: other port, same host, in scope", "http://example.com/", ScopeDomain, "http://example.com:8080/x", true},

		{"subdomains: apex", "http://www.example.com/", ScopeSubdomains, "http://example.com/x", true},
		{"subdomains: sibling subdomain", "http://www.example.com/", ScopeSubdomains, "http://api.example.com/x", true},
		{"subdomains: self", "http://www.example.com/", ScopeSubdomains, "http://www.example.com/x", true},
		{"subdomains: offsite", "http://www.example.com/", ScopeSubdomains, "http://evil.com/x", false},
		{"subdomains: suffix trick", "http://example.com/", ScopeSubdomains, "http://example.com.evil.com/x", false},
		{"subdomains: lookalike apex", "http://example.com/", ScopeSubdomains, "http://notexample.com/x", false},

		{"etld+1: co.uk subdomain", "http://shop.example.co.uk/", ScopeSubdomains, "http://www.example.co.uk/x", true},
		{"etld+1: co.uk apex", "http://shop.example.co.uk/", ScopeSubdomains, "http://example.co.uk/x", true},
		{"etld+1: different co.uk org", "http://shop.example.co.uk/", ScopeSubdomains, "http://other.co.uk/x", false},

		{"non-http scheme dropped", "http://example.com/", ScopeDomain, "ftp://example.com/x", false},
	}
	for _, c := range cases {
		sc, err := newScope(c.start, c.mode)
		if err != nil {
			t.Fatalf("%s: newScope(%q): %v", c.name, c.start, err)
		}
		if got := sc.inScope(c.url); got != c.want {
			t.Errorf("%s: inScope(%q) = %v, want %v", c.name, c.url, got, c.want)
		}
	}
}

func TestResolveLink(t *testing.T) {
	base := mustURL(t, "http://example.com/dir/page.html")
	cases := []struct{ in, want string }{
		{"foo.html", "http://example.com/dir/foo.html"},
		{"/abs", "http://example.com/abs"},
		{"../up", "http://example.com/up"},
		{"https://other.com/x", "https://other.com/x"},
		{"  /trimmed  ", "http://example.com/trimmed"},
		{"page.html#frag", "http://example.com/dir/page.html"},
		{"mailto:a@b.com", ""},
		{"javascript:void(0)", ""},
		{"tel:+1234", ""},
		{"ftp://host/x", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := resolveLink(base, c.in); got != c.want {
			t.Errorf("resolveLink(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
