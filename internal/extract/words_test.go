package extract

import (
	"reflect"
	"testing"
)

func TestTokenize(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want []string
	}{
		{"simple", "hello world", []string{"hello", "world"}},
		{"punctuation splits", "foo, bar. baz!", []string{"foo", "bar", "baz"}},
		{"internal apostrophe kept", "don't stop", []string{"don't", "stop"}},
		{"typographic apostrophe", "it’s fine", []string{"it’s", "fine"}},
		{"edge apostrophes trimmed", "'quoted' users'", []string{"quoted", "users"}},
		{"digits stay in tokens", "win2024 v2", []string{"win2024", "v2"}},
		{"whitespace splits", "a\n\tbcd\n\nefg", []string{"a", "bcd", "efg"}},
		{"unicode letters", "café naïve", []string{"café", "naïve"}},
		{"empty", "", nil},
		{"only separators", "--- ... '''", nil},
	}
	for _, c := range cases {
		if got := Tokenize(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Tokenize(%q) = %#v, want %#v", c.name, c.in, got, c.want)
		}
	}
}

func TestFilter(t *testing.T) {
	cases := []struct {
		name string
		in   string
		opts Options
		want []string
	}{
		{"min drops short words", "I am ok now", Options{Min: 3}, []string{"now"}},
		{"no min keeps all", "I am ok", Options{Min: 0}, []string{"I", "am", "ok"}},
		{"max drops long words", "tiny gigantic", Options{Min: 1, Max: 4}, []string{"tiny"}},
		{"lower folds case", "Acme ACME acme", Options{Min: 3, Lower: true}, []string{"acme", "acme", "acme"}},
		{"default drops digit tokens", "win 2024 win2024", Options{Min: 3}, []string{"win"}},
		{"with-numbers keeps digits", "win 2024 win2024", Options{Min: 3, WithNumbers: true}, []string{"win", "2024", "win2024"}},
	}
	for _, c := range cases {
		if got := Filter(c.in, c.opts); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: Filter(%q, %+v) = %#v, want %#v", c.name, c.in, c.opts, got, c.want)
		}
	}
}

func TestCounterFrequency(t *testing.T) {
	c := NewCounter(Options{Min: 3, Lower: true})
	c.Add("Apple apple APPLE banana")
	c.Add("banana Cherry")

	want := map[string]int{"apple": 3, "banana": 2, "cherry": 1}
	if got := c.Counts(); !reflect.DeepEqual(got, want) {
		t.Errorf("Counts() = %v, want %v", got, want)
	}
	if c.Total() != 3 {
		t.Errorf("Total() = %d, want 3", c.Total())
	}
}
