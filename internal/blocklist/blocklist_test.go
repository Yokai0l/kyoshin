package blocklist

import "testing"

// Generic words — function words, filler verbs/nouns, and URL/slug noise — must
// be dropped. These are the terms that cluttered the old ranked output.
func TestBlocksCommonWords(t *testing.T) {
	for _, w := range []string{
		"the", "and", "our", "every", "day", "home",
		"founded", "engineers", "builds", "build", "join", "stay",
		"example", "index", "careers",
	} {
		if !Blocked(w) {
			t.Errorf("Blocked(%q) = false, want true (generic word)", w)
		}
	}
}

// Site-specific seeds — coined brand/product names and low-frequency jargon —
// must survive. These are the whole point of the tool.
func TestKeepsDistinctiveWords(t *testing.T) {
	for _, w := range []string{
		"swiftsort", "palletizing", "conveyor", "robotics",
		"zephyr", "palisade", "servo", "pallet", "refrigerated",
	} {
		if Blocked(w) {
			t.Errorf("Blocked(%q) = true, want false (site-specific seed)", w)
		}
	}
}

func TestBlockedIsCaseInsensitive(t *testing.T) {
	for _, w := range []string{"THE", "The", "tHe"} {
		if !Blocked(w) {
			t.Errorf("Blocked(%q) = false, want true (case-insensitive)", w)
		}
	}
}

// Web-chrome and asset terms come from the small stopwords list and are not all
// frequent English, so they exercise the second embedded source.
func TestWebChromeAndAssetsBlocked(t *testing.T) {
	for _, w := range []string{"footer", "aspx", "woff", "svg"} {
		if !Blocked(w) {
			t.Errorf("Blocked(%q) = false, want true (web/asset noise)", w)
		}
	}
}

// IsStopword must use only the SMALL function-word/web-chrome set, so that
// phrase parts which are common nouns ("cold", "chain") are NOT treated as
// stopwords even though they are in the large common list. Otherwise phrase
// extraction would discard distinctive multi-word terms like "cold chain".
func TestIsStopwordUsesSmallSetOnly(t *testing.T) {
	// Function words / chrome: stopwords.
	for _, w := range []string{"the", "of", "us", "contact", "sort", "footer"} {
		if !IsStopword(w) {
			t.Errorf("IsStopword(%q) = false, want true", w)
		}
	}
	// Common nouns that are Blocked (in the big list) but must NOT be stopwords,
	// so phrases keep them.
	for _, w := range []string{"cold", "chain", "warehouse", "logistics"} {
		if IsStopword(w) {
			t.Errorf("IsStopword(%q) = true, want false (would kill phrases)", w)
		}
		if !Blocked(w) {
			t.Errorf("precondition: Blocked(%q) should be true for this test to be meaningful", w)
		}
	}
}

// Guard against the embed silently failing: the common list alone is ~9.9k.
func TestListIsSubstantial(t *testing.T) {
	if n := Size(); n < 5000 {
		t.Errorf("blocklist Size() = %d, want >= 5000 (did common.txt embed?)", n)
	}
}

func TestIsFunctionWord(t *testing.T) {
	// Pure grammatical glue is a function word (case-insensitive).
	for _, w := range []string{"the", "The", "of", "at", "and", "on", "with", "they", "would"} {
		if !IsFunctionWord(w) {
			t.Errorf("IsFunctionWord(%q) = false, want true", w)
		}
	}
	// Content and web-chrome words are NOT function words — even ones that are in
	// the big blocklist or the stopword set — so they can anchor a phrase edge.
	for _, w := range []string{"sort", "home", "contact", "cold", "chain", "swiftsort", "palletizing"} {
		if IsFunctionWord(w) {
			t.Errorf("IsFunctionWord(%q) = true, want false", w)
		}
	}
}
