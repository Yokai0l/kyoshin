# Changelog

All notable changes to kyoshin are recorded here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the project follows
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

The 0.x tags are local annotated tags from the pre-1.0 build (under the working
name *cobweb*); 1.0.0 is the first release intended to be published. For the
reasoning behind each change, see [`DECISIONS.md`](DECISIONS.md).

## [Unreleased]

## [1.0.0] — 2026-12-12

First release under the final name. (The project was built under the working
name *cobweb*; see [`DECISIONS.md`](DECISIONS.md) for the rename rationale.)

### Changed
- **Renamed the project to `kyoshin`.** Module path
  `github.com/Yokai0l/cobweb` → `github.com/Yokai0l/kyoshin`, command
  `cmd/cobweb` → `cmd/kyoshin`, and the binary, the `-ua` default, and the
  robots.txt product token are now `kyoshin`.

### Added
- A startup banner (ASCII spider portrait + block wordmark) printed to stderr on
  an interactive TTY only — never when output is piped, so the stdout wordlist
  stays byte-clean. Honors `NO_COLOR`. The art is an embedded file and trivial
  to replace.
- Running `kyoshin` with no arguments prints the banner and a short usage hint
  (exit 0) instead of erroring; `-h` still prints the full flag list.
- A man page, `man/kyoshin.1`, installed by the packages (`man kyoshin`).
- Packaging via GoReleaser: Homebrew, Scoop, Arch/AUR, and `.deb`/`.rpm`, plus a
  tag-triggered GitHub release workflow. Five static (`CGO_ENABLED=0`) targets:
  Linux and macOS on amd64/arm64, Windows on amd64.

## [0.8.0] — 2026-12-11

A 1.0-readiness hardening pass: correctness, safety, and release plumbing.

### Added
- `-version` flag. The version is single-sourced and overridable at release time
  via `-ldflags "-X main.version=..."`.
- `-allow-private` flag to override the new SSRF guard when a public-hostname
  target legitimately resolves to a private IP.
- A stderr warning when a target looks like a client-rendered JavaScript app
  (SPA): kyoshin reads only server-delivered HTML, so it now says so instead of
  quietly emitting a near-empty wordlist.
- `darwin/amd64` (Intel Mac) in the cross-compile matrix — five targets total.

### Changed
- Emails and usernames are now harvested from HTML comments and inline JS/JSON,
  not just the visible body (words already were). Static-asset references the
  email regex would otherwise match there (e.g. `logo@2x.png`) are ignored.
- Non-UTF-8 pages (Latin-1, Windows-1252, UTF-16) are decoded to UTF-8 before
  parsing, so their vocabulary is no longer mangled. Legacy CJK charsets are
  still passed through undecoded (see the README).
- `go.mod` floor lowered to the dependency's real requirement (`go 1.26.0`); the
  `toolchain go1.27.5` pin stays, so default builds still use the patched stdlib.
- Corrected the README hashcat example: stdin candidate mode takes no trailing
  `-` and cannot apply `-r` rules.

### Security
- Credentials (`Authorization`, `Cookie`, custom `-H` headers) are stripped when
  a redirect downgrades `https → http`, so they are never sent in cleartext.
- An SSRF guard refuses to connect to private, loopback, link-local or
  cloud-metadata IPs when the target is a public hostname, defeating
  DNS-rebinding pivots. Localhost/IP targets, `-proxy`, and `-allow-private` are
  exempt.
- Bumped the pinned toolchain to go1.27.5, clearing three reachable `net/http`
  CVEs (GO-2026-7049, GO-2026-7051, GO-2026-7052) that govulncheck flagged.

## [0.7.0] — 2026-12-10

### Added
- Harvest HTML comments and inline `<script>` / JSON string literals for words.
- Optional sitemap seeding (`-sitemap`) from `/sitemap.xml` and `robots.txt`
  `Sitemap:` directives.

### Changed
- Author bylines and `-names` are routed to username candidates; `-names` tokens
  are removed from the wordlist, while bylines stay additive.
- Phrase edges are trimmed against a curated function-word list.

### Security
- Sitemap document fetches are scope-checked before fetching (SSRF fix) and the
  total document fan-out is bounded.

## [0.6.0] — 2026-12-10

### Changed
- Replaced the `-sort signal` TF-IDF ranker with a common-words blocklist: drop
  every word on a large common-English list, order the rest by site frequency.
  `-common` overrides the list; the target's own name is force-kept.

### Removed
- The `internal/score` TF-IDF package and the `-sort` flag.

## [0.5.0] — 2026-12-10

### Added
- Multi-word phrase extraction (`-phrases N`, `-p`).

## [0.4.0] — 2026-12-10

### Added
- Distinctiveness ranking (`-sort signal`), `-exclude`, and `-top`. The `signal`
  ranker was superseded by the blocklist in 0.6.0; `-exclude` and `-top` remain.

## [0.3.0] — 2026-12-09

### Added
- Optional `robots.txt` support (`-robots`), off by default and failing open.

## [0.2.0] — 2026-12-09

### Added
- Username derivation (`-u`, `-names`) and optional mutation (`-mutate`,
  `-years`).

## [0.1.0] — 2026-12-09

### Added
- Initial release: crawler, word/email extraction, wordlist/email output, the
  common-words blocklist, and the Apache-2.0 license.
