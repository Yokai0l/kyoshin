# Decisions

A running log of non-obvious choices. Format for each entry:
context → options → choice → why.

## 2026-12-08 — Scaffold and the stage 5.1 crawler

### Working name "cobweb" and the name-clash check
- Context: the build plan calls `cobweb` a placeholder and asks to check
  GitHub / pkg.go.dev / Docker Hub for clashes before the first public commit.
- Findings:
  - Pentest wordlist space (the tool's actual domain): **clear** — the field is
    CeWL, CeWLeR, Fuzzler, OSWG, CUPP; nothing named cobweb.
  - Go ecosystem: **taken** — `github.com/SolarDomo/Cobweb` (a Go spider),
    `github.com/shynome/cobweb` (active, ships a `cobweb` binary),
    `github.com/mohister/cobweb`.
  - Docker Hub: **taken** — a `cobweb` org plus stale images.
  - Also noted: `github.com/cyclone-github/spider` is an existing *finished* Go
    wordlist-from-crawl tool, so "the existing Go ones are unfinished" is only
    partly true today. Does not change this build (clean reimplementation).
- Choice: keep `cobweb` as the local working name for now; defer the rename.
  Nothing is being published — everything is built locally first — so the name
  does not matter yet. The import path was under our own namespace and safe
  regardless, and renaming before any publish is a mechanical find/replace across
  a small tree.
- Why: there is no clash in the tool's real domain; the Go/Docker clashes only
  bite once we publish, and we are not publishing.
- **Superseded (2026-12-12): renamed to `kyoshin`.** See "Rename to kyoshin" at
  the end of this log for the final name, its clash check, and the rationale.

### Standard library over a scraping framework (no Colly)
- Context: the crawler is the core of the whole tool.
- Options: build the crawl by hand on `net/http` + `golang.org/x/net/html`, or
  adopt a framework such as Colly.
- Choice: **build it by hand.** Colly is deliberately the thing we are NOT using.
- Why: ownership and defensibility. The point of this tool is that the author
  can open any file and explain and change it. A framework hides the fetch loop,
  the scheduling, the scope rules and the concurrency behind magic we could not
  defend in a review. The standard library is more than enough for a focused,
  single-purpose crawler.

### Exactly one external module: golang.org/x/net
- Context: HTML is not a regular language, so parsing it with regexes is wrong.
  Correct scope also needs the public suffix list (for eTLD+1).
- Choice: depend only on `golang.org/x/net` — its `html` subpackage for parsing
  and its `publicsuffix` subpackage for registered-domain scope.
- Why: `golang.org/x/net/html` is the quasi-standard tolerant HTML parser and is
  explicitly allowed by the build plan. `publicsuffix` lives in the *same
  module*, so it adds no new dependency to `go.mod` while giving correct eTLD+1
  handling for multi-label suffixes like `co.uk` that a naive "last two labels"
  rule gets wrong. Everything else is standard library.

### Package layout
- `cmd/kyoshin` — main, flag parsing, wiring. `internal/crawl` — the crawler.
  `internal/extract`, `internal/output`, `internal/mutate` — reserved for later
  stages (words, emails, writers, mutation). `internal/*` keeps the packages
  unimportable by other modules, which is correct for a single tool.

### Concurrency model: one coordinator owns the state, workers are pure
- Options: (a) a shared visited-set map guarded by a mutex, read and written by
  every worker; (b) a single coordinator goroutine that owns the visited set and
  the frontier and hands URLs to stateless workers over channels.
- Choice: **(b), the single-owner coordinator.**
- Why: with one owner there is no shared mutable state between goroutines at all
  — workers only fetch, parse and send a result back — so the crawler is
  race-free *by construction*, not by remembering to lock. It also avoids the
  classic worker-pool deadlock where workers both produce and consume the same
  queue and block when it fills. Every scheduling, dedup, depth and budget
  decision lives in one readable place. `go test -race` guards the claim.

### URL dedup and normalization
- The visited key is the absolute URL with the fragment removed, so `/p` and
  `/p#section` are one page. An **empty path is normalized to `/`** so that
  `http://host` and `http://host/` are the same resource — the HTTP spec treats
  an absent path as `/`, and the two spellings routinely occur together (a start
  URL typed without a trailing slash, and an on-page link to `/`); without this
  the homepage is fetched twice. (This exact bug was caught by the depth/scope
  integration test during stage 5.1.) Query strings and non-empty trailing
  slashes are otherwise **kept** (`/a` and `/a/` stay distinct) because
  collapsing them can merge genuinely different resources. A URL is marked
  visited when it is *enqueued*, so it can never enter the frontier or be
  fetched twice.

### Scope semantics (the key safety rail)
- The plan's wording ("domain = same registered domain" vs "subdomains = also
  follow child subdomains") is ambiguous: read literally the two modes coincide.
  Resolved as the reading that makes them actually differ and keeps the default
  safe:
  - `domain` (default): stay on the **exact host** of the start URL.
  - `subdomains`: additionally follow any subdomain of the start URL's
    **registered domain** (eTLD+1).
- Scope is **host-based and port-agnostic**: a different port on the same host
  is in scope (same machine). Off-host links are never followed.
- Redirects are followed only while they stay in scope; an out-of-scope redirect
  is not followed (we keep the 3xx and skip the page), so a redirect can never
  carry the crawler off-target.

### Fetch safety
- Only responses whose media type is `text/html` (or `application/xhtml+xml`)
  are parsed; anything else is fetched once, skipped, and its body is not read.
- Each response body is read through a 10 MiB `io.LimitReader`, so a huge or
  hostile endpoint cannot exhaust memory.
- `-insecure` (skip TLS verification) is **off by default** and gated behind the
  flag; the single `InsecureSkipVerify` is annotated for the linter because it
  is intentional and user-opted.

### Graceful stop
- The crawl runs under a `context.Context`. `cmd` binds it to SIGINT via
  `signal.NotifyContext`, so Ctrl-C cancels in-flight requests, stops dispatch,
  drains what is already running, and returns the pages collected so far with
  `Result.Stopped = true`. The tool never throws away work on interrupt.

### Stage 5.1 output is a placeholder
- Word/email extraction (5.2 / 5.3) and the wordlist writers (5.4) do not exist
  yet. For now `cmd` prints the sorted set of crawled page URLs to stdout, which
  is byte-for-byte identical across runs (satisfying "two runs produce identical
  output"). The real wordlist replaces this at stage 5.4.

## 2026-12-08 — Stage 5.2: word extraction (internal/extract)

### Tokenization rule
- A token is a maximal run of Unicode **letters or digits** plus apostrophes,
  with leading/trailing apostrophes trimmed, so only *internal* apostrophes
  survive (don't, O'Brien, rock'n'roll). Both the ASCII `'` and the typographic
  right single quote `’` (U+2019) count, because real pages emit the latter.
  Length is measured in **runes**, so accented and non-Latin letters count as
  one character. Tokenizing preserves case; case folding is a separate filter.
- Why include digits in the token and then drop them with a filter, rather than
  splitting on digits: the plan lists `-with-numbers` as a filter that "drops
  tokens containing digits", which only makes sense if a token *can* contain
  digits. So `win2024` is one token — dropped by default, kept with
  `-with-numbers`. Splitting on digits instead would leak `win` into the default
  output, which is not what the flag describes.

### Filters and counting
- Pipeline order: tokenize → (lowercase, if `-lower`) → drop digit tokens unless
  `-with-numbers` → length `-min`/`-max` → count. Lowering happens before
  counting so `-lower` merges `Acme`/`acme` into one entry. Defaults match the
  plan: `-min` 3, `-max` 0 (no maximum), `-lower` off, `-with-numbers` off.
- `Counter` accumulates frequencies across every crawled page under one set of
  options; it is the hand-off point to the output stage (5.4).

### Interim CLI output
- Stdout now prints the distinct words **alphabetically** (deterministic across
  runs). Frequency sorting, `-count`, and the `-w`/`-e` file writers are stage
  5.4; until then alpha order preserves the "two runs are identical" property.

## 2026-12-08 — Stage 5.3: email extraction (internal/extract)

### Two sources: mailto links and a text regex
- Emails come from (a) `mailto:` hrefs and (b) a regex over each page's visible
  text, as the plan specifies. mailto targets usually do not appear in the
  visible text (the link text is "Contact us"), so both sources are needed.
- The crawler now surfaces raw `mailto:` hrefs on `Page.Mailtos`; parse.go just
  classifies the scheme, which it already does for http links. Email *semantics*
  stay in `internal/extract`, so `internal/crawl` keeps no dependency on the
  extract package and `cmd` wires the two together. `EmailsFromMailto` handles
  `?subject=` queries, comma-separated recipients, and percent-encoded addresses.

### Regex is pragmatic, not RFC 5322
- `[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`. This favours few false
  positives on real page text over catching every legal-but-exotic address
  (quoted local parts, IP-literal domains, single-letter TLDs). Known
  limitation: RE2 has no look-around, so an address immediately followed by
  letters with no separator (`a@b.comFoo`) over-matches into the trailing text;
  real pages separate addresses with whitespace or punctuation, so this is
  accepted for v1.
- Addresses are lowercased, which makes `EmailSet` de-duplication
  case-insensitive. Local parts are technically case-sensitive per RFC, but
  treating them case-insensitively is the right call for recon output.

### Interim CLI output
- Emails are **previewed on stderr** (sorted) and counted in the summary line;
  stdout stays the wordlist so it still pipes cleanly. The real `-e <file>`
  writer lands in stage 5.4.

## 2026-12-08 — Stage 5.4: output (internal/output)

### A dedicated output package
- All result formatting — wordlist ordering, the `-count` prefix, and writing
  emails — lives in `internal/output` behind `WriteWordlist`/`WriteEmails`, so
  `cmd` stays a thin wiring layer and the formatting is unit-tested directly
  against an in-memory buffer (no process or network needed).

### Sorting
- `-sort` defaults to **freq** (most frequent first), which is what you want
  feeding a cracker: the likeliest passwords come first. Equal frequencies break
  **alphabetically**, so the output is byte-for-byte deterministic even though
  Go map iteration is randomized. `-sort alpha` gives a plain alphabetical list.

### -count is for people, not pipes
- `-count` prefixes each line with "<freq> <word>". It is for eyeballing which
  words dominate a site, explicitly *not* for piping into hashcat/John — those
  want bare words, which is the default.

### Where results go
- Wordlist: stdout by default (so `kyoshin ... | hashcat` works), or the `-w`
  file. Emails: the `-e` file if given, otherwise a short stderr preview. This
  mirrors the wordlist (default stream, flag redirects to a file) and keeps
  stdout a clean wordlist regardless of email output.
- Output files are created/truncated with `os.Create`; failing to open or write
  one is a hard error (exit 1), not a silent skip.

## 2026-12-09 — Stage 5.5: v1 wrap-up

### License: Apache-2.0
- Context: the build plan specifies Apache-2.0; worth recording why it fits.
- Choice: Apache-2.0, the verbatim upstream text in `LICENSE`.
- Why: permissive like MIT, but it adds an explicit patent grant and a clear
  contribution clause — the sensible default for a security tool that others may
  build on and redistribute.

### CI mirrors the checks run by hand
- `.github/workflows/ci.yml` runs, on push and PR: `go vet`; `go test -race`;
  golangci-lint; govulncheck; and a cross-compile matrix for linux/amd64,
  linux/arm64, darwin/arm64 and windows/amd64 with `CGO_ENABLED=0`. The tool is
  pure Go (no cgo), so the one-static-binary promise holds on every target.
- The workflow is committed but has not run anywhere: nothing is pushed to
  GitHub yet (local-only build). It runs the first time the repo is pushed.

### golangci-lint config
- `.golangci.yml` enables the standard linter set. errcheck stays strict in
  production code: the deferred `Close` calls (output files, the HTTP response
  body) explicitly ignore their return with `_ =` at the call site. The config
  excludes only writes whose failure a CLI cannot act on — diagnostic writes to
  stderr (`fmt.Fprint*`) and writes to in-memory fixtures in tests
  (`io.WriteString`).

### Local verification stands in for "CI green"
- The plan gates the `v0.1.0` tag on CI being green. CI cannot run without a
  push, so the tag is cut only after the same checks pass locally: gofmt,
  `go vet`, `go test -race`, govulncheck, and a real cross-compile of all four
  targets.

### Clearing the vulnerabilities govulncheck found
- The first local govulncheck run flagged 10 standard-library vulnerabilities
  the code actually reaches (via `net/http` and `crypto/x509`), all fixed in
  go1.27.2–go1.27.4; the base toolchain was go1.27.1. The fix is real, not a
  suppression: pin `toolchain go1.27.4` in go.mod so every build picks up the
  patched standard library, and bump the one dependency to `golang.org/x/net`
  v0.64.0. govulncheck is clean afterwards. For a tool whose whole job is
  security work, shipping with known-reachable stdlib CVEs was not an option.

### Version string and tag are local
- `cmd/kyoshin` reports `0.1.0`. `v0.1.0` is created as a local annotated git tag
  only; it is not pushed, consistent with the standing local-only constraint.

## 2026-12-09 — Stage 6 (v1.1): usernames (internal/extract + output)

### Two sources, one set
- Candidate usernames come from (a) the local part of every collected email
  (the text before the last `@`) and (b) real names the author passes with
  `-names`, expanded into the four common corporate formats first.last, flast,
  f.last and firstl. A `UsernameSet` de-duplicates case-insensitively and keeps
  first-seen order, mirroring `EmailSet`.
- From a local part we keep the whole thing and, when it has a `+tag` suffix
  (`jane+news@…`), the base before the `+` as well — the real mailbox is a
  better username guess than the tagged alias.

### Name parsing
- First and last are the first and last whitespace-separated tokens; middle
  names/initials are dropped. Each token is reduced to its letters and
  lowercased, so `O'Brien` → `obrien` and `Smith-Jones` → `smithjones`.
  Initials are taken as whole runes, so a multi-byte first letter is never
  sliced in half. A single-token name contributes just that token.

### Opt-in and output
- Usernames are produced only when `-u <file>` or `-names` is given, so the
  default run is byte-for-byte unchanged from v1. They are written to the `-u`
  file, or previewed on stderr when only `-names` was passed; stdout stays a
  clean, pipeable wordlist. The writer sorts alphabetically for stable output,
  like emails, and `WriteEmails`/`WriteUsernames` now share one
  `writeSortedLines` helper.

## 2026-12-09 — Stage 6 (v1.1): mutation (internal/mutate)

### What -mutate does, and what it refuses to do
- `-mutate` expands the wordlist with four independent transformations of each
  base word: a configurable year range (`-years`), basic leetspeak (a@ o0 e3
  s$), first-letter capitalization, and the common suffixes `!` and `123`.
  Transformations are applied to the base word only — never combined with each
  other — because combinatorial mutation is exactly the rule-engine job the
  build plan lists as a non-goal. hashcat and John do that far better; the
  README says so and the wordlist is meant to pipe into them.

### Frequency is preserved through expansion
- `Expand` returns a new word→count map rather than a flat list, so the existing
  `-sort freq` / `-count` output path is unchanged. Each variant inherits its
  base word's frequency; when two base words produce the same variant the higher
  count wins (max, not sum), so a variant can never outrank its most common
  source. The map is rebuilt, not mutated in place.

### Years: parsing and safety bounds
- `-years` accepts a comma list and inclusive ranges (`2019-2026`, either
  order). The default, when `-mutate` is given without `-years`, is the last ~10
  years (computed from the current year in cmd, so the pure mutate package stays
  deterministic and testable). Every endpoint must be a plausible year in
  `0..9999`, and a single range may span at most 200 years.
- The endpoint bound is what makes the span cap sound. `strings.Cut` splits a
  range on the *first* `-`, so a crafted input like `5--9223372036854775808`
  landed `math.MinInt64` in the high end; after the low/high swap `b-a`
  overflowed int64 to a negative value, slipped past the width check, and drove
  a ~9×10¹⁸-iteration fill loop — an instant OOM at startup, since cmd validates
  `-years` before crawling. Bounding both ends to real years closes that and
  rejects nonsensical negative years outright. (Found by the v1.1 review.)

### Leetspeak and capitalization are rune-safe
- `Leet` uses a single `strings.Replacer` over both cases. `Capitalize`
  upper-cases the first rune via `utf8.DecodeRuneInString`, so a multi-byte
  initial is never split. A word with nothing to change (no a/o/e/s, already
  capitalized) de-dupes back to itself rather than emitting a redundant line.

### v0.2.0 is tagged locally
- v1.1 (usernames + mutation) ships as `v0.2.0` — a minor bump over `v0.1.0`,
  since it adds features without breaking the v1 CLI. Like `v0.1.0` it is a
  local annotated tag only, not pushed. Before tagging, the two confirmed
  findings from the v1.1 adversarial review were fixed: the `ParseYears`
  overflow above, and a duplicated emails/usernames stderr preview (now a shared
  `previewList` helper, mirroring `writeSortedLines`).

## 2026-12-09 — robots.txt support (internal/robots, v0.3.0)

### Opt-in, off by default
- `-robots` makes the crawler fetch and honour each host's robots.txt; without
  it, robots.txt is ignored. robots.txt is an advisory convention for public
  crawlers, not an access control, and authorized testing routinely needs the
  paths a site asks crawlers to skip. The authorization comes from the
  engagement, not a file on the target — so the right default for this tool is
  to ignore it, and politeness is a conscious opt-in.

### What the parser implements (and why RE2)
- A focused RFC 9309 matcher: User-agent group selection by longest-prefix match
  with a `*` fallback (only the single most specific group applies),
  Allow/Disallow, the `*` wildcard and `$` end-anchor, and "most specific match
  wins" with an equal-length Allow beating Disallow.
- Patterns compile to Go's `regexp` (RE2), not a hand-rolled or PCRE-style
  matcher. The pattern is attacker-influenced — it comes from the target's
  robots.txt — and RE2 guarantees linear-time matching, so a crafted file cannot
  trigger catastrophic backtracking. `regexp.QuoteMeta` escapes the literal
  parts; only a leading `^`, `*`→`.*`, and an optional trailing `$` are added.
- An empty `Disallow:` imposes no restriction (skipped, not treated as a
  zero-length match-all). Crawl-delay, Sitemap and Host are not honoured; use
  `-delay` for pacing.

### Fetch handling fails open
- robots.txt is fetched once per host (keyed by scheme+host+port) through the
  crawl's own HTTP client, so it shares the User-Agent, timeout, proxy and TLS
  settings, and is read with a 512 KiB cap (RFC 9309's 500 KiB minimum). A
  per-host ready-channel collapses concurrent workers to a single fetch.
- 2xx → parse and apply. 4xx → no robots.txt, crawl freely. 5xx or a transport
  error → **fail open** (crawl all) with a stderr warning. RFC 9309 says to
  treat a persistent 5xx as "disallow all"; kyoshin deliberately does the
  opposite, because against an authorized target silently crawling nothing is
  the worse surprise, and the warning keeps the deviation visible.

### The gate is uniform, seed included
- With `-robots` set, every URL is checked, the start URL included. "Respect
  robots.txt" should mean respect it; a disallowed seed is logged as a skip
  rather than quietly exempted. A disallowed URL surfaces as the internal
  errRobotsDisallowed and is logged and skipped like any unfetchable URL.
- Redirects are checked too. The HTTP client follows in-scope redirects without
  re-consulting robots, so after each fetch the *final* URL is re-checked and a
  response that landed on a disallowed path is skipped rather than harvested.
  The redirect request itself is still issued; re-checking the final URL (rather
  than vetoing inside the redirect callback) keeps the robots fetch out of the
  CheckRedirect path, which would otherwise risk a re-entrant, deadlock-prone
  robots.txt fetch. (Found by the v0.3.0 review.)

### What the v0.3.0 review fixed
- The feature went through the same adversarial review as v1.1 (four dimensions,
  each finding put through a refute-pass): five findings, four confirmed and
  fixed. The fifth — "a cross-host robots.txt redirect applies one host's rules
  to another" — was refuted as actually RFC 9309-conformant redirect handling
  (§2.3.1.2) and left as is.
- **Leading UTF-8 BOM (important).** A BOM-prefixed robots.txt made the first
  `User-agent` line fall through to the default case, so the whole file was
  discarded and every path allowed — a fail-open on a valid 200 body. ParseRules
  now strips a leading BOM (RFC 9309 §2.3). Many files carry one (Notepad, some
  CMS exports).
- **Over-long line / lone-CR (minor).** `bufio.Scanner`'s 256 KiB line cap
  silently dropped every rule after an over-long line, and its `\n`-only
  splitting mis-read lone-CR (classic-Mac) files as one line. ParseRules now
  normalizes CR / CRLF / LF and reads the whole (already 512 KiB-capped) body, so
  no rule is silently lost. RFC 9309 lists CR as a valid record separator.
- **Non-ASCII rules inert (important).** pathForMatch percent-encodes the request
  path (via url.EscapedPath) but compilePattern matched the raw UTF-8 rule bytes,
  so a rule like `Disallow: /会員/` never matched — always a mis-allow, the wrong
  direction for -robots, on any non-English site. compilePattern now
  percent-encodes the pattern's non-ASCII bytes to the same form (RFC 9309
  §2.2.2).
- **Redirect bypass (minor).** An allowed URL that redirected to a disallowed
  same-host path was fetched and harvested; now re-checked, per the bullet above.

### v0.3.0 is tagged locally
- Optional robots.txt support ships as `v0.3.0` — a minor bump over `v0.2.0`,
  adding the `-robots` feature without breaking the existing CLI. Like the
  earlier tags it is a local annotated tag only, not pushed. Built in three
  focused commits (robots package; crawler gating; CLI + docs), then the four
  confirmed review findings fixed in one remediation commit, with the full local
  gate green: gofmt, vet, `go test -race`, golangci-lint (0 issues), govulncheck
  (clean), and a four-target cross-compile.

## 2026-12-10 — smart selection: distinctiveness ranking (internal/score, v0.4.0)

### Context: a frequency dump is mostly noise
- The v1 pipeline harvested every unique word and ordered by frequency — the
  same model as CeWL. The problem is not that the output contains non-passwords
  (a cracker tries millions of candidates cheaply) but that ~90% of it is
  generic boilerplate (`home`, `contact`, `privacy`, `copyright`) that is
  already in every off-the-shelf list, which *buries* the handful of
  org-specific terms that are the entire reason to crawl a target. Mutating that
  pile only multiplies the redundancy. `-sort signal` exists to surface the
  distinctive vocabulary instead of dumping everything.

### Distinctiveness = in-corpus TF-IDF (no external corpus)
- Options considered: (a) score against a shipped general-English frequency
  corpus; (b) score using only the crawl itself; (c) no scoring, just stopword
  removal.
- Chose (b): TF-IDF computed across the crawled pages. A word on every page
  (nav, footer, legal) gets a low IDF and sinks; a word concentrated on a few
  pages rises. Why: it needs no corpus to ship or download, so kyoshin stays a
  single self-contained binary — the project's whole thesis. The trade-off,
  documented in the package doc, is that "distinctive" means *relative to this
  site*, not to general English; `-exclude` with a baseline list covers the
  general-English case when wanted.
- IDF is `log((N+1)/df)` and TF is sublinear (`1 + log(tf)`): a word on every
  page (df == N) gets an IDF near 0 and sinks multiplicatively however often it
  repeats, while the `N+1` numerator keeps a single-page crawl (df == N == 1) at
  a uniform positive IDF so the ranking there falls back to frequency; the
  sublinear TF stops sheer repetition from dominating distinctiveness. (An
  earlier `log((N+1)/(df+1)) + 1` form floored the IDF at 1, which let a
  high-frequency site-wide word outrank a rare distinctive one — the opposite of
  the goal; corrected in the v0.4.0 review, below.)

### Stopwords are embedded and deliberately conservative
- A built-in list (`go:embed stopwords.txt`) drops English function words, web
  chrome, and file-extension/asset tokens outright. It is intentionally small:
  words that could plausibly be a password seed — `admin`, `password`, `user`,
  `account`, `secret`, `login`, `root` — are **not** listed, so signal mode
  never removes them. Aggressive deduplication against a real cracking list is
  the job of `-exclude`, not the stopword set.
- File extensions (`html`, `php`, `png`, …) were added after a live run surfaced
  `html` in the ranked output: URL slugs like `/products/x.html` contribute an
  extension token that then earns a structural boost. They are generic cruft and
  safe to drop.

### Structural signal and the boost
- Tokens from high-signal places — `<title>`, the author/description/keywords and
  OpenGraph `<meta>` tags, `<h1>`–`<h3>`, image `alt`, and the URL path slug —
  are collected into `Page.Signal` (additive: body text is unchanged) and their
  score is multiplied by 2. Rationale: that is where org-specific vocabulary
  concentrates, and `<meta>` content in particular is vocabulary a body-text
  dump never sees at all, so signal mode can harvest terms (product names,
  codenames) that `freq` structurally misses.

### -exclude and -top are general filters
- `-exclude <file>` subtracts a baseline (e.g. rockyou), matched
  case-insensitively and streamed via `bufio.Scanner` so a large list costs
  roughly its own size, not double, in memory. `-top N` caps the output after
  ordering and exclusion. Both apply to any `-sort` mode (via
  `output.WordlistOptions.Exclude`/`Limit`), not just signal, so they compose.

### Curate first, mutate last
- In signal mode `-mutate` runs *after* curation (exclusion, then `-top`),
  expanding only the survivors — each base immediately followed by its variants,
  preserving the rank order — so mutation never inflates boilerplate. `freq` and
  `alpha` keep the original "expand the whole map" behaviour for backward
  compatibility. The README still steers heavy mutation toward hashcat/John
  rules applied to the curated base.

### Opt-in; the default CLI is unchanged
- `-sort signal` is opt-in and the default `-sort freq` output is byte-for-byte
  what it was, so no existing invocation changes behaviour. This keeps the v1
  contract while making the smart path the *recommended* one in the docs. Built
  in focused commits (score package; CLI/output wiring; structural extraction),
  each compiling with ≥1 test and the full local gate green.

### What the v0.4.0 review fixed
- The layer went through the same adversarial review as earlier stages: three
  independent reviewers (scoring math; CLI/output wiring and regressions;
  structural extraction), each finding verified against the code before any fix.
  Seven findings, all confirmed and fixed; the gate stayed green throughout.
- **IDF floor defeated the feature (important).** The original
  `log((N+1)/(df+1)) + 1` floored every-page words at IDF 1, so a high-frequency
  site-wide word (e.g. a tagline on all 20 pages) outranked a rare distinctive
  term — the exact thing the ranking promises to prevent. The early tests missed
  it because their boilerplate had low frequency. Fixed to `log((N+1)/df)` and
  covered by a new high-frequency-boilerplate test.
- **Stopwords dropped plausible seeds (important).** `welcome` (a top-20 breach
  password), plus `online` and `company`, were in the list, so signal mode
  silently dropped them — violating the list's own stated invariant. Removed;
  `IsStopword` now has a regression test asserting they are kept.
- **Signal tokens double-counted frequency (minor).** Structural tokens ran
  through the same `note()` as body tokens, inflating a word's term frequency
  *and* giving it the 2× boost, which also made the boost test vacuous.
  AddDocument now lets signal tokens only boost (a structural-only word is still
  counted once so it remains a candidate); the boost test is now meaningful.
- **Inert-container leak (important).** `<img alt>` / selected `<meta content>`
  inside `<template>`/`<svg>` were harvested into the signal (and so boosted),
  though the text path already skips such containers — `<template>` is ubiquitous
  and inert. Both are now gated on `!skipText`, with a regression test.
- **Summary mis-count (minor regression).** In freq/alpha mode the stderr
  "N words" was taken before `-exclude`/`-top` were applied at write time, so it
  overcounted; the signal branch was already correct. The writers now return the
  number actually written and both branches use it.
- **Empty -exclude file (nit).** `loadExcludeSet` returned a non-nil empty map
  for a blank file, so the summary falsely noted "(excluded baseline)" and every
  word paid a needless `ToLower`. It now returns nil, i.e. behaves as if
  `-exclude` were absent.
- **Zero-value Ranker (nit).** Documented that `Ranker`'s zero value is unusable
  and `NewRanker` is required (its maps must be initialised).

## 2026-12-10 — multi-word phrase extraction (internal/extract, v0.5.0)

### Context: single words miss multi-word seeds
- A single-word wordlist splits multi-word terms apart ("Swift Sort" → `swift`,
  `sort`), but people base passwords on the whole term ("SwiftSort",
  "SwiftSort2024!"). `-phrases N` harvests every run of N consecutive words
  (n-grams), closing the one remaining gap versus CeWL's `--groups`.

### Phrases form only within a text run
- Options: (a) n-gram the whole page token stream (CeWL-style), accepting
  cross-element bridges; (b) n-gram only within a single text run.
- Chose (b): the crawler already separates text nodes with newlines, so phrases
  are built per newline-delimited run and never bridge a footer's last word into
  the next block's first. The trade-off is that a phrase split by an *inline* tag
  (`<p>Visit <a>SwiftSort</a></p>`) is missed; avoiding cross-element junk is
  worth more than catching those, and frequency ordering surfaces the real
  recurring terms regardless. (Sentence-boundary bigrams within one paragraph,
  e.g. "conveyor the", still occur but are rare and rank at the bottom.)

### All-stopword groups dropped, via an injected predicate
- Phrases made entirely of stopwords ("of the", "to the") are useless and would
  otherwise be the highest-frequency phrases on any site. They are dropped — but
  the rule lives in cmd (`phraseKeep`, built on `score.IsStopword`) and is passed
  into `PhraseCounter` as a `keep func([]string) bool`. This keeps the low-level
  `internal/extract` package decoupled from `internal/score` (no new import
  edge); a phrase is kept if it has at least one content word, so "the swiftsort"
  survives while "of the" does not. Length/number filters are deliberately not
  applied to phrase components — the stopword drop handles the short-word junk,
  and forcing `-min` would create false adjacencies by skipping words.

### A separate stream, frequency-ordered
- Like emails and usernames, phrases never touch the stdout wordlist: they go to
  the `-p` file or a top-20 stderr preview, so a piped run stays clean. They are
  ordered by frequency (reusing `output.WriteWordlist` with SortFreq) because the
  signal here is recurrence, not within-site distinctiveness. `-p` alone implies
  `-phrases 2`; `-phrases 1` is rejected as a misuse (that is the wordlist).
  Built in two focused commits (extract package; CLI/output wiring), each with
  tests and the full local gate green.

### What the v0.5.0 review caught
A two-reviewer adversarial pass (phrase logic; CLI wiring) found no wrong-output
bugs or regressions, and three worthwhile hardening fixes:
- The sliding window was a 2-index sub-slice (`toks[i:i+N]`), so it kept spare
  capacity. A `keep` predicate that appended to its argument could scribble into
  the shared token array and corrupt later windows. Made it a 3-index slice
  (`toks[i:i+N:i+N]`) — appends now reallocate. Latent (the shipped predicate is
  read-only) but `NewPhraseCounter` takes an arbitrary predicate, so it is fixed
  and regression-tested with a deliberately append-happy predicate.
- `-phrases` validation rejected only `1`; a negative (`-phrases -1`) fell
  through to "off" with exit 0, contradicting the ">= 2" contract. Now any
  non-zero value below 2 fails fast.
- Corrected the `Add` doc comment: phrases use raw `Tokenize`, not the wordlist's
  `Filter`, so they intentionally keep digits/short tokens ("launch 2024").

## 2026-12-10 — blocklist replaces TF-IDF ranking (internal/blocklist, v0.6.0)

### Context: distinctiveness ranking optimized the wrong thing
- `-sort signal` scored each word by `(1+log tf) × log((N+1)/df) × signalBoost`.
  A live demo exposed two structural failures the knobs could not fix:
  1. The company name, on *every* page, scored df≈N → idf≈0 → **buried**, even
     though it is the single most likely password seed.
  2. Rare-but-generic words ("founded", "engineers", "day") scored high purely
     for being page-rare, so filler was *promoted*.
  "Distinctive within this site" is simply not the same objective as "specific
  to this org and plausibly in a password". No weighting of TF-IDF reconciles
  them, because a wanted term ("warehouse") and an unwanted one ("founded") can
  sit at the same frequency.

### Decision: drop the score, block the common words
- One behavior, no `-sort` switch: crawl → drop every word on a common-words
  blocklist → order by raw site frequency. Simple and explainable; the whole
  TF-IDF `internal/score` package was deleted.
- Frequency ordering fixes failure (1) for free: a frequent term (company name,
  flagship product) rises to the top instead of being penalized for ubiquity.
- Coined terms (product names in no dictionary) are on no blocklist, so they
  always survive — the highest-value, generic-list-can't-have-it seeds.

### Why a frequency list, NOT a dictionary
- Tested the system dictionary (/usr/share/dict/words, 235k): it is backwards in
  both directions — it lacks inflections so it *keeps* "founded"/"builds", and it
  contains real jargon so it *blocks* "zephyr"/"palisade"/"warehouse"/"servo".
  A bigger list is worse, not better.
- The right list is the few-thousand *most frequent* English words (which include
  inflected forms). Embedded google-10000-english (no-swears, MIT; derived from
  the Google Web Trillion Word Corpus) as internal/blocklist/common.txt, unioned
  with the small web-chrome/asset stopword list carried over from score.
- Calibration against the demo: the junk ("founded" 4850, "engineers" 4027,
  "builds" 8427, "day" 113, "index" 275) is all inside 10k; the jewels
  (swiftsort, palletizing, conveyor, zephyr, palisade, servo) are in no list.
  Honest collateral: generic industry nouns that are also common English
  ("warehouse" 4637, "logistics" 6111, "cold", "chain") are dropped too — there
  is no frequency cutoff that separates them from same-frequency filler. Accepted
  the aggressive default (kill filler) since distinctive names survive regardless
  and the lost nouns are generic enough to be in any baseline list anyway.

### Supporting choices
- **Force-keep the target's own host labels** (targetKeepSet): a company whose
  name IS a common word ("apple", "shell") must not be blocklisted away. Labels
  of the start URL's host, minus "www" and the final TLD label, are kept. Multi-
  part suffixes (co.uk) are not special-cased — at most one extra generic label
  may be kept, harmless for a wordlist.
- **Fold Page.Signal (title/meta/headings/alt) into the word count**, so
  `<meta keywords>` and heading vocabulary are still harvested — but the URL path
  is NO LONGER mined (it leaked slug stems like "index"). Dropping the URL-path
  signal is the fix for that long-standing noise.
- **Phrases keep the SMALL stopword set** (blocklist.IsStopword), not the big
  common list: a phrase like "cold chain" or "zephyr falls" must survive even
  though its parts are common words. Only all-function-word groups ("of the")
  are dropped.
- **`-common <file>`** overrides the built-in list (smaller top-N to keep more
  jargon, or a non-English list); **`-exclude`** still subtracts a baseline on
  top. Documented that `-exclude` + `-mutate` drops a base before its variants,
  so `-exclude` is a trim, not a default.
- **Consequence:** "admin"/"secret"/"password"-style words, which the old small
  stopword list deliberately kept, are now in the common list and dropped from
  the wordlist. Correct under the new philosophy — they are generic and already
  in every baseline list — and they remain non-stopwords, so phrases containing
  them still form.

### What the v0.6.0 review caught
Two adversarial reviewers (blocklist pipeline; output + tests) found no
wrong-wordlist logic bugs, but one important edge case and some polish:
- **Empty `-common` file silently reverted to the full built-in list** — the
  opposite of the flag's intent, with no warning. `loadWordSet` returned nil for
  a blank file (fine for `-exclude`, wrong for `-common`), and it did not skip
  `#` comments, so a comment-only file became a junk non-nil set. Fixed:
  `loadWordSet` now skips `#` lines (like the built-in parser), and an empty
  `-common` file is a hard error instead of a silent fall-back.
- **force-keep over-kept host labels** — the first cut kept every label except
  `www` and the final one, so `blog.example.com` resurrected "blog" and
  `shop.example.co.uk` kept "shop"/"co". Switched `targetKeepSet` to the
  public-suffix list (already a dependency): it now keeps exactly the
  registrable domain's leftmost label (the org name), nothing else.
- **A vacuous `-common` test** — every assertion passed whether `-common`
  replaced or merely added to the built-in list. Rewritten to assert a built-in
  common word ("water", not a stopword) *survives* under `-common`, which only
  holds under replace semantics.
- Clarified the `-common` help text (the small stopword set still applies) and a
  stale `internal/output` doc comment ("frequency/alphabetical ordering").
- Confirmed intended, not changed: `-exclude` under `-mutate` curates the base
  seeds (then expands), it does not filter mutated variants; this is the
  documented curate-then-mutate model.

## 2026-12-10 — v0.7.0: wider harvesting + weakness fixes

A round of coverage/quality work driven by gaps found while demoing v0.6.0.

### Harvest HTML comments and inline script/JSON string literals
- The parser read only visible text + structural signal, so two rich sources of
  org vocabulary were invisible: developer HTML comments (legacy system names,
  TODOs) and inline `<script>`/JSON config (codenames, env/service names). A live
  demo confirmed `KestroVault` (a comment) and `bluefin` (a script string) were
  being missed.
- Both are now folded into the page's `Signal` stream (counted as words, never
  into `Text`, so phrase extraction — which reads `Text` only — stays clean).
- Scripts: only string LITERAL contents are taken (`scriptStrings`), not code
  identifiers, so generic JS tokens (`function`, `getElementById`) don't leak in;
  external `src=` scripts aren't fetched. Inert containers (template/svg/style/
  noscript) are skipped for comments and scripts alike. The inert-mark in the
  walk moved to AFTER the element's own harvest so a `<script>` reads its parent
  context.

