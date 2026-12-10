package output

import (
	"strings"
	"testing"
)

func render(t *testing.T, counts map[string]int, opts WordlistOptions) string {
	t.Helper()
	var b strings.Builder
	if _, err := WriteWordlist(&b, counts, opts); err != nil {
		t.Fatalf("WriteWordlist: %v", err)
	}
	return b.String()
}

func TestWriteWordlistFreq(t *testing.T) {
	counts := map[string]int{"alpha": 3, "beta": 1, "gamma": 2}
	if got, want := render(t, counts, WordlistOptions{}), "alpha\ngamma\nbeta\n"; got != want {
		t.Errorf("freq order = %q, want %q", got, want)
	}
}

func TestWriteWordlistFreqTiebreakAlpha(t *testing.T) {
	// apple and banana tie at 2, so they fall back to alphabetical order.
	counts := map[string]int{"banana": 2, "apple": 2, "cherry": 1}
	if got, want := render(t, counts, WordlistOptions{}), "apple\nbanana\ncherry\n"; got != want {
		t.Errorf("freq+tiebreak = %q, want %q", got, want)
	}
}

func TestWriteWordlistCount(t *testing.T) {
	counts := map[string]int{"alpha": 3, "beta": 1}
	if got, want := render(t, counts, WordlistOptions{Count: true}), "3 alpha\n1 beta\n"; got != want {
		t.Errorf("count format = %q, want %q", got, want)
	}
}

func TestWriteWordlistEmpty(t *testing.T) {
	if got := render(t, map[string]int{}, WordlistOptions{}); got != "" {
		t.Errorf("empty counts = %q, want empty string", got)
	}
}

func TestWriteWordlistExclude(t *testing.T) {
	counts := map[string]int{"alpha": 3, "beta": 2, "gamma": 1}
	// Exclusion is case-insensitive: "beta" drops "beta".
	opts := WordlistOptions{Exclude: map[string]bool{"beta": true}}
	if got, want := render(t, counts, opts), "alpha\ngamma\n"; got != want {
		t.Errorf("exclude = %q, want %q", got, want)
	}
}

func TestWriteWordlistLimit(t *testing.T) {
	counts := map[string]int{"alpha": 4, "beta": 3, "gamma": 2, "delta": 1}
	opts := WordlistOptions{Limit: 2}
	if got, want := render(t, counts, opts), "alpha\nbeta\n"; got != want {
		t.Errorf("limit = %q, want %q", got, want)
	}
}

func TestWriteWordlistLimitAfterExclude(t *testing.T) {
	// The limit counts words kept after exclusion, not before: excluding the
	// top word must not cost a slot, so two words still come through.
	counts := map[string]int{"alpha": 4, "beta": 3, "gamma": 2}
	opts := WordlistOptions{Exclude: map[string]bool{"alpha": true}, Limit: 2}
	if got, want := render(t, counts, opts), "beta\ngamma\n"; got != want {
		t.Errorf("limit-after-exclude = %q, want %q", got, want)
	}
}

func TestWriteOrderedPreservesOrder(t *testing.T) {
	// WriteOrdered must not re-sort: it writes the words as given, applies the
	// count prefix, and honours exclude/limit.
	words := []string{"zulu", "alpha", "mike"}
	counts := map[string]int{"zulu": 1, "alpha": 9, "mike": 5}
	var b strings.Builder
	opts := WordlistOptions{Count: true, Exclude: map[string]bool{"mike": true}}
	n, err := WriteOrdered(&b, words, counts, opts)
	if err != nil {
		t.Fatalf("WriteOrdered: %v", err)
	}
	if got, want := b.String(), "1 zulu\n9 alpha\n"; got != want {
		t.Errorf("ordered = %q, want %q", got, want)
	}
	if n != 2 {
		t.Errorf("written count = %d, want 2 (mike excluded)", n)
	}
}

func TestWriteEmailsSorted(t *testing.T) {
	var b strings.Builder
	if err := WriteEmails(&b, []string{"zed@x.test", "amy@x.test", "bob@x.test"}); err != nil {
		t.Fatal(err)
	}
	if got, want := b.String(), "amy@x.test\nbob@x.test\nzed@x.test\n"; got != want {
		t.Errorf("emails = %q, want %q", got, want)
	}
}

func TestWriteUsernamesSorted(t *testing.T) {
	var b strings.Builder
	if err := WriteUsernames(&b, []string{"jdoe", "admin", "jane.roe"}); err != nil {
		t.Fatal(err)
	}
	if got, want := b.String(), "admin\njane.roe\njdoe\n"; got != want {
		t.Errorf("usernames = %q, want %q", got, want)
	}
}
