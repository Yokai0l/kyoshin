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

// Guard against the embed silently failing: the common list alone is ~9.9k.
func TestListIsSubstantial(t *testing.T) {
	if n := Size(); n < 5000 {
		t.Errorf("blocklist Size() = %d, want >= 5000 (did common.txt embed?)", n)
	}
}
