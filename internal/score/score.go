// Package score ranks candidate words by how distinctive they are to the
// crawled site, rather than by raw frequency.
//
// A plain frequency dump buries the handful of site-specific terms actually
// worth cracking — product names, codenames, local jargon — under generic
// boilerplate that every off-the-shelf wordlist already contains. score pushes
// that boilerplate down two ways: it drops a built-in list of common/stop words
// outright, and it weights the rest by TF-IDF across the crawled pages, so a
// word that appears on every page (navigation, footer, legal text) scores far
// below one concentrated on just a few. Tokens from high-signal places (title,
// meta tags, headings, image alt text, the URL slug) earn an extra boost.
//
// The model is built entirely from the crawl itself — there is no external
// corpus to ship or download — which keeps cobweb a single self-contained
// binary. The trade-off is that "distinctive" means distinctive relative to the
// rest of this site, not to general English; use -exclude with a baseline list
// (e.g. rockyou) to subtract words a generic wordlist would already cover.
package score

import (
	_ "embed"
	"math"
	"sort"
	"strings"
)

// signalBoost is the extra weight a word earns for appearing in a high-signal
// place (title, meta, heading, image alt, URL slug): its score is multiplied by
// 1 + signalBoost. 1.0 — i.e. double — reflects that such words are markedly
// more likely to be the org-specific terms we are after.
const signalBoost = 1.0

//go:embed stopwords.txt
var stopwordsData string

// stopwords is the built-in common-word set, loaded once from the embedded
// stopwords.txt. Everything is lowercased, so lookups are case-insensitive.
var stopwords = parseStopwords(stopwordsData)

func parseStopwords(data string) map[string]struct{} {
	m := make(map[string]struct{})
	for _, line := range strings.Split(data, "\n") {
		w := strings.ToLower(strings.TrimSpace(line))
		if w == "" || strings.HasPrefix(w, "#") {
			continue
		}
		m[w] = struct{}{}
	}
	return m
}

// IsStopword reports whether w is in the built-in common-word list, compared
// case-insensitively.
func IsStopword(w string) bool {
	_, ok := stopwords[strings.ToLower(w)]
	return ok
}

// Scored is one ranked candidate word.
type Scored struct {
	Word  string
	Count int     // total occurrences across the crawl (term frequency)
	Score float64 // distinctiveness; higher means more site-specific
}

// Ranker accumulates a TF-IDF-style model across crawled pages and ranks the
// candidate words by distinctiveness. Feed it one AddDocument call per page,
// then call Rank. It is not safe for concurrent use: cobweb's coordinator hands
// pages to it serially, after the crawl, so no locking is needed.
type Ranker struct {
	tf    map[string]int // total term frequency across all documents
	df    map[string]int // document frequency: number of documents containing the word
	boost map[string]int // number of high-signal occurrences (title/meta/heading/slug)
	ndocs int
}

// NewRanker returns an empty Ranker.
func NewRanker() *Ranker {
	return &Ranker{
		tf:    make(map[string]int),
		df:    make(map[string]int),
		boost: make(map[string]int),
	}
}

// AddDocument folds one page into the model. words are the page's filtered body
// tokens, with repeats kept so term frequency is accurate; signal are tokens
// from high-signal places (title, meta, headings, image alt, URL slug) that
// earn a ranking boost. A word counts toward document frequency once per page
// no matter how often it repeats.
func (r *Ranker) AddDocument(words, signal []string) {
	r.ndocs++
	seen := make(map[string]struct{}, len(words)+len(signal))
	note := func(w string) {
		r.tf[w]++
		if _, ok := seen[w]; !ok {
			seen[w] = struct{}{}
			r.df[w]++
		}
	}
	for _, w := range words {
		note(w)
	}
	for _, w := range signal {
		note(w)
		r.boost[w]++
	}
}

// Rank returns the candidate words ordered by distinctiveness, highest first,
// with built-in stopwords removed. Ties break by descending count, then
// alphabetically, so the order is deterministic.
func (r *Ranker) Rank() []Scored {
	n := float64(r.ndocs)
	out := make([]Scored, 0, len(r.tf))
	for w, tf := range r.tf {
		if IsStopword(w) {
			continue
		}
		// Smoothed IDF: a word on every page (df == ndocs) tends to 1, a rare
		// word scores higher, and a single-page crawl gives every word idf == 1
		// so the ranking falls back to term frequency.
		idf := math.Log((n+1)/(float64(r.df[w])+1)) + 1
		// Sublinear term frequency so sheer repetition cannot dominate.
		tfWeight := 1 + math.Log(float64(tf))
		s := tfWeight * idf
		if r.boost[w] > 0 {
			s *= 1 + signalBoost
		}
		out = append(out, Scored{Word: w, Count: tf, Score: s})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Word < out[j].Word
	})
	return out
}
