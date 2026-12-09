# cobweb

> `cobweb` is a working-name placeholder — see [`DECISIONS.md`](DECISIONS.md)
> for the name-clash check and why the rename is deferred.

`cobweb` crawls a website you are authorized to test and builds a custom
wordlist from the site's own vocabulary — the product names, local jargon and
in-house terms that people actually base passwords on, and that generic lists
like *rockyou* miss. From the same crawl it also collects the email addresses it
finds. The wordlist is meant to be piped straight into a password cracker such
as **hashcat** or **John the Ripper**.

It is a single static Go binary — no runtime to install — built by hand on the
standard library (plus `golang.org/x/net` for correct HTML parsing and
public-suffix scoping). No scraping framework; see
[Why by hand](#why-by-hand--not-cewl-not-colly).

## ⚠️ Authorized use only

Use `cobweb` **only** against systems you own or have explicit written
permission to test. Crawling or attacking systems without authorization is
illegal in most jurisdictions. Default to polite rate limiting (`-delay`) and
consider the load you place on a target. You alone are responsible for how you
use this tool.

## Install

```sh
go install github.com/Yokai0l/cobweb/cmd/cobweb@latest
```

Or build from a clone:

```sh
git clone https://github.com/Yokai0l/cobweb
cd cobweb
go build -o cobweb ./cmd/cobweb
```

Requires Go 1.27+. The binary is pure Go (`CGO_ENABLED=0`) and cross-compiles to
linux/amd64, linux/arm64, darwin/arm64 and windows/amd64.

## Quickstart

Against a lab target you control:

```sh
# Frequency-sorted wordlist to stdout, saved with tee
cobweb -depth 2 -delay 200ms https://lab.example | tee site.txt

# Lowercase, keep words with digits; write wordlist and emails to files
cobweb -depth 2 -lower -with-numbers -w site.txt -e emails.txt https://lab.example

# See which words dominate the site (counts, not for piping)
cobweb -depth 2 -count https://lab.example | head -30

# Pipe straight into hashcat
cobweb -depth 3 https://lab.example | hashcat -a 0 -m 0 hashes.txt -
```

`cobweb` prints the wordlist to **stdout** and a short progress/summary line to
**stderr**, so a pipe stays clean.

## Flags

| Flag | Default | Meaning |
|---|---|---|
| `-depth` | `2` | Max link hops from the start URL (`0` = start page only) |
| `-pages` | `0` | Max pages to fetch (`0` = unlimited) |
| `-workers` | `10` | Number of concurrent fetchers |
| `-delay` | `0` | Politeness delay between requests, per worker (e.g. `200ms`) |
| `-timeout` | `10s` | Per-request timeout |
| `-ua` | `cobweb/0.1` | User-Agent header |
| `-scope` | `domain` | `domain` (exact host) or `subdomains` (the registered domain and its subdomains) |
| `-H` | — | Extra request header `"Name: Value"` (repeatable) |
| `-proxy` | — | Outbound HTTP(S) proxy URL |
| `-insecure` | `false` | Skip TLS certificate verification (dangerous) |
| `-robots` | `false` | Respect each host's `robots.txt` (off by default; it is advisory, not an access control) |
| `-min` | `3` | Minimum word length (runes); shorter words are dropped |
| `-max` | `0` | Maximum word length (`0` = no maximum) |
| `-lower` | `false` | Lowercase all words |
| `-with-numbers` | `false` | Keep words containing digits |
| `-w` | — | Write the wordlist to this file instead of stdout |
| `-e` | — | Write collected emails to this file (otherwise previewed on stderr) |
| `-sort` | `freq` | Wordlist order: `freq` (most frequent first, alphabetical tiebreak) or `alpha` |
| `-count` | `false` | Prefix each word with its frequency (for inspection, not piping) |
| `-u` | — | Write candidate usernames (from email local-parts and `-names`) to this file |
| `-names` | — | Comma-separated real names to expand into usernames (`first.last`, `flast`, `f.last`, `firstl`) |
| `-mutate` | `false` | Expand the wordlist with simple mutations (years, leetspeak, capitalization, `!`/`123`) |
| `-years` | — | When mutating, years to append: range `2019-2026` or list `2023,2024` (default: the last ~10 years) |

Run `cobweb -h` for the authoritative list. Ctrl-C stops the crawl gracefully
and still emits whatever was collected so far.

## Usernames

With `-u <file>`, cobweb also writes candidate usernames derived from the local
part of every email it finds (`jane.doe@corp.example` → `jane.doe`; a `+tag`
alias also yields the base mailbox). Pass real names with `-names` to
additionally generate the common corporate formats — `first.last`, `flast`,
`f.last`, `firstl`:

```sh
cobweb -depth 2 -u users.txt -names "Jane Doe, John Smith" https://lab.example
# users.txt (sorted): j.doe, j.smith, jane.doe, janed, jdoe, john.smith, johns, jsmith, …
```

Usernames are opt-in — a default run is unchanged — and, like emails, go to
their file or an stderr preview, never to stdout, so the piped wordlist stays
clean.

## Respecting robots.txt (`-robots`)

By default `cobweb` **ignores** `robots.txt`. That is deliberate: `robots.txt`
is an advisory convention for public search-engine crawlers, *not* an access
control, and authorized security testing routinely needs the very paths a site
asks crawlers to skip. Your authorization comes from the engagement, not from a
text file on the target.

Pass `-robots` to opt in. The crawler then fetches each host's `robots.txt`,
selects the matching `User-agent` group, and obeys its `Allow`/`Disallow` rules
— including `*` wildcards and the `$` end-anchor — skipping any disallowed URL
(the start URL included):

```sh
cobweb -depth 2 -robots https://lab.example
```

It **fails open**: a missing (`404`), unreachable, or `5xx` `robots.txt` lets
the crawl proceed rather than silently halting on a target you are cleared to
test. `Crawl-delay` is not honoured — use `-delay` for pacing. See
[`DECISIONS.md`](DECISIONS.md) for the finer points.

## Why by hand — not CeWL, not Colly

**Not [CeWL](https://github.com/digininja/CeWL) / CeWLeR.** CeWL (Ruby) and
CeWLeR (Python) are the established wordlist crawlers and are more featureful
today. `cobweb` exists to be a single static binary you can drop on any box with
no Ruby or Python runtime to install, and that cross-compiles to any target in
one command. A finished Go crawler also exists
([`cyclone-github/spider`](https://github.com/cyclone-github/spider)); `cobweb`
is an independent, standard-library reimplementation.

**Not [Colly](https://github.com/gocolly/colly) or any scraping framework.** The
crawler is written by hand on `net/http` + `golang.org/x/net/html`. That is the
point: the fetch loop, the scope rules, the dedup and the concurrency model are
all owned and legible — a single coordinator goroutine owns the visited set and
frontier while stateless workers fetch and parse, so the crawler is race-free by
construction rather than by locking. [`DECISIONS.md`](DECISIONS.md) records the
reasoning behind every non-obvious choice.

## Mutation (`-mutate`) — convenience, not a rule engine

`cobweb` is **not** a hashcat/John-style rule engine, by design: those tools do
candidate mutation far better and your hashes pipe into them anyway. As a
convenience for quick, tool-free output, `-mutate` expands the wordlist with a
few independent transformations of each word:

- a year range (`-years`, default the last ~10 years): `acme` → `acme2024`;
- basic leetspeak (a→@, o→0, e→3, s→$): `acme` → `@cm3`;
- first-letter capitalization: `acme` → `Acme`;
- common suffixes: `acme!`, `acme123`.

```sh
cobweb -depth 2 -mutate -years 2020-2026 https://lab.example | hashcat -a 0 -m 0 hashes.txt -
```

Each mutation is applied independently to the base word (no combinations) — for
anything heavier, use hashcat/John rules. Variants inherit their base word's
frequency, so `-sort freq` still orders by how common the source word was.

## Development

```sh
go test -race ./...
go vet ./...
```

Layout: `cmd/cobweb` (CLI wiring), `internal/crawl` (the crawler), `internal/extract`
(word and email extraction), `internal/output` (wordlist/email writers),
`internal/mutate` (wordlist mutation), `internal/robots` (robots.txt parsing and
matching). Non-obvious decisions are logged in [`DECISIONS.md`](DECISIONS.md);
security reporting is in [`SECURITY.md`](SECURITY.md).

## Status

Early development, `v0.3.0`. v1 (crawl, word/email extraction, output), the
v1.1 additions — username derivation (`-u`/`-names`) and optional mutation
(`-mutate`) — and optional `robots.txt` support (`-robots`) are implemented and
tested.

## License

[Apache-2.0](LICENSE).

---


