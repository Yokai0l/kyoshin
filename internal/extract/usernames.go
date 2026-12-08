// usernames.go derives candidate usernames for the wordlist from two sources:
// the local part of collected email addresses, and — when the author supplies
// real names — the common corporate username formats (first.last, flast,
// f.last, firstl). A UsernameSet de-duplicates them across the whole crawl.
package extract

import (
	"strings"
	"unicode"
)

// UsernameSet collects unique candidate usernames, preserving first-seen order.
// Every entry is lowercased and trimmed on the way in, so de-duplication is
// case-insensitive, mirroring EmailSet.
type UsernameSet struct {
	seen  map[string]struct{}
	order []string
}

// NewUsernameSet returns an empty UsernameSet.
func NewUsernameSet() *UsernameSet {
	return &UsernameSet{seen: make(map[string]struct{})}
}

func (s *UsernameSet) add(name string) {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return
	}
	if _, ok := s.seen[name]; ok {
		return
	}
	s.seen[name] = struct{}{}
	s.order = append(s.order, name)
}

// AddEmail records candidate usernames from an address's local part (the text
// before the last @). The whole local part is kept, and when it carries a
// "+tag" suffix (jane+news@…) the base before the "+" is added too — the real
// mailbox is a better guess than the tagged alias. A string with no local part
// is ignored.
func (s *UsernameSet) AddEmail(email string) {
	at := strings.LastIndexByte(email, '@')
	if at <= 0 {
		return
	}
	local := email[:at]
	s.add(local)
	if plus := strings.IndexByte(local, '+'); plus > 0 {
		s.add(local[:plus])
	}
}

// AddName records the common username formats built from a person's name:
// first.last, flast, f.last and firstl. The first and last tokens are the first
// and last whitespace-separated words (middle names are dropped); each is
// reduced to its letters and lowercased, so "O'Brien" becomes "obrien". A name
// with a single usable token contributes just that token.
func (s *UsernameSet) AddName(name string) {
	var toks []string
	for _, f := range strings.Fields(name) {
		if t := lettersOnly(f); t != "" {
			toks = append(toks, t)
		}
	}
	if len(toks) == 0 {
		return
	}
	if len(toks) == 1 {
		s.add(toks[0])
		return
	}
	first, last := toks[0], toks[len(toks)-1]
	fi, li := firstRune(first), firstRune(last)
	s.add(first + "." + last) // first.last
	s.add(fi + last)          // flast
	s.add(fi + "." + last)    // f.last
	s.add(first + li)         // firstl
}

// Usernames returns the unique usernames in first-seen order. Callers that need
// output stable across runs should sort the result.
func (s *UsernameSet) Usernames() []string {
	out := make([]string, len(s.order))
	copy(out, s.order)
	return out
}

// Total returns the number of unique usernames collected.
func (s *UsernameSet) Total() int { return len(s.order) }

// lettersOnly lowercases s and drops every non-letter rune, so a name token
// like "O'Brien" or "Smith-Jones" becomes a clean username fragment.
func lettersOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// firstRune returns the first rune of s as a string ("" if empty), so a
// multi-byte initial is taken whole rather than sliced mid-rune.
func firstRune(s string) string {
	for _, r := range s {
		return string(r)
	}
	return ""
}
