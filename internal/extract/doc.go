// Package extract turns a crawled page's text into wordlist candidates and
// pulls out email addresses.
//
// It is reserved here as part of the package layout but is implemented in later
// build stages — words in stage 5.2, emails in stage 5.3 — so that the crawler
// (stage 5.1) can be built and reviewed on its own first.
package extract
