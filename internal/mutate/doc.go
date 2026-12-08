// Package mutate applies simple, optional transformations to wordlist entries:
// a configurable year range, basic leetspeak (a@ o0 e3 s$), first-letter
// capitalization, and common suffixes (!, 123).
//
// Implemented in build stage 6 (v1.1) and enabled by the -mutate flag. Each
// transformation is applied independently to the base word (no combinations):
// the README is clear that hashcat/John rules do this far better and that the
// wordlist is meant to pipe into them. Mutation here is only a convenience for
// quick, tool-free output.
package mutate