### Optional sitemap seeding (-sitemap)
- A link crawl misses orphan/deep pages. `-sitemap` seeds from `/sitemap.xml`
  and `robots.txt` `Sitemap:` directives. robots.txt is read ONLY for the
  sitemap hint here — Disallow enforcement stays the separate `-robots` job.
- A `<sitemapindex>` is followed one level deep. Seeds enter at depth 0 (their
  links then follow to `-depth`). Hard caps bound fan-out (5000 URLs, 50 child
  sitemaps, 10 MiB/doc). Off by default, matching `-robots`/`-insecure`: it
  makes extra requests and can widen a crawl. `parseSitemapLocs` matches local
  element names so it tolerates the XML namespaces real sitemaps carry.

### Person names → usernames, not the wordlist
- A byline surname ("okafor") was landing in the wordlist (weak material) and
  never in usernames (where it is a strong guess). The parser now captures
  `<meta name="author">` as `Page.Authors`; cmd tokenizes those plus any
  `-names` values and subtracts the tokens from the wordlist, while deriving
  them into usernames. Deterministic sources only (author meta + `-names`), no
  body-text name guessing — that would be error-prone.
- Risk: an author meta that names a brand, not a person, would lose that token
  from the wordlist. Mitigated by the existing force-keep of the registrable
  domain label (so the primary company name is always protected); accepted and
  documented, since author meta almost always names a person.

