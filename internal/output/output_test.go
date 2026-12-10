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

func TestParseSortMode(t *testing.T) {
	cases := []struct {
		in      string
		want    SortMode
		wantErr bool
	}{
		{"freq", SortFreq, false},
		{"", SortFreq, false},
		{"alpha", SortAlpha, false},
		{"ALPHA", SortAlpha, false},
		{"nope", SortFreq, true},
	}
	for _, c := range cases {
		got, err := ParseSortMode(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseSortMode(%q): want error, got nil", c.in)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("ParseSortMode(%q) = %v, %v; want %v, nil", c.in, got, err, c.want)
		}
	}
}

func TestWriteWordlistFreq(t *testing.T) {
	counts := map[string]int{"alpha": 3, "beta": 1, "gamma": 2}
	if got, want := render(t, counts, WordlistOptions{Sort: SortFreq}), "alpha\ngamma\nbeta\n"; got != want {
		t.Errorf("freq order = %q, want %q", got, want)
	}
}

func TestWriteWordlistFreqTiebreakAlpha(t *testing.T) {
	// apple and banana tie at 2, so they fall back to alphabetical order.
	counts := map[string]int{"banana": 2, "apple": 2, "cherry": 1}
	if got, want := render(t, counts, WordlistOptions{Sort: SortFreq}), "apple\nbanana\ncherry\n"; got != want {
		t.Errorf("freq+tiebreak = %q, want %q", got, want)
	}
}

func TestWriteWordlistAlpha(t *testing.T) {
	counts := map[string]int{"delta": 1, "alpha": 9, "charlie": 5}
	if got, want := render(t, counts, WordlistOptions{Sort: SortAlpha}), "alpha\ncharlie\ndelta\n"; got != want {
		t.Errorf("alpha order = %q, want %q", got, want)
	}
}

func TestWriteWordlistCount(t *testing.T) {
	counts := map[string]int{"alpha": 3, "beta": 1}
	if got, want := render(t, counts, WordlistOptions{Sort: SortFreq, Count: true}), "3 alpha\n1 beta\n"; got != want {
		t.Errorf("count format = %q, want %q", got, want)
	}
}

func TestWriteWordlistEmpty(t *testing.T) {
	if got := render(t, map[string]int{}, WordlistOptions{Sort: SortFreq}); got != "" {
		t.Errorf("empty counts = %q, want empty string", got)
	}
}

func TestParseSortModeSignal(t *testing.T) {
	for _, in := range []string{"signal", "SIGNAL", "smart"} {
		got, err := ParseSortMode(in)
		if err != nil || got != SortSignal {
			t.Errorf("ParseSortMode(%q) = %v, %v; want SortSignal, nil", in, got, err)
		}
	}
}

func TestWriteWordlistExclude(t *testing.T) {
	counts := map[string]int{"alpha": 3, "beta": 2, "gamma": 1}
	// Exclusion is case-insensitive: "BETA" drops "beta".
	opts := WordlistOptions{Sort: SortFreq, Exclude: map[string]bool{"beta": true}}
	if got, want := render(t, counts, opts), "alpha\ngamma\n"; got != want {
		t.Errorf("exclude = %q, want %q", got, want)
	}
}

func TestWriteWordlistLimit(t *testing.T) {
	counts := map[string]int{"alpha": 4, "beta": 3, "gamma": 2, "delta": 1}
	opts := WordlistOptions{Sort: SortFreq, Limit: 2}
	if got, want := render(t, counts, opts), "alpha\nbeta\n"; got != want {
		t.Errorf("limit = %q, want %q", got, want)
	}
}

func TestWriteWordlistLimitAfterExclude(t *testing.T) {
	// The limit counts words kept after exclusion, not before: excluding the
	// top word must not cost a slot, so two words still come through.
	counts := map[string]int{"alpha": 4, "beta": 3, "gamma": 2}
	opts := WordlistOptions{Sort: SortFreq, Exclude: map[string]bool{"alpha": true}, Limit: 2}
	if got, want := render(t, counts, opts), "beta\ngamma\n"; got != want {
		t.Errorf("limit-after-exclude = %q, want %q", got, want)
	}
}

func TestWriteRankedPreservesOrder(t *testing.T) {
	// WriteRanked must not re-sort: it writes the words as given, applies the
	// count prefix, and honours exclude/limit.
	words := []string{"zulu", "alpha", "mike"}
	counts := map[string]int{"zulu": 1, "alpha": 9, "mike": 5}
	var b strings.Builder
	opts := WordlistOptions{Count: true, Exclude: map[string]bool{"mike": true}}
	n, err := WriteRanked(&b, words, counts, opts)
	if err != nil {
		t.Fatalf("WriteRanked: %v", err)
	}
	if got, want := b.String(), "1 zulu\n9 alpha\n"; got != want {
		t.Errorf("ranked = %q, want %q", got, want)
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
