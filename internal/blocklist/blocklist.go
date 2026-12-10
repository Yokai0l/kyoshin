// Package blocklist holds the built-in blocklists used to strip generic words
// from a crawled wordlist. Two embedded lists are unioned: a large
// common-English frequency list (google-10000-english) and a small set of
// web-chrome and asset terms (stopwords.txt) that are not always frequent
// English but are still site boilerplate (nav, footer, "aspx", "woff", ...).
//
// A word in either list is dropped, so what survives is the vocabulary that is
// specific to the crawled site — brand, product, place and jargon terms — which
// is exactly the material a targeted password wordlist wants. Coined words
// (e.g. a product name) appear in no list and therefore always survive.
package blocklist

import (
	"bufio"
	_ "embed"
	"strings"
)

//go:embed common.txt
var commonData string

//go:embed stopwords.txt
var stopwordData string

// blocked is the lowercased union of both embedded lists, built once at startup.
var blocked = buildSet(commonData, stopwordData)

// stopwords is the small set alone (function words + web chrome), used by
// IsStopword. It is kept separate from blocked so phrase extraction can drop
// all-function-word groups ("of the") while keeping multi-word terms whose
// parts are common nouns ("cold chain", "zephyr falls") — those parts are in
// the large common list but not in this small one.
var stopwords = buildSet(stopwordData)

// buildSet parses the embedded lists into a lookup set. Blank lines and lines
// beginning with '#' (comments/attribution headers) are ignored; every other
// line is trimmed and lowercased.
func buildSet(sources ...string) map[string]struct{} {
	set := make(map[string]struct{}, 10240)
	for _, src := range sources {
		sc := bufio.NewScanner(strings.NewReader(src))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			set[strings.ToLower(line)] = struct{}{}
		}
	}
	return set
}

// Blocked reports whether word is a generic word that should be dropped from
// the wordlist. The comparison is case-insensitive.
func Blocked(word string) bool {
	_, ok := blocked[strings.ToLower(word)]
	return ok
}

// IsStopword reports whether word is in the small function-word / web-chrome
// set only (not the large common-English list). Phrase extraction uses it to
// drop groups made entirely of function words. The comparison is
// case-insensitive.
func IsStopword(word string) bool {
	_, ok := stopwords[strings.ToLower(word)]
	return ok
}

// Size returns the number of distinct blocked words. It exists for diagnostics
// and to let tests confirm the embedded lists actually loaded.
func Size() int { return len(blocked) }