### Tighten phrase edges with a function-word list (NOT the stopword bag)
- The old phrase rule dropped only all-stopword groups, leaking edge padding
  ("at hello", "team at", "and high"). New rule: drop a phrase whose first or
  last word is a pure function word.
- Key subtlety discovered via a failing test: the small stopword set mixes true
  function words with web-chrome CONTENT words ("sort", "home", "contact").
  Using it for edge-trimming wrongly killed "swift sort" (sort is UI chrome).
  So edge-trimming uses a NEW curated `blocklist.IsFunctionWord` set
  (articles/prepositions/conjunctions/pronouns/auxiliaries only) — grammatical
  glue that is never a desirable phrase anchor. Interior function words are kept
  ("cash on delivery"). `IsStopword` now serves only the `-common` override.

### v0.7.0 adversarial review — remediation

A three-reviewer adversarial pass (parser / sitemap / name-routing+phrases) over
the v0.6.0..HEAD diff found the parser clean and surfaced the following, all
fixed before tagging:

- **Name routing redesigned (2 regressions).** The first cut subtracted ALL
  person tokens — author bylines included — from the wordlist. Reviewer showed
  two regressions: (a) on an IP/localhost target `targetKeepSet` is empty, so a
  brand in `<meta name="author">` ("Swiftsort Team") had "swiftsort" silently
  dropped — the force-keep that was supposed to protect it does nothing there;
  (b) author tokens were dropped even when no usernames were emitted (`-u`/`-names`
  absent), i.e. routed to nowhere — data loss in the default run. Fix: author
  bylines are now PURELY ADDITIVE to usernames and are never subtracted from the
  wordlist; only the explicit `-names` tokens are removed (and they are always
  also emitted as usernames). The removal is now always operator-driven, so it
  can never surprise. A byline surname left in the wordlist is defensible
  material anyway.
