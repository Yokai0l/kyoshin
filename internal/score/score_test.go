package score

import "testing"

// rankOrder returns just the ranked words, highest-scoring first.
func rankOrder(r *Ranker) []string {
	scored := r.Rank()
	out := make([]string, len(scored))
	for i, s := range scored {
		out[i] = s.Word
	}
	return out
}

func indexOf(words []string, w string) int {
	for i, x := range words {
		if x == w {
			return i
		}
	}
	return -1
}

func TestRankDropsStopwords(t *testing.T) {
	r := NewRanker()
	r.AddDocument([]string{"the", "the", "and", "palletizer"}, nil)
	got := rankOrder(r)
	if indexOf(got, "the") != -1 || indexOf(got, "and") != -1 {
		t.Errorf("stopwords should be dropped; got %v", got)
	}
	if indexOf(got, "palletizer") == -1 {
		t.Errorf("a real word should survive; got %v", got)
	}
}

func TestRankFavorsDistinctiveOverBoilerplate(t *testing.T) {
	// "widget" appears on every page (site-wide boilerplate); "palletizer" is
	// concentrated on one. The distinctive word must rank higher despite
	// "widget" having the greater raw frequency.
	r := NewRanker()
	r.AddDocument([]string{"palletizer", "palletizer", "widget"}, nil)
	r.AddDocument([]string{"widget", "gizmo"}, nil)
	r.AddDocument([]string{"widget", "gadget"}, nil)
	got := rankOrder(r)
	if pi, wi := indexOf(got, "palletizer"), indexOf(got, "widget"); pi == -1 || wi == -1 || pi > wi {
		t.Errorf("palletizer (distinctive) should outrank widget (on every page); got %v", got)
	}
}

func TestRankDownranksHighFrequencyBoilerplate(t *testing.T) {
	// A word on every page, repeated, is site-wide boilerplate: it must rank
	// below a distinctive word seen once, even though its raw frequency is far
	// higher. This is the case the IDF must get right (a naive floored IDF lets
	// the frequent word win).
	r := NewRanker()
	for i := 0; i < 5; i++ {
		r.AddDocument([]string{"boiler", "boiler", "boiler"}, nil) // tf=15, df=5
	}
	r.AddDocument([]string{"codename"}, nil) // tf=1, df=1 — only on this page
	got := rankOrder(r)
	if ci, bi := indexOf(got, "codename"), indexOf(got, "boiler"); ci == -1 || bi == -1 || ci > bi {
		t.Errorf("distinctive codename should outrank every-page boiler; got %v", got)
	}
}

func TestRankSignalBoost(t *testing.T) {
	// alpha and beta have identical tf/df (signal tokens no longer inflate term
	// frequency), so only the signal boost distinguishes them: alpha, boosted,
	// must rank first.
	r := NewRanker()
	r.AddDocument([]string{"alpha", "beta"}, []string{"alpha"})
	got := rankOrder(r)
	if ai, bi := indexOf(got, "alpha"), indexOf(got, "beta"); ai == -1 || bi == -1 || ai > bi {
		t.Errorf("the signal-boosted word should rank first; got %v", got)
	}
}

func TestRankSingleDocFallsBackToFrequency(t *testing.T) {
	// With one document IDF is uniform, so ranking is by term frequency.
	r := NewRanker()
	r.AddDocument([]string{"acme", "acme", "acme", "gizmo"}, nil)
	got := rankOrder(r)
	if ai, gi := indexOf(got, "acme"), indexOf(got, "gizmo"); ai == -1 || gi == -1 || ai > gi {
		t.Errorf("more frequent word should lead on a single-page crawl; got %v", got)
	}
}

func TestRankCountIsTotalFrequency(t *testing.T) {
	r := NewRanker()
	r.AddDocument([]string{"gizmo", "gizmo"}, nil)
	r.AddDocument([]string{"gizmo"}, nil)
	for _, s := range r.Rank() {
		if s.Word == "gizmo" && s.Count != 3 {
			t.Errorf("Count = %d, want 3 (total occurrences)", s.Count)
		}
	}
}

func TestIsStopword(t *testing.T) {
	for _, w := range []string{"the", "The", "CONTACT", "privacy", "html", "PNG"} {
		if !IsStopword(w) {
			t.Errorf("IsStopword(%q) = false, want true", w)
		}
	}
	for _, w := range []string{"palletizer", "admin", "password", "acme", "welcome", "company"} {
		if IsStopword(w) {
			t.Errorf("IsStopword(%q) = true, want false (never drop a plausible seed)", w)
		}
	}
}
