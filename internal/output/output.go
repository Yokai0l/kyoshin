// output.go writes cobweb's results — the wordlist and the collected emails —
// to an io.Writer (stdout or a file). It owns ordering (frequency or
// alphabetical) and the optional frequency-prefixed format, so cmd stays thin
// and the formatting is unit-tested in one place.
package output

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strings"
)

// SortMode controls the order of the wordlist.
type SortMode int

const (
	// SortFreq orders by descending frequency, with an alphabetical tiebreak so
	// the output is deterministic even when words share a count.
	SortFreq SortMode = iota
	// SortAlpha orders alphabetically.
	SortAlpha
)

func (m SortMode) String() string {
	switch m {
	case SortFreq:
		return "freq"
	case SortAlpha:
		return "alpha"
	default:
		return "unknown"
	}
}

// ParseSortMode maps a -sort flag value to a SortMode.
func ParseSortMode(s string) (SortMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "freq":
		return SortFreq, nil
	case "alpha", "alphabetical":
		return SortAlpha, nil
	default:
		return SortFreq, fmt.Errorf("unknown sort %q (want \"freq\" or \"alpha\")", s)
	}
}

// WordlistOptions controls how WriteWordlist renders the words.
type WordlistOptions struct {
	Sort  SortMode
	Count bool // prefix each line with the word's frequency ("12 word")
}

// WriteWordlist writes counts to w, one word per line, ordered per opts. With
// opts.Count each line is "<freq> <word>" (for inspection, not for piping).
func WriteWordlist(w io.Writer, counts map[string]int, opts WordlistOptions) error {
	type wordCount struct {
		word string
		n    int
	}
	items := make([]wordCount, 0, len(counts))
	for word, n := range counts {
		items = append(items, wordCount{word, n})
	}
	sort.Slice(items, func(i, j int) bool {
		if opts.Sort == SortFreq && items[i].n != items[j].n {
			return items[i].n > items[j].n // higher frequency first
		}
		return items[i].word < items[j].word // alphabetical (and freq tiebreak)
	})

	bw := bufio.NewWriter(w)
	for _, it := range items {
		var err error
		if opts.Count {
			_, err = fmt.Fprintf(bw, "%d %s\n", it.n, it.word)
		} else {
			_, err = fmt.Fprintln(bw, it.word)
		}
		if err != nil {
			return err
		}
	}
	return bw.Flush()
}

// WriteEmails writes the addresses to w, one per line, sorted for stable output.
// The input is assumed already de-duplicated (see extract.EmailSet).
func WriteEmails(w io.Writer, emails []string) error { return writeSortedLines(w, emails) }

// WriteUsernames writes candidate usernames to w, one per line, sorted for
// stable output. The input is assumed already de-duplicated (see
// extract.UsernameSet).
func WriteUsernames(w io.Writer, usernames []string) error {
	return writeSortedLines(w, usernames)
}

// writeSortedLines writes lines to w, one per line, in ascending sorted order.
func writeSortedLines(w io.Writer, lines []string) error {
	sorted := append([]string(nil), lines...)
	sort.Strings(sorted)
	bw := bufio.NewWriter(w)
	for _, s := range sorted {
		if _, err := fmt.Fprintln(bw, s); err != nil {
			return err
		}
	}
	return bw.Flush()
}
