// phrases.go implements multi-word phrase (n-gram) extraction: runs of N
// consecutive words from a page's visible text. People base passwords on
// multi-word terms too — product names, taglines, team names ("Swift Sort",
// "Palletizer Robotics") — which a single-word wordlist splits apart; a cracker
// can then concatenate or re-case them ("swiftsort", "SwiftSort2024!").
//
// Phrases are a separate output stream: they never enter the single-word
// wordlist, so the piped stdout stays clean (see cmd and README).
package extract

import "strings"

// PhraseOptions configures phrase extraction. N is the number of words per
// phrase and must be >= 2 (N < 2 yields no phrases — that is just the wordlist).
// Lower folds each word to lower case before the phrase is formed.
type PhraseOptions struct {
	N     int
	Lower bool
}

// PhraseCounter accumulates phrase frequencies across pages.
//
// Phrases are formed only from consecutive words within a single text run — the
// crawler separates text nodes with newlines, so splitting on them keeps a
// phrase from bridging two unrelated elements (a footer's last word and the
// next block's first). The trade-off is that a phrase split by an inline tag
// (<p>Visit <a>SwiftSort</a></p>) is not captured; avoiding cross-element junk
// is worth more than catching those.
//
// The optional keep predicate decides which phrases to count; cmd uses it to
// drop groups whose first or last word is a function word ("the swift",
// "team at"). A nil predicate counts every phrase. PhraseCounter is not safe
// for concurrent use — the crawler adds pages to it serially, after the crawl.
type PhraseCounter struct {
	opts   PhraseOptions
	keep   func(words []string) bool
	counts map[string]int
}

// NewPhraseCounter returns a PhraseCounter for the given options and optional
// keep predicate (nil keeps all phrases).
func NewPhraseCounter(opts PhraseOptions, keep func(words []string) bool) *PhraseCounter {
	return &PhraseCounter{opts: opts, keep: keep, counts: make(map[string]int)}
}

// Add extracts phrases from text and folds them into the count. Words are
// split with the shared Tokenize (optionally lower-cased), then grouped into
// every window of N consecutive words within each text run. Unlike the
// single-word wordlist, phrases deliberately skip the -min/-max/-with-numbers
// Filter: a phrase like "launch 2024" is prime seed material, so digits and
// short tokens are kept inside a group.
func (c *PhraseCounter) Add(text string) {
	if c.opts.N < 2 {
		return
	}
	for _, run := range strings.Split(text, "\n") {
		toks := Tokenize(run)
		if c.opts.Lower {
			for i := range toks {
				toks[i] = strings.ToLower(toks[i])
			}
		}
		for i := 0; i+c.opts.N <= len(toks); i++ {
			// Three-index slice caps the window at N so an appending keep
			// predicate can't scribble into the shared toks backing array.
			group := toks[i : i+c.opts.N : i+c.opts.N]
			if c.keep != nil && !c.keep(group) {
				continue
			}
			c.counts[strings.Join(group, " ")]++
		}
	}
}

// Counts returns the accumulated phrase -> frequency map. The map is the
// Counter's own; callers should treat it as read-only.
func (c *PhraseCounter) Counts() map[string]int {
	return c.counts
}