- **Sitemap scope-escape / SSRF (important).** Only PAGE URLs were scope-checked
  (in addPage). The sitemap DOCUMENT fetches were not: a `Sitemap:` directive in
  robots.txt, and a `<sitemapindex>` child `<loc>`, were fetched verbatim — so a
  hostile or compromised sitemap could make kyoshin GET an arbitrary host
  (169.254.169.254, an internal admin box, an attacker collector), carrying the
  target's configured User-Agent and `-H` headers (e.g. Authorization/Cookie)
  off-origin. Fix: a new `inScopeDoc` resolves every directive/child URL against
  its document base and scope-checks it BEFORE fetching; off-scope docs are
  dropped. Resolving against the base also fixes relative `Sitemap:` directives
  and relative child locs for free. Locked by a regression test that points
  robots.txt + a sitemap index at an off-host (localhost-aliased) server and
  asserts its hit counter stays zero — verified to fail (2 fetches) without the
  gate.
- **Sitemap document fan-out bounded (important).** `maxSitemapIndexFetches`
  bounded only index children; the number of top-level `Sitemap:` documents was
  unbounded (robots.txt is capped by bytes, not line count), so a crafted
  robots.txt of ~50k Sitemap: lines meant ~50k fetches. Added `maxSitemapDocs`
  (100) as a single total-document-fetch budget across robots directives, the
  conventional /sitemap.xml, and index children.
