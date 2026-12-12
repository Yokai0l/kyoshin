// output.go writes kyoshin's results — the wordlist, the collected emails and
// usernames — to an io.Writer (stdout or a file). The wordlist is always
// ordered by descending frequency (with an alphabetical tiebreak so output is
// deterministic); cmd decides what the list contains. Keeping the formatting
// here lets it be unit-tested in one place and keeps cmd thin.
//
// Output contract (depended on by downstream crackers such as hashcat and John,
// and locked by a golden test in cmd/kyoshin): the default wordlist is UTF-8,
// uses LF line endings on every platform, carries exactly one token per line
// with no surrounding whitespace and no blank lines, and is de-duplicated. The
// -count inspection mode (a "<freq> <word>" prefix) is the one documented
// exception and is not meant for piping.
package output

import (
	"bufio"
	"fmt"
	"io"
	"sort"
	"strings"
)

// WordlistOptions controls how the wordlist is rendered and filtered.
type WordlistOptions struct {
	Count   bool            // prefix each line with the word's frequency ("12 word")
	Exclude map[string]bool // drop words whose lowercase form is a key (e.g. a baseline list); nil means none
	Limit   int             // keep at most this many words after ordering and exclusion; 0 means all
}

// WriteWordlist writes counts to w, one word per line, ordered by descending
// frequency (alphabetical tiebreak), after dropping excluded words and capping
// to opts.Limit. With opts.Count each line is "<freq> <word>" (for inspection,
// not piping). It returns the number of words actually written.
func WriteWordlist(w io.Writer, counts map[string]int, opts WordlistOptions) (int, error) {
	words := make([]string, 0, len(counts))
	for word := range counts {
		words = append(words, word)
	}
	sort.Slice(words, func(i, j int) bool {
		if counts[words[i]] != counts[words[j]] {
			return counts[words[i]] > counts[words[j]] // higher frequency first
		}
		return words[i] < words[j] // alphabetical tiebreak
	})
	return writeWords(w, words, counts, opts)
}

// WriteOrdered writes words to w in the order given (e.g. a curated-then-mutated
// list from cmd), applying the same exclude/limit/count rules as WriteWordlist,
// and returns the number of words actually written. counts supplies the
// frequency shown with opts.Count.
func WriteOrdered(w io.Writer, words []string, counts map[string]int, opts WordlistOptions) (int, error) {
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
