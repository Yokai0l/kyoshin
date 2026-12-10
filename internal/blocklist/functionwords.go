package blocklist

import "strings"

// functionWordList is the source for functionWords: a compact, whitespace-
// separated literal (articles, prepositions, conjunctions, pronouns and
// auxiliaries). Unlike the embedded one-word-per-line files it is split on
// whitespace, so related words can share a line for readability.
const functionWordList = `
a an the
and or but nor so yet
of to for in on at by with from as into onto upon about above below under over between through before after during without within out up down off near per via
i me my mine we us our ours you your yours he him his she her hers it its they them their theirs
this that these those who whom whose which what
all any some more most each every either neither such same
is am are was were be been being do does did have has had having will would shall should can could may might must
not no if than then there here
`

// functionWords is a small, curated set of pure grammatical words, used to trim
// the edges of multi-word phrases (see cmd's phraseKeep): a phrase that begins
// or ends with one of these is padding ("the swift", "team at", "contact us"),
// while the useful terms have content words at both ends ("cold chain",
// "swift sort").
//
// It is deliberately NOT the big common-words blocklist, nor even the smaller
// web-chrome stopword list — those contain content words like "sort", "home"
// and "contact" that are perfectly good at the edge of an org-specific phrase.
// This list holds only words that are grammatical glue in every context.
var functionWords = splitFields(functionWordList)

// splitFields parses a whitespace-separated word list into a lookup set,
// lowercasing each token.
func splitFields(s string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, w := range strings.Fields(s) {
		set[strings.ToLower(w)] = struct{}{}
	}
	return set
}

// IsFunctionWord reports whether w is a pure grammatical function word, matched
// case-insensitively. See functionWords.
func IsFunctionWord(w string) bool {
	_, ok := functionWords[strings.ToLower(w)]
	return ok
}
