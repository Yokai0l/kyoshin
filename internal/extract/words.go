// words.go implements wordlist-candidate extraction: turning a page's visible
// text into a frequency count of candidate words under a set of filters.
package extract

import (
	"strings"
	"unicode"
)

// Options controls tokenization and filtering of candidate words.
type Options struct {
	Min         int  // minimum word length in runes; < 1 means no minimum
	Max         int  // maximum word length in runes; 0 means no maximum
	Lower       bool // lowercase every word (so "Acme" and "acme" merge)
	WithNumbers bool // keep tokens containing digits; the default (false) drops them
}

// isApostrophe reports whether r is an apostrophe allowed inside a word: the
// ASCII ' and the typographic right single quote (U+2019) that most CMSes emit.
func isApostrophe(r rune) bool {
	return r == '\'' || r == '’'
}

// isWordRune reports whether r can be part of a raw token: a letter, a digit,
// or an apostrophe. Apostrophes are trimmed from a token's edges afterwards, so
// only *internal* apostrophes survive (don't, O'Brien, rock'n'roll).
func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || isApostrophe(r)
}

// Tokenize splits text into raw candidate tokens: maximal runs of letters,
// digits and apostrophes, with leading and trailing apostrophes trimmed. It
// does no case folding and no filtering — tokens keep their original case and
// may contain digits; Filter decides what to drop.
func Tokenize(text string) []string {
	var tokens []string
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		tok := strings.Trim(b.String(), "'’")
		b.Reset()
		if tok != "" {
			tokens = append(tokens, tok)
		}
	}
	for _, r := range text {
		if isWordRune(r) {
			b.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

// containsDigit reports whether s contains any digit rune.
func containsDigit(s string) bool {
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

// runeLen counts runes, so a multi-byte letter counts as one character.
func runeLen(s string) int {
	n := 0
	for range s {
		n++
	}
	return n
}

// keep reports whether a token (already case-folded, if requested) passes the
// digit and length filters.
func (o Options) keep(tok string) bool {
	if !o.WithNumbers && containsDigit(tok) {
		return false
	}
	n := runeLen(tok)
	if o.Min > 0 && n < o.Min {
		return false
	}
	if o.Max > 0 && n > o.Max {
		return false
	}
	return true
}

// Filter tokenizes text and returns the accepted words, in page order and with
// repeats preserved so a caller can count frequency. Case folding (Lower) is
// applied before the digit and length filters.
func Filter(text string, o Options) []string {
	raw := Tokenize(text)
	out := make([]string, 0, len(raw))
	for _, tok := range raw {
		if o.Lower {
			tok = strings.ToLower(tok)
		}
		if o.keep(tok) {
			out = append(out, tok)
		}
	}
	return out
}

// Counter accumulates word frequencies across many pages under one set of
// Options. It is the bridge between the crawler (which yields page text) and
// the output stage (which will sort and write the wordlist in stage 5.4).
type Counter struct {
	opts   Options
	counts map[string]int
}

// NewCounter returns a Counter that applies opts to every text added.
func NewCounter(opts Options) *Counter {
	return &Counter{opts: opts, counts: make(map[string]int)}
}

// Add tokenizes and filters text and folds the surviving words into the count.
func (c *Counter) Add(text string) {
	for _, w := range Filter(text, c.opts) {
		c.counts[w]++
	}
}

// Counts returns the accumulated word -> frequency map. The map is the
// Counter's own; callers should treat it as read-only.
func (c *Counter) Counts() map[string]int {
	return c.counts
}

// Total returns the number of distinct words counted.
func (c *Counter) Total() int {
	return len(c.counts)
}
