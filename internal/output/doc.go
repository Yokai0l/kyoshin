// Package output writes kyoshin's results — the wordlist, the collected emails,
// and candidate usernames — to stdout or to files, ordered by descending
// frequency (with an alphabetical tiebreak), with an optional
// frequency-prefixed format.
//
// Implemented in build stage 5.4 (output.go). It owns all result formatting so
// cmd/kyoshin stays a thin wiring layer.
package output
