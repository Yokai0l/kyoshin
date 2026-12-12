package robots

import (
	"context"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
)

func mustURL(t *testing.T, s string) *url.URL {
	t.Helper()
	u, err := url.Parse(s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return u
}

func TestCacheAppliesRules(t *testing.T) {
	fetch := func(_ context.Context, _ string) ([]byte, int, error) {
		return []byte("User-agent: *\nDisallow: /private/\n"), 200, nil
	}
	c := NewCache("kyoshin/0.3.0", fetch, nil)
	if c.Allowed(context.Background(), mustURL(t, "http://x.test/private/page")) {
		t.Error("/private/page should be disallowed")
	}
	if !c.Allowed(context.Background(), mustURL(t, "http://x.test/public")) {
		t.Error("/public should be allowed")
	}
}

func TestCacheMissingRobotsAllowsAll(t *testing.T) {
	for _, status := range []int{401, 403, 404, 410} {
		c := NewCache("bot", func(_ context.Context, _ string) ([]byte, int, error) {
			return nil, status, nil
		}, nil)
		if !c.Allowed(context.Background(), mustURL(t, "http://x.test/whatever")) {
			t.Errorf("status %d: expected allow-all", status)
		}
	}
}

func TestCacheFailsOpenOnErrorAndServerFailure(t *testing.T) {
	// A 5xx: we deliberately fail open (see DECISIONS.md).
	c := NewCache("bot", func(_ context.Context, _ string) ([]byte, int, error) {
		return nil, 503, nil
	}, nil)
	if !c.Allowed(context.Background(), mustURL(t, "http://x.test/x")) {
		t.Error("a 5xx should fail open (allow all)")
	}
	// A transport error: likewise allow all.
	c2 := NewCache("bot", func(_ context.Context, _ string) ([]byte, int, error) {
		return nil, 0, context.DeadlineExceeded
	}, nil)
	if !c2.Allowed(context.Background(), mustURL(t, "http://x.test/x")) {
		t.Error("a fetch error should fail open (allow all)")
	}
}

func TestCacheFetchesRobotsAtHostRootWithPort(t *testing.T) {
	var got string
	c := NewCache("bot", func(_ context.Context, robotsURL string) ([]byte, int, error) {
		got = robotsURL
		return nil, 404, nil
	}, nil)
	c.Allowed(context.Background(), mustURL(t, "http://x.test:8080/deep/path?q=1"))
	if want := "http://x.test:8080/robots.txt"; got != want {
		t.Errorf("robots URL = %q, want %q", got, want)
	}
}

func TestCacheNonASCIIDisallow(t *testing.T) {
	c := NewCache("bot", func(_ context.Context, _ string) ([]byte, int, error) {
		return []byte("User-agent: *\nDisallow: /会員/\n"), 200, nil
	}, nil)
	// A real URL with a non-ASCII path: pathForMatch percent-encodes it via
	// EscapedPath, and the (also non-ASCII) rule must still match end-to-end.
	if c.Allowed(context.Background(), mustURL(t, "http://shop.test/会員/login")) {
		t.Error("a non-ASCII Disallow should block the matching URL end-to-end")
	}
	if !c.Allowed(context.Background(), mustURL(t, "http://shop.test/public")) {
		t.Error("/public should be allowed")
	}
}

// TestCacheFetchesEachHostOnce drives many goroutines at two hosts at once and
// checks that each host's robots.txt is fetched exactly one time. Run with
// -race, it also exercises the per-host ready-channel synchronization.
func TestCacheFetchesEachHostOnce(t *testing.T) {
	var calls int64
	var mu sync.Mutex
	seen := map[string]int{}
	fetch := func(_ context.Context, robotsURL string) ([]byte, int, error) {
		atomic.AddInt64(&calls, 1)
		mu.Lock()
		seen[robotsURL]++
		mu.Unlock()
		return []byte("User-agent: *\nDisallow: /no\n"), 200, nil
	}
	c := NewCache("bot", fetch, nil)

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Allowed(context.Background(), mustURL(t, "http://a.test/page"))
			c.Allowed(context.Background(), mustURL(t, "http://b.test/page"))
		}()
	}
	wg.Wait()

	mu.Lock()
	defer mu.Unlock()
	if seen["http://a.test/robots.txt"] != 1 || seen["http://b.test/robots.txt"] != 1 {
		t.Errorf("each host's robots.txt should be fetched exactly once; got %v", seen)
	}
	if got := atomic.LoadInt64(&calls); got != 2 {
		t.Errorf("total robots fetches = %d, want 2 (one per host)", got)
	}
}
