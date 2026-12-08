// Package extract turns a crawled page's visible text into wordlist candidates
// and (in a later stage) pulls out email addresses.
//
// Word extraction (stage 5.2) lives in words.go: a tokenizer, length/case/digit
// filters, and a frequency Counter that accumulates across pages. Email
// extraction (stage 5.3) will be added in emails.go.
package extract