- **Gzipped sitemaps (minor, fixed).** `.xml.gz` sitemaps are served as gzip
  CONTENT (not transfer-encoding), so the HTTP client does not auto-decompress
  them and the XML parser saw raw gzip → zero seeds. Added `maybeGunzip` (magic
  byte sniff, bounded, falls back to raw bytes on any error) in front of the
  parser. This is a common real-world case.
- **Phrase edge list (minor, fixed).** `functionWords` was missing the core
  preposition "for" plus the determiner/quantifier class; added
  `for`/`all`/`any`/`some`/`more`/`most`/`each`/`every`/`either`/`neither`/`such`/`same`
  and `here`, so edge padding like "apply for", "more info", "all rights" is
  trimmed. No content word was misclassified as a function word.

Deferred (noted, not fixed): sitemap `<loc>` scope is port-blind (pre-existing
in scope.go `inScope`, which compares host only — affects all links, not just
sitemaps; same-host other-port is normally in scope for a host engagement), and
non-UTF-8-declared sitemaps fail (CharsetReader is nil; sitemaps.org mandates
UTF-8, so impact is negligible).

## 2026-12-11 — v0.8.0: 1.0-readiness hardening

The push to make the repo publishable at 1.0. Each item shipped as its own
focused commit with a teeth-bearing test and the full local gate green.

