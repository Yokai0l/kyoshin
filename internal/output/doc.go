// Package output writes cobweb's results — the wordlist, the collected emails,
// and candidate usernames — to stdout or to files, with frequency/alphabetical
// ordering and an optional frequency-prefixed format.
//
// Implemented in build stage 5.4 (output.go). It owns all result formatting so
// cmd/cobweb stays a thin wiring layer.
package output
