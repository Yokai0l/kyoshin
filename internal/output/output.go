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
	// SortSignal orders by distinctiveness (see internal/score). WriteWordlist
	// cannot compute it from a bare frequency map, so callers using this mode
	// rank with internal/score and write the result with WriteRanked.
	SortSignal
)

func (m SortMode) String() string {
	switch m {
	case SortFreq:
		return "freq"
	case SortAlpha:
		return "alpha"
	case SortSignal:
		return "signal"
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
	case "signal", "smart":
		return SortSignal, nil
	default:
		return SortFreq, fmt.Errorf("unknown sort %q (want \"freq\", \"alpha\" or \"signal\")", s)
	}
}

// WordlistOptions controls how the wordlist is rendered and filtered.
type WordlistOptions struct {
	Sort    SortMode
	Count   bool            // prefix each line with the word's frequency ("12 word")
	Exclude map[string]bool // drop words whose lowercase form is a key (e.g. a baseline list); nil means none
	Limit   int             // keep at most this many words after ordering and exclusion; 0 means all
}

// WriteWordlist writes counts to w, one word per line, ordered per opts.Sort
// (freq or alpha), after dropping excluded words and capping to opts.Limit.
// With opts.Count each line is "<freq> <word>" (for inspection, not piping). It
// returns the number of words actually written (post-exclusion, post-limit).
// SortSignal is not handled here — rank with internal/score and use WriteRanked.
func WriteWordlist(w io.Writer, counts map[string]int, opts WordlistOptions) (int, error) {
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
	words := make([]string, len(items))
	for i, it := range items {
		words[i] = it.word
	}
	return writeWords(w, words, counts, opts)
}

// WriteRanked writes words to w in the given order (as produced by a ranker),
// applying the same exclusion, limit and count-prefix rules as WriteWordlist,
// and returns the number of words actually written. counts supplies the
// frequency shown with opts.Count.
func WriteRanked(w io.Writer, words []string, counts map[string]int, opts WordlistOptions) (int, error) {
	return writeWords(w, words, counts, opts)
}

// writeWords writes the already-ordered words to w, skipping any whose lowercase
// form is in opts.Exclude, stopping once opts.Limit words have been written
// (0 = no limit), and prefixing the frequency from counts when opts.Count. It
// returns the number of words written.
func writeWords(w io.Writer, words []string, counts map[string]int, opts WordlistOptions) (int, error) {
	bw := bufio.NewWriter(w)
	written := 0
	for _, word := range words {
		if opts.Exclude != nil && opts.Exclude[strings.ToLower(word)] {
			continue
		}
		if opts.Limit > 0 && written >= opts.Limit {
			break
		}
		var err error
		if opts.Count {
			_, err = fmt.Fprintf(bw, "%d %s\n", counts[word], word)
		} else {
			_, err = fmt.Fprintln(bw, word)
		}
		if err != nil {
			return written, err
		}
		written++
	}
	return written, bw.Flush()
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