### Emails and usernames harvested from comments and inline JS (C1)
- Words already came from HTML comments and inline script/JSON literals (v0.7.0),
  but the email collector still scanned only the visible body — so an address in
  `<!-- ping devops@acme -->` or an inline `{"owner":"ci-bot@acme"}` was missed,
  and since usernames derive from emails, the login candidate was lost with it.
  The per-page loop now feeds both `Text` and `Signal` to the email collector.

### Strip credentials on an https→http downgrade redirect (A1)
- Go's `http.Client` strips sensitive headers across a redirect to a different
  host, but NOT across a scheme downgrade on the same host. A target redirecting
  `https://host` → `http://host` would therefore resend a `-H` Authorization or
  Cookie in cleartext. `checkRedirect` now deletes the configured headers plus
  the standard auth set when it sees https→http, and logs the strip.

### SSRF guard: refuse private IPs for a public-hostname target (A2)
- kyoshin follows links and (with `-sitemap`) sitemap locs, resolving whatever
  host they name. A public hostname that resolves — or rebinds via DNS — to a
  private, loopback, link-local or cloud-metadata address (169.254.169.254) could
  make kyoshin fetch an internal service while carrying the target's `-H` headers.
  A guarded `DialContext` now resolves each dialled host and refuses any
  non-public IP. It is installed ONLY when the start target is a public hostname
  and no proxy is set — localhost/IP lab targets and `-proxy` runs are
  unaffected — and `-allow-private` overrides it. The existing suite runs against
  127.0.0.1 httptest servers and still passes, confirming lab targets are exempt.

