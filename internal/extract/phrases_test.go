package extract

import "testing"

func phraseSet(c *PhraseCounter) map[string]int { return c.Counts() }

// A keep predicate that appends to its argument must not corrupt later windows:
// the window is handed out as a capacity-capped slice, so an append reallocates
// instead of writing into the shared token backing array.
func TestPhrasesKeepPredicateCannotCorruptWindow(t *testing.T) {
	c := NewPhraseCounter(PhraseOptions{N: 2}, func(words []string) bool {
		_ = append(words, "SENTINEL") // hostile: tries to scribble past the window
		return true
	})
	c.Add("alpha beta gamma delta")
	got := phraseSet(c)
	for _, want := range []string{"alpha beta", "beta gamma", "gamma delta"} {
		if got[want] != 1 {
			t.Errorf("phrase %q count = %d, want 1; append-happy predicate corrupted windows: %v", want, got[want], got)
		}
	}
	if len(got) != 3 {
		t.Errorf("got %d distinct phrases, want 3: %v", len(got), got)
	}
}

func TestPhrasesBigrams(t *testing.T) {
	c := NewPhraseCounter(PhraseOptions{N: 2}, nil)
	c.Add("swift sort gantry")
	got := phraseSet(c)
	for _, want := range []string{"swift sort", "sort gantry"} {
		if got[want] != 1 {
			t.Errorf("phrase %q count = %d, want 1; all: %v", want, got[want], got)
		}
	}
	if len(got) != 2 {
		t.Errorf("want 2 bigrams, got %d: %v", len(got), got)
	}
}

func TestPhrasesTrigrams(t *testing.T) {
	c := NewPhraseCounter(PhraseOptions{N: 3}, nil)
	c.Add("alpha beta gamma delta")
	got := phraseSet(c)
	for _, want := range []string{"alpha beta gamma", "beta gamma delta"} {
		if got[want] != 1 {
			t.Errorf("phrase %q missing; all: %v", want, got)
		}
	}
	if len(got) != 2 {
		t.Errorf("want 2 trigrams, got %d: %v", len(got), got)
	}
}

func TestPhrasesRespectRunBoundaries(t *testing.T) {
	// Text runs are newline-separated; a phrase must not bridge two runs.
	c := NewPhraseCounter(PhraseOptions{N: 2}, nil)
	c.Add("alpha beta\ngamma delta")
	got := phraseSet(c)
	if _, ok := got["beta gamma"]; ok {
		t.Errorf("phrase must not bridge runs; got %v", got)
	}
	for _, want := range []string{"alpha beta", "gamma delta"} {
		if got[want] != 1 {
			t.Errorf("within-run phrase %q missing; got %v", want, got)
		}
	}
}

func TestPhrasesLowercase(t *testing.T) {
	c := NewPhraseCounter(PhraseOptions{N: 2, Lower: true}, nil)
	c.Add("Swift Sort")
	if got := phraseSet(c); got["swift sort"] != 1 || len(got) != 1 {
		t.Errorf("lowercased bigram = %v, want {\"swift sort\":1}", got)
	}
}

func TestPhrasesFrequencyAcrossRunsAndPages(t *testing.T) {
	c := NewPhraseCounter(PhraseOptions{N: 2}, nil)
	c.Add("swift sort here")
	c.Add("and swift sort there") // second page/run
	if got := phraseSet(c)["swift sort"]; got != 2 {
		t.Errorf("repeated phrase count = %d, want 2", got)
	}
}

func TestPhrasesKeepPredicateDropsAllStopword(t *testing.T) {
	stop := map[string]bool{"of": true, "the": true}
	keep := func(ws []string) bool {
		for _, w := range ws {
			if !stop[w] {
				return true
			}
		}
		return false
	}
	c := NewPhraseCounter(PhraseOptions{N: 2}, keep)
	c.Add("of the swift") // "of the" is all-stopword; "the swift" has a content word
	got := phraseSet(c)
	if _, ok := got["of the"]; ok {
		t.Errorf("all-stopword phrase should be dropped; got %v", got)
	}
	if got["the swift"] != 1 {
		t.Errorf("phrase with a content word should be kept; got %v", got)
	}
}

func TestPhrasesShortRunYieldsNothing(t *testing.T) {
	c := NewPhraseCounter(PhraseOptions{N: 2}, nil)
	c.Add("lonely") // only one token, can't form a bigram
	if got := phraseSet(c); len(got) != 0 {
		t.Errorf("a run shorter than N should yield no phrases; got %v", got)
	}
}

func TestPhrasesNBelowTwoIsOff(t *testing.T) {
	for _, n := range []int{0, 1} {
		c := NewPhraseCounter(PhraseOptions{N: n}, nil)
		c.Add("swift sort gantry")
		if got := phraseSet(c); len(got) != 0 {
			t.Errorf("N=%d should yield no phrases; got %v", n, got)
		}
	}
}
