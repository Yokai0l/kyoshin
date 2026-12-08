// mutate.go implements the optional -mutate transformations: it expands a
// wordlist by appending a year range, applying basic leetspeak, capitalizing
// the first letter, and appending common suffixes. Each transformation is
// applied independently to the base word (no combinations) — this is a
// convenience, not a rule engine. hashcat and John do candidate mutation far
// better; the wordlist is meant to pipe into them. See DECISIONS.md and README.
package mutate

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Year bounds for -years. Every endpoint must be a plausible year in
// [minYear, maxYear], and a single range may span at most maxYearSpan years.
// Bounding the endpoints is also what keeps the span check overflow-safe (both
// ends stay small ints), so a typo like "1-999999" cannot blow up memory.
const (
	maxYearSpan = 200
	minYear     = 0
	maxYear     = 9999
)

// DefaultSuffixes are the common password tails appended when mutating.
var DefaultSuffixes = []string{"!", "123"}

// Options configures Expand. When cmd builds it for -mutate the booleans are
// true, Suffixes is DefaultSuffixes, and Years is the parsed -years list.
type Options struct {
	Years      []int    // years appended as suffixes (acme -> acme2024)
	Leet       bool     // add a basic-leetspeak variant (a@ o0 e3 s$)
	Capitalize bool     // add a first-letter-capitalized variant
	Suffixes   []string // literal suffixes appended (e.g. "!", "123")
}

// leetReplacer performs the basic leetspeak substitutions, case-insensitively.
var leetReplacer = strings.NewReplacer(
	"a", "@", "A", "@",
	"o", "0", "O", "0",
	"e", "3", "E", "3",
	"s", "$", "S", "$",
)

// Leet returns word with the basic leetspeak substitutions applied.
func Leet(word string) string { return leetReplacer.Replace(word) }

// Capitalize returns word with its first rune upper-cased and the rest
// unchanged. An empty string is returned unchanged.
func Capitalize(word string) string {
	if word == "" {
		return ""
	}
	r, size := utf8.DecodeRuneInString(word)
	return string(unicode.ToUpper(r)) + word[size:]
}

// Variants returns the mutated forms of word under opts, including word itself,
// de-duplicated and in a stable order. An empty word yields nothing.
func Variants(word string, opts Options) []string {
	if word == "" {
		return nil
	}
	out := []string{word}
	if opts.Capitalize {
		out = append(out, Capitalize(word))
	}
	if opts.Leet {
		out = append(out, Leet(word))
	}
	for _, y := range opts.Years {
		out = append(out, word+strconv.Itoa(y))
	}
	for _, suf := range opts.Suffixes {
		out = append(out, word+suf)
	}
	return dedupe(out)
}

// Expand applies the mutations to every word in counts and returns a new
// frequency map of base words and their variants. A variant inherits the
// frequency of the base word it came from; when several base words yield the
// same variant, the highest of their frequencies wins (max, not sum), so a
// variant never outranks its most common source. counts is not modified.
func Expand(counts map[string]int, opts Options) map[string]int {
	out := make(map[string]int, len(counts)*(len(opts.Suffixes)+len(opts.Years)+3))
	for word, n := range counts {
		for _, v := range Variants(word, opts) {
			if n > out[v] {
				out[v] = n
			}
		}
	}
	return out
}

// ParseYears parses a -years value into a sorted, de-duplicated list of years.
// It accepts comma-separated items, each either a single year ("2024") or an
// inclusive range ("2019-2024"; low and high may be given in either order). An
// empty string yields no years. Every endpoint must be a plausible year in
// [minYear, maxYear], and a single range may span at most maxYearSpan years.
func ParseYears(s string) ([]int, error) {
	set := make(map[int]struct{})
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if lo, hi, ok := strings.Cut(part, "-"); ok {
			a, err1 := strconv.Atoi(strings.TrimSpace(lo))
			b, err2 := strconv.Atoi(strings.TrimSpace(hi))
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("bad year range %q", part)
			}
			if a > b {
				a, b = b, a
			}
			if a < minYear || b > maxYear {
				return nil, fmt.Errorf("year range %q out of range (%d-%d)", part, minYear, maxYear)
			}
			if b-a > maxYearSpan {
				return nil, fmt.Errorf("year range %q too wide (max %d years)", part, maxYearSpan)
			}
			for y := a; y <= b; y++ {
				set[y] = struct{}{}
			}
		} else {
			y, err := strconv.Atoi(part)
			if err != nil {
				return nil, fmt.Errorf("bad year %q", part)
			}
			if y < minYear || y > maxYear {
				return nil, fmt.Errorf("year %q out of range (%d-%d)", part, minYear, maxYear)
			}
			set[y] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil, nil
	}
	years := make([]int, 0, len(set))
	for y := range set {
		years = append(years, y)
	}
	sort.Ints(years)
	return years, nil
}

// dedupe returns in with duplicates removed, preserving first-seen order.
func dedupe(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