### Decode non-UTF-8 pages before parsing (A4) — and why not x/text
- `golang.org/x/net/html` assumes UTF-8, so a Latin-1 or Windows-1252 page had
  its non-ASCII vocabulary turned into replacement runes. The obvious fix,
  `golang.org/x/net/html/charset`, transitively pulls in `golang.org/x/text`
  (encoding, transform, …) — a SECOND external module, which the project's hard
  "stdlib + golang.org/x/net only" rule forbids. So decode.go is a stdlib-only
  decoder driven by the Content-Type charset and/or a BOM, covering UTF-8,
  UTF-16 (LE/BE), ISO-8859-1 and Windows-1252 — the Western encodings that are
  the common case. Trade-off: legacy CJK charsets (Shift-JIS, GBK, EUC, Big5) are
  passed through undecoded. Full CJK support would mean adding x/text; declined,
  because the single-dependency rule is a deliberate, defensible constraint and
  Western encodings cover the overwhelming majority of real targets. Flagged for
  the owner to override if a future engagement needs CJK.

### Warn on likely JavaScript (SPA) targets
- kyoshin reads only server-delivered HTML and does not execute JavaScript, so a
  React/Vue/Angular shell yields an almost-empty body. Rather than silently emit
  a tiny list, the run now sums readable words across the crawl and prints a
  one-line stderr warning when pages were fetched but under 20 words were found.
  It is advisory (warning a genuinely tiny real site is low-harm) and resolves
  the "SPA decision" earlier versions listed as the main open coverage gap. True
  SPA rendering would need a headless browser — out of scope for a single static
  binary with one dependency.

