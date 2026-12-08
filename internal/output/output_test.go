package output

import (
	"strings"
	"testing"
)

func render(t *testing.T, counts map[string]int, opts WordlistOptions) string {
	t.Helper()
	var b strings.Builder
	if err := WriteWordlist(&b, counts, opts); err != nil {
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
