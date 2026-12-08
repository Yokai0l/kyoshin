// Package mutate applies simple, optional transformations to wordlist entries
// (year suffixes, basic leetspeak, capitalization, common suffixes).
//
// It is reserved here as part of the package layout but is implemented in build
// stage 6 (v1.1). The README is clear that hashcat/John rules do this far
// better; mutation here is only a convenience for quick, tool-free output.
package mutate