### Single-source the version behind -version
- The version lived in three hardcoded strings (a const, the `-ua` default, and
  the crawl package's fallback UA). It is now one `var version`, overridable at
  release via `-ldflags "-X main.version=..."`; the User-Agent derives from it,
  and `-version` prints it. `resolveVersion` prefers a clean release tag from the
  build info (so `go install @v1.0.0` reports v1.0.0) but REJECTS VCS
  pseudo-versions and dirty markers — otherwise a local `go build` would leak a
  commit hash into the User-Agent sent to targets. The crawl package's fallback
  UA no longer carries a stale version.

### go.mod floor and the Intel-Mac target
- The module uses no language feature past its dependency's floor, so the `go`
  directive dropped from an arbitrary 1.27.1 to 1.26.0 — exactly what
  `golang.org/x/net v0.64.0` requires. The dependency caps how low it can go;
  downgrading x/net to allow a lower floor was rejected, since v0.64.0 is the
  version that cleared govulncheck. The `toolchain` pin stays (and is bumped to
  go1.27.5 this release — see below), so default (`GOTOOLCHAIN=auto`) builds
  still fetch the CVE-patched standard library; only a deliberate
  `GOTOOLCHAIN=local` build on an older Go uses that Go's stdlib. `darwin/amd64` (Intel Mac) joined the cross-compile matrix — five
  targets now, all `CGO_ENABLED=0`.

### Output contract locked
- The default stdout wordlist pipes straight into hashcat/John, so its shape is a
  contract: UTF-8, LF endings, one token per line, no blank lines, no surrounding
  whitespace, de-duplicated. A golden test in cmd asserts these invariants and
  the output package documents them, so a future formatting change cannot
  silently break downstream cracking. (`-count` is the one documented exception
  and is not meant for piping.) The README's hashcat example was also corrected:
  stdin candidate mode (`| hashcat … hashes.txt`) takes no trailing `-` and
  cannot apply `-r` rules — rules need a wordlist file argument.

### Clear three more stdlib net/http CVEs (toolchain go1.27.5)
- The 1.0-readiness govulncheck run flagged three net/http vulnerabilities
  reachable through `Crawler.fetch` — GO-2026-7049, GO-2026-7051, GO-2026-7052
  (two in `net/http`, one in its bundled http2) — all fixed in go1.27.5. Bumped
  the `toolchain` directive go1.27.4 → go1.27.5 so default builds pick up the
  patched standard library; govulncheck is clean again. A real fix, not a
  suppression — the same stance as the original v0.1.0 toolchain pin above.

### v0.8.0 adversarial review — remediation

Three parallel reviewers (A1/A2 crawl security; the charset decoder; C1/SPA/
version/cmd) went over the `v0.7.0..HEAD` diff, each refuting findings before
reporting. A1 (credential strip) and the charset decoder came back clean; six
confirmed items were fixed before tagging:

- **SSRF blocklist missed CGNAT and reserved ranges (A2, minor).** `isBlockedIP`
  relied only on Go's stdlib IP predicates, which do not flag 100.64.0.0/10
  (carrier-grade NAT, routed internally by cloud VPCs — a real pivot target),
  192.0.0.0/24, 198.18.0.0/15, the TEST-NET ranges, 240.0.0.0/4 (incl. the
  255.255.255.255 broadcast) or 2001:db8::/32. Added an explicit CIDR table
  (`extraBlockedCIDRs`) checked alongside the predicates, with a regression test.
- **Ambient proxy env var bypassed the guard (A2, minor).** With no `-proxy` the
  guard was installed, but `tr.Proxy` stayed `http.ProxyFromEnvironment`, so an
  ambient `HTTPS_PROXY` routed every dial through the proxy and the target IP was
  never vetted — false assurance. When the guard is active, `tr.Proxy` is now
  nil (the operator did not ask for a proxy) and a one-line warning is logged if
  a proxy env var is present; `-proxy` stays the explicit, guard-exempt way to
  proxy.
- **Mixed public/private A records over-blocked (A2, minor).** The dialer refused
  the whole host if ANY resolved IP was non-public, so a legitimate public host
  that also advertised a private record (split-horizon) was unreachable. It now
  dials the first PUBLIC address (still the exact vetted IP, so no rebind window)
  and refuses only when no resolved address is public.
- **Email regex harvested asset refs (C1, minor).** Now that script/comment text
  is scanned for emails, the pragmatic regex matched asset/bundle references like
  `logo@2x.png` and `app@1.2.min.js`, polluting the email and derived-username
  output. Matches whose final label is a static-asset extension (never a real
  TLD) are now dropped (`looksLikeAsset`), with a regression test.
- **SPA word count was cumulative (minor).** The warning triggered on a total
  under 20 words across all pages, so detection got WEAKER as more empty shells
  were crawled (and a multi-page SPA eventually stopped warning). Changed to a
  per-page average (`spaLikely`, floor 10 words/page), unit-tested.
- **errcheck lint nit.** A test handler used an unchecked `w.Write`; switched to
  the `io.WriteString` form the rest of the suite uses.

Documented, not changed: the charset decoder does not consult an in-document
`<meta charset>` (only the HTTP Content-Type + BOM), so a legacy page that
declares its encoding solely in a meta tag is passed through as UTF-8 — the same
class as the intentional CJK passthrough, negligible for real targets. And
`resolveVersion` rejects a `vN.N.N+incompatible` build-info version (falls back
to the compiled-in var); kyoshin uses a normal module path, so that form does not
arise in practice.

## 2026-12-12 — Rename to kyoshin (1.0 readiness)

### Final name: "kyoshin"
- Context: with the technicality finished and 1.0 in sight, the `cobweb` working
  name had to be resolved before publishing. `cobweb` is taken in exactly the
  places a publish surfaces — the Go module ecosystem (three existing `cobweb`
  repos) and Docker Hub — even though the pentest-wordlist domain itself is clear.
- Options weighed: Latin/Greek (aranea, tela, rete, indago, mitos), Japanese
  spider words (kumo, jorogumo, kumonosu), coinages (kumoshin, kumoka), and
  cool-sounding words chosen mainly for mouthfeel (hibana, kyoshin).
- Choice: **kyoshin.**
- Why:
  - **Clear to own.** A GitHub / pkg.go.dev / Docker Hub clash check found no
    tool, repo, or image named `kyoshin`; the only match is an unrelated Japanese
    education company, which does not collide with a security CLI. This is the
    exact problem that ruled out `cobweb` and `kumo`.
  - **Meaning.** `kyoshin` (きょうしん) is a real Japanese reading spanning two
    kanji — 共振 ("resonance / sympathetic vibration") and 狂信 ("fanaticism").
    We lean on 共振: a crawler that picks up a target's own vocabulary and
    amplifies it into a wordlist is, loosely, resonance.
  - **Ergonomics.** Short, lowercase, two clean syllables; easy to say and type
    as a command.
- Mechanics: module path `github.com/Yokai0l/cobweb` →
  `github.com/Yokai0l/kyoshin`; `cmd/cobweb` → `cmd/kyoshin`; binary, flag
  set, User-Agent default, usage text, robots product token, and all docs
  updated. The local working-directory name is cosmetic and left to the operator.
- Related: the startup banner (`cmd/kyoshin/banner.go` + embedded `banner.txt`),
  man page (`man/kyoshin.1`), and packaging were added as part of the same 1.0
  push.
