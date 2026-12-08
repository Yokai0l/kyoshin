// Package extract turns a crawled page's visible text into wordlist candidates
// and pulls email addresses out of its text and mailto: links.
//
// Word extraction (stage 5.2) lives in words.go: a tokenizer, length/case/digit
// filters, and a frequency Counter that accumulates across pages. Email
// extraction (stage 5.3) lives in emails.go: a pragmatic regex over page text,
// a mailto: parser, and a de-duplicating EmailSet. Usernames (stage 6, v1.1)
// live in usernames.go: candidates from email local parts and from supplied
// real names, de-duplicated in a UsernameSet.
package extract
