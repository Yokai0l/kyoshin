# cobweb

> `cobweb` is a working-name placeholder; see [`DECISIONS.md`](DECISIONS.md).

`cobweb` is a command-line tool that crawls a website you are authorized to test
and builds a custom wordlist from the site's own vocabulary, for feeding
password crackers such as hashcat or John the Ripper. From the same crawl it
will also collect email addresses. People base passwords on their own world —
product names, local terms, jargon — so a site-specific list finds what generic
lists like rockyou miss.

It is a single static Go binary, built by hand on the standard library (plus
`golang.org/x/net` for HTML parsing) — no scraping framework.

## ⚠️ Authorized use only

Use `cobweb` **only** against systems you own or have explicit written
permission to test. Crawling or attacking systems without authorization is
illegal in most jurisdictions. You are responsible for how you use it. Default
to polite rate limiting (`-delay`).

## Status

Early development, built stage by stage.

- **Stage 5.1 — the crawler core: done.** Concurrent, scope- and depth-limited,
  visits each URL once, parses HTML with `golang.org/x/net/html`, stops
  gracefully on Ctrl-C. Covered by tests (`go test -race ./...`).
- Next: word extraction (5.2), email extraction (5.3), wordlist output (5.4).

Today the tool prints the set of pages it crawled; the wordlist replaces that
output at stage 5.4.

## Build and run (local)

```sh
go build -o cobweb ./cmd/cobweb
./cobweb -h
./cobweb -depth 2 -delay 200ms https://your-lab.example
```

Key flags: `-depth`, `-pages`, `-workers`, `-delay`, `-timeout`, `-ua`,
`-scope` (`domain` | `subdomains`), `-H "Name: Value"` (repeatable), `-proxy`,
`-insecure`. Run `cobweb -h` for the full list.

## Why by hand (not CeWL, not Colly)

CeWL (Ruby) and CeWLeR (Python) are the established wordlist crawlers; some Go
crawlers now exist too (e.g. [`cyclone-github/spider`](https://github.com/cyclone-github/spider)).
`cobweb` is a clean, standard-library Go reimplementation so the whole thing is
one static binary with no runtime to install, and so every line is owned and
defensible rather than hidden behind a framework. A fuller comparison lands with
v1.

---


