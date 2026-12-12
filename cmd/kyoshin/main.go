// Command kyoshin crawls a website you are authorized to test and builds a
// custom wordlist from the site's own vocabulary, for feeding password crackers
// such as hashcat or John the Ripper. This file wires command-line flags to the
// internal/crawl engine.
//
// Authorized use only: run kyoshin against systems you own or have explicit
// written permission to test. See README.md.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/Yokai0l/kyoshin/internal/blocklist"
	"github.com/Yokai0l/kyoshin/internal/crawl"
	"github.com/Yokai0l/kyoshin/internal/extract"
	"github.com/Yokai0l/kyoshin/internal/mutate"
	"github.com/Yokai0l/kyoshin/internal/output"
)

// version is kyoshin's release version. It is a var, not a const, so a release
// build can stamp the real value with -ldflags "-X main.version=1.0.0".
var version = "1.0.0"

// resolveVersion returns the version to report. A versioned install
// ("go install .../kyoshin@v1.0.0") records a clean tag in the build info, which
// wins. A local "go build" records a "(devel)" marker or a VCS pseudo-version
// like v0.8.1-0.20260101...-abcdef+dirty, which would make an ugly User-Agent,
// so those fall back to the compiled-in var. (A rare "vN.N.N+incompatible" tag
// is likewise rejected by the "+" filter and falls back to the var; kyoshin uses
// a normal module path, so that form does not arise in practice.)
func resolveVersion() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		v := bi.Main.Version
		if v != "" && v != "(devel)" && !strings.Contains(v, "+") && !containsTimestamp(v) {
			return strings.TrimPrefix(v, "v")
		}
	}
	return version
}

// containsTimestamp reports whether s has a run of 14+ digits — the signature of
// a Go module pseudo-version's embedded timestamp (vX.Y.Z-0.20060102150405-...).
// Clean release tags (v1.0.0, v1.0.0-rc1) never have one.
func containsTimestamp(s string) bool {
	run := 0
	for _, r := range s {
		if r >= '0' && r <= '9' {
			if run++; run >= 14 {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}

// spaMinWordsPerPage is the readable-words-per-page floor below which a crawl is
// treated as a likely client-rendered app (SPA).
const spaMinWordsPerPage = 10

// spaLikely reports whether a crawl that fetched pages found so little readable
// text per page that the target is probably a client-rendered JavaScript app.
// Averaging per page (not one cumulative total) keeps detection from weakening
// as more empty SPA shells are crawled.
func spaLikely(visibleWords, pages int) bool {
	return pages > 0 && visibleWords/pages < spaMinWordsPerPage
}

const authorizedUseNotice = "kyoshin is for AUTHORIZED security testing only. " +
	"Crawl systems you own or have explicit permission to test."

func main() {
	// Bind SIGINT to a context so Ctrl-C stops the crawl gracefully instead of
	// killing the process and losing everything collected so far.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// headerFlag collects repeatable -H "Name: Value" flags into an http.Header.
type headerFlag struct {
	h http.Header
}

func (f *headerFlag) String() string { return "" }

func (f *headerFlag) Set(v string) error {
	i := strings.IndexByte(v, ':')
	if i < 0 {
		return fmt.Errorf("header must be in \"Name: Value\" form, got %q", v)
	}
	name := strings.TrimSpace(v[:i])
	if name == "" {
		return fmt.Errorf("header has an empty name: %q", v)
	}
	if f.h == nil {
		f.h = http.Header{}
	}
	f.h.Add(name, strings.TrimSpace(v[i+1:]))
	return nil
}

// run is the real entry point, written to be testable: it takes its args and
// output streams explicitly and returns a process exit code.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("kyoshin", flag.ContinueOnError)
	fs.SetOutput(stderr)

	ver := resolveVersion()

	var (
		showVersion = fs.Bool("version", false, "print the kyoshin version and exit")

		depth     = fs.Int("depth", 2, "max link hops from the start URL")
		pages     = fs.Int("pages", 0, "max pages to fetch (0 = unlimited)")
		workers   = fs.Int("workers", 10, "number of concurrent fetchers")
		delay     = fs.Duration("delay", 0, "politeness delay between requests, per worker (e.g. 200ms)")
		timeout   = fs.Duration("timeout", 10*time.Second, "per-request timeout")
		ua        = fs.String("ua", "kyoshin/"+ver, "User-Agent header")
		scopeStr  = fs.String("scope", "domain", "crawl scope: domain | subdomains")
		proxy     = fs.String("proxy", "", "outbound HTTP(S) proxy URL (optional)")
		insecure  = fs.Bool("insecure", false, "skip TLS certificate verification (dangerous; off by default)")
		allowPriv = fs.Bool("allow-private", false, "allow connecting to private/loopback/link-local IPs when the target is a public hostname (auto-allowed for localhost/IP targets)")
		robotsOn  = fs.Bool("robots", false, "respect each host's robots.txt (off by default; robots.txt is advisory, not an access control)")
		sitemapOn = fs.Bool("sitemap", false, "also seed the crawl from the host's sitemap.xml and robots.txt Sitemap: directives (off by default)")

		minLen      = fs.Int("min", 3, "minimum word length (shorter words are dropped)")
		maxLen      = fs.Int("max", 0, "maximum word length (0 = no maximum)")
		lower       = fs.Bool("lower", false, "lowercase all words")
		withNumbers = fs.Bool("with-numbers", false, "keep words containing digits")

		wFile = fs.String("w", "", "write the wordlist to this file instead of stdout")
		eFile = fs.String("e", "", "write collected emails to this file")
		count = fs.Bool("count", false, "prefix each word with its frequency (for inspection)")

		commonFile  = fs.String("common", "", "replace the built-in common-words list with this file (one word per line; the small web-chrome/function-word set still applies)")
		excludeFile = fs.String("exclude", "", "also subtract words in this file (e.g. rockyou.txt) from the wordlist; matched case-insensitively")
		top         = fs.Int("top", 0, "keep at most N words after ordering and exclusion (0 = all)")

		uFile = fs.String("u", "", "write candidate usernames (from email local-parts and -names) to this file")
		names = fs.String("names", "", "comma-separated real names to expand into usernames (first.last, flast, f.last, firstl)")

		phrasesN = fs.Int("phrases", 0, "also extract N-word phrases (n-grams); N must be >= 2; 0 = off")
		pFile    = fs.String("p", "", "write extracted phrases to this file (otherwise a top-20 preview on stderr); implies -phrases 2")

		mutateOn = fs.Bool("mutate", false, "expand the wordlist with simple mutations (years, leetspeak, capitalization, !/123 suffixes)")
		yearsArg = fs.String("years", "", "when mutating, years to append: range \"2019-2026\" or list \"2023,2024\" (default: the last 10 years)")
	)
	hdr := &headerFlag{}
	fs.Var(hdr, "H", "extra request header \"Name: Value\" (repeatable)")

	fs.Usage = func() {
		fmt.Fprintf(stderr, "kyoshin %s — custom wordlist crawler\n\n", ver)
		fmt.Fprintf(stderr, "%s\n\n", authorizedUseNotice)
		fmt.Fprintf(stderr, "Usage:\n  kyoshin [flags] <start-url>\n\nFlags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0 // -h/-help: flag already printed usage
		}
		return 2
	}

	if *showVersion {
		fmt.Fprintln(stdout, ver)
		return 0
	}

	rest := fs.Args()
	switch {
	case len(rest) == 0:
		// Bare invocation: a welcome splash (banner, what it is, where to go
		// next) — deliberately NOT the full -h usage. Asking "what is this?" is
		// not an error, so exit 0.
		printSplash(stderr, ver)
		return 0
	case len(rest) > 1:
		fmt.Fprint(stderr, "error: expected exactly one start URL\n\n")
		fs.Usage()
		return 2
	}
	startURL := rest[0]

	mode, err := crawl.ParseScopeMode(*scopeStr)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	// Load optional word-list files up front so a bad path fails before crawling.
	// -common overrides the built-in common-words blocklist; -exclude is an extra
	// baseline (e.g. rockyou) subtracted on top of it.
	var customCommon map[string]bool
	if *commonFile != "" {
		customCommon, err = loadWordSet(*commonFile)
		if err != nil {
			fmt.Fprintf(stderr, "error: reading -common file: %v\n", err)
			return 2
		}
		// An empty/blank/comment-only file would otherwise leave customCommon nil
		// and silently fall back to the FULL built-in list — the opposite of what
		// -common is for. Treat it as the user error it almost always is.
		if customCommon == nil {
			fmt.Fprintf(stderr, "error: -common file %q has no words\n", *commonFile)
			return 2
		}
	}
	var excludeSet map[string]bool
	if *excludeFile != "" {
		excludeSet, err = loadWordSet(*excludeFile)
		if err != nil {
			fmt.Fprintf(stderr, "error: reading -exclude file: %v\n", err)
			return 2
		}
	}

	// isCommon decides whether a crawled word is generic and should be dropped.
	// By default it is the built-in blocklist (common English + web chrome). With
	// -common the supplied list replaces the common half, but the built-in
	// web-chrome/stopword terms still apply.
	isCommon := blocklist.Blocked
	if customCommon != nil {
		isCommon = func(w string) bool {
			return customCommon[strings.ToLower(w)] || blocklist.IsStopword(w)
		}
	}

	// Resolve the phrase group size: -p implies -phrases 2. 0 is off; any other
	// value below 2 (1, or a negative) is a misuse (that is just the wordlist).
	phraseN := *phrasesN
	if phraseN == 0 && *pFile != "" {
		phraseN = 2
	}
	if phraseN != 0 && phraseN < 2 {
		fmt.Fprint(stderr, "error: -phrases must be >= 2 (1-word \"phrases\" are just the wordlist)\n")
		return 2
	}

	// Validate -years up front (before crawling) so a typo fails fast. The
	// default range, when -mutate is given without -years, is the last 10 years.
	var mutateOpts mutate.Options
	if *mutateOn {
		ys := *yearsArg
		if ys == "" {
			y := time.Now().Year()
			ys = fmt.Sprintf("%d-%d", y-10, y)
		}
		years, yerr := mutate.ParseYears(ys)
		if yerr != nil {
			fmt.Fprintf(stderr, "error: %v\n", yerr)
			return 2
		}
		mutateOpts = mutate.Options{
			Years:      years,
			Leet:       true,
			Capitalize: true,
			Suffixes:   mutate.DefaultSuffixes,
		}
	}

	cfg := crawl.Config{
		StartURL:      startURL,
		Depth:         *depth,
		MaxPages:      *pages,
		Workers:       *workers,
		Delay:         *delay,
		Timeout:       *timeout,
		UserAgent:     *ua,
		Scope:         mode,
		Headers:       hdr.h,
		Proxy:         *proxy,
		Insecure:      *insecure,
		AllowPrivate:  *allowPriv,
		RespectRobots: *robotsOn,
		Sitemap:       *sitemapOn,
		Logf: func(format string, a ...any) {
			fmt.Fprintf(stderr, format+"\n", a...)
		},
	}

	c, err := crawl.New(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	// Startup banner — stderr only, TTY-gated, so a piped wordlist on stdout stays
	// byte-clean. Shown only for a real crawl: -version, -h, and usage errors all
	// return before this point.
	printBanner(stderr)

	if *insecure {
		fmt.Fprint(stderr, "warning: TLS certificate verification disabled (-insecure)\n")
	}
	crawlNote := ""
	if *robotsOn {
		crawlNote += " robots=on"
	}
	if *sitemapOn {
		crawlNote += " sitemap=on"
	}
	fmt.Fprintf(stderr, "crawling %s (scope=%s depth=%d workers=%d%s)\n", startURL, mode, *depth, *workers, crawlNote)

	started := time.Now()
	result, err := c.Run(ctx)
	elapsed := time.Since(started).Round(time.Millisecond)
	// A context cancellation (Ctrl-C) is a graceful stop, not a failure: we
	// still print whatever was collected before exiting.
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	// Extract candidate words and email addresses from every crawled page.
	opts := extract.Options{Min: *minLen, Max: *maxLen, Lower: *lower, WithNumbers: *withNumbers}
	counter := extract.NewCounter(opts)
	emails := extract.NewEmailSet()
	var phrases *extract.PhraseCounter
	if phraseN >= 2 {
		phrases = extract.NewPhraseCounter(extract.PhraseOptions{N: phraseN, Lower: *lower}, phraseKeep)
	}
	for i := range result.Pages {
		counter.Add(result.Pages[i].Text)
		// Also harvest the page's structural text (title, meta description/
		// keywords, headings, image alt, HTML comments, inline script/JSON string
		// literals). These carry high-value vocabulary that may not appear in the
		// body — notably <meta keywords>. The URL path is deliberately NOT mined
		// here (it leaked slug stems like "index").
		counter.Add(result.Pages[i].Signal)
		// Scan the signal text for emails too, not just the visible body: addresses
		// are routinely buried in HTML comments ("<!-- ping devops@acme -->") and
		// inline JSON/JS config. Usernames are derived from the collected emails, so
		// an address missed here is also a missed login candidate.
		emails.AddText(result.Pages[i].Text)
		emails.AddText(result.Pages[i].Signal)
		for _, m := range result.Pages[i].Mailtos {
			emails.AddMailto(m)
		}
		if phrases != nil {
			phrases.Add(result.Pages[i].Text)
		}
	}

	// SPA heuristic: if the crawl fetched pages but found little readable text PER
	// PAGE, the target is probably a client-rendered app (React/Vue/Angular).
	// kyoshin reads only server-delivered HTML and does not execute JavaScript, so
	// warn that the real vocabulary may be hidden behind a script bundle it cannot
	// run.
	visibleWords := 0
	for i := range result.Pages {
		visibleWords += len(strings.Fields(result.Pages[i].Text))
	}
	if n := len(result.Pages); spaLikely(visibleWords, n) {
		fmt.Fprintf(stderr, "warning: crawled %d page(s) but found only %d words of readable text (~%d per page); if this is a JavaScript app, kyoshin cannot see client-rendered content (it does not execute JS)\n", n, visibleWords, visibleWords/n)
	}

	counts := counter.Counts()
	found := emails.Emails()

	// Author bylines found on the site (<meta name="author">) are added to the
	// username candidates below — people who work there are strong login guesses.
	// They are deliberately NOT subtracted from the wordlist: author meta is
	// frequently a brand or team ("Acme Corp", "Swiftsort Team"), not a person,
	// and on an IP/localhost target (where targetKeepSet is empty and the
	// force-keep cannot protect it) subtracting it would quietly drop a
	// distinctive brand token. A byline surname left in the wordlist is defensible
	// material anyway. Only names the operator supplies with -names — an explicit
	// "these are people" signal — are removed from the wordlist (and also emitted
	// as usernames), so the removal is always deliberate and never a surprise.
	var authorNames []string
	for i := range result.Pages {
		authorNames = append(authorNames, result.Pages[i].Authors...)
	}
	nameTokens := make(map[string]bool)
	for _, n := range strings.Split(*names, ",") {
		for _, tok := range extract.Tokenize(n) {
			nameTokens[strings.ToLower(tok)] = true
		}
	}

	// Drop generic words: anything in the common-words blocklist, plus the
	// explicit -names tokens, is removed — so what remains is the site's own
	// vocabulary. The target's own host labels are force-kept, so a company whose
	// name is itself a common word ("apple", "shell") is never filtered away.
	keep := targetKeepSet(startURL)
	for w := range counts {
		lw := strings.ToLower(w)
		if keep[lw] {
			continue
		}
		if isCommon(w) || nameTokens[lw] {
			delete(counts, w)
		}
	}

	// Wordlist: stdout by default, or the -w file.
	wordlistW := stdout
	if *wFile != "" {
		f, ferr := os.Create(*wFile)
		if ferr != nil {
			fmt.Fprintf(stderr, "error: creating -w file: %v\n", ferr)
			return 1
		}
		defer func() { _ = f.Close() }()
		wordlistW = f
	}

	// One wordlist, ordered by site frequency. -exclude subtracts a baseline and
	// -top caps the list. With -mutate we curate first (order, exclude, cap) and
	// only then expand the survivors, so mutation never multiplies filler.
	var wordlistLen int
	var werr error
	if *mutateOn {
		words, base := curate(counts, excludeSet, *top)
		words, expanded := expandOrdered(words, base, mutateOpts)
		wordlistLen, werr = output.WriteOrdered(wordlistW, words, expanded, output.WordlistOptions{Count: *count})
	} else {
		wordlistLen, werr = output.WriteWordlist(wordlistW, counts, output.WordlistOptions{
			Count: *count, Exclude: excludeSet, Limit: *top,
		})
	}
	if werr != nil {
		fmt.Fprintf(stderr, "error: writing wordlist: %v\n", werr)
		return 1
	}

	// Emails: the -e file if given, otherwise a short preview on stderr. Either
	// way stdout stays a clean, pipeable wordlist.
	if *eFile != "" {
		f, ferr := os.Create(*eFile)
		if ferr != nil {
			fmt.Fprintf(stderr, "error: creating -e file: %v\n", ferr)
			return 1
		}
		defer func() { _ = f.Close() }()
		if eerr := output.WriteEmails(f, found); eerr != nil {
			fmt.Fprintf(stderr, "error: writing emails: %v\n", eerr)
			return 1
		}
	} else if len(found) > 0 {
		previewList(stderr, "emails", found)
	}

	// Candidate usernames (opt-in): from the local part of collected emails, the
	// author bylines found on the site, and any real names passed with -names,
	// each expanded into common formats. Written to the -u file, or previewed on
	// stderr when only -names was given; stdout stays a clean, pipeable wordlist.
	var usernameCount int
	if *uFile != "" || *names != "" {
		us := extract.NewUsernameSet()
		for _, e := range found {
			us.AddEmail(e)
		}
		for _, nm := range strings.Split(*names, ",") {
			us.AddName(nm)
		}
		// Names discovered on the site (author bylines) become usernames too.
		for _, nm := range authorNames {
			us.AddName(nm)
		}
		list := us.Usernames()
		usernameCount = len(list)
		switch {
		case *uFile != "":
			f, ferr := os.Create(*uFile)
			if ferr != nil {
				fmt.Fprintf(stderr, "error: creating -u file: %v\n", ferr)
				return 1
			}
			defer func() { _ = f.Close() }()
			if uerr := output.WriteUsernames(f, list); uerr != nil {
				fmt.Fprintf(stderr, "error: writing usernames: %v\n", uerr)
				return 1
			}
		case len(list) > 0:
			previewList(stderr, "usernames", list)
		}
	}

	// Phrases (opt-in): multi-word terms, frequency-ordered, to the -p file or a
	// top-20 stderr preview. Like emails/usernames, never to the stdout wordlist.
	var phraseCount int
	if phrases != nil {
		pc := phrases.Counts()
		phraseCount = len(pc)
		if *pFile != "" {
			f, ferr := os.Create(*pFile)
			if ferr != nil {
				fmt.Fprintf(stderr, "error: creating -p file: %v\n", ferr)
				return 1
			}
			defer func() { _ = f.Close() }()
			if _, perr := output.WriteWordlist(f, pc, output.WordlistOptions{}); perr != nil {
				fmt.Fprintf(stderr, "error: writing phrases: %v\n", perr)
				return 1
			}
		} else if phraseCount > 0 {
			previewPhrases(stderr, pc, 20)
		}
	}

	status := "done"
	if result.Stopped {
		status = "interrupted"
	}
	extra := ""
	if *uFile != "" || *names != "" {
		extra += fmt.Sprintf(", %d usernames", usernameCount)
	}
	if phrases != nil {
		extra += fmt.Sprintf(", %d phrases", phraseCount)
	}
	var notes []string
	if customCommon != nil {
		notes = append(notes, "custom common list")
	}
	if excludeSet != nil {
		notes = append(notes, "excluded baseline")
	}
	if *mutateOn {
		notes = append(notes, "mutated")
	}
	if len(notes) > 0 {
		extra += " (" + strings.Join(notes, ", ") + ")"
	}
	fmt.Fprintf(stderr, "%s: crawled %d pages, %d words, %d emails%s in %s\n",
		status, len(result.Pages), wordlistLen, len(found), extra, elapsed)
	return 0
}

// previewList prints a sorted "<label> (<n>):" block to w, each item indented
// two spaces. It backs the stderr previews of emails and usernames shown when
// no output file was given.
func previewList(w io.Writer, label string, items []string) {
	sorted := append([]string(nil), items...)
	sort.Strings(sorted)
	fmt.Fprintf(w, "%s (%d):\n", label, len(sorted))
	for _, s := range sorted {
		fmt.Fprintf(w, "  %s\n", s)
	}
}

// phraseKeep drops a phrase whose first or last word is a pure function word —
// an article/preposition/conjunction/pronoun/auxiliary ("the swift", "team at",
// "contact us", "of the"). Those padding adjacencies are what a sliding window
// throws off. The useful multi-word terms have content words at both ends
// ("cold chain", "swift sort", "real time"); an interior function word is fine
// and often essential ("cash on delivery"). It uses blocklist.IsFunctionWord,
// deliberately NOT the big common-words blocklist nor the web-chrome stopword
// set, so a content word that happens to be generic ("sort", "home") still
// anchors a phrase. It is the keep predicate handed to extract.NewPhraseCounter.
func phraseKeep(words []string) bool {
	if len(words) == 0 {
		return false
	}
	return !blocklist.IsFunctionWord(words[0]) && !blocklist.IsFunctionWord(words[len(words)-1])
}

// previewPhrases prints the most frequent phrases to w (at most limit), highest
// count first, for the stderr preview shown when no -p file is given.
func previewPhrases(w io.Writer, counts map[string]int, limit int) {
	type pc struct {
		phrase string
		n      int
	}
	items := make([]pc, 0, len(counts))
	for p, n := range counts {
		items = append(items, pc{p, n})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].n != items[j].n {
			return items[i].n > items[j].n
		}
		return items[i].phrase < items[j].phrase
	})
	shown := len(items)
	if limit > 0 && shown > limit {
		shown = limit
	}
	if shown < len(items) {
		fmt.Fprintf(w, "phrases (%d, top %d):\n", len(items), shown)
	} else {
		fmt.Fprintf(w, "phrases (%d):\n", len(items))
	}
	for i := 0; i < shown; i++ {
		fmt.Fprintf(w, "  %d  %s\n", items[i].n, items[i].phrase)
	}
}

// loadWordSet reads a wordlist file (e.g. rockyou for -exclude, or a custom
// common-words list for -common) into a set of lowercased words. It streams the
// file so a large list does not cost roughly twice its size in memory; blank
// lines are ignored. An empty or blank-only file yields a nil set, so the
// caller behaves as if the flag were absent.
func loadWordSet(path string) (map[string]bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	set := make(map[string]bool)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		w := strings.ToLower(strings.TrimSpace(sc.Text()))
		if w == "" || strings.HasPrefix(w, "#") {
			continue // skip blanks and comment lines, matching the built-in lists
		}
		set[w] = true
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(set) == 0 {
		return nil, nil // empty/blank file: behave as if -exclude were absent
	}
	return set, nil
}

// curate orders a word->frequency map by descending frequency (with an
// alphabetical tiebreak), drops any word whose lowercase form is in exclude, and
// keeps at most top words (0 = all). It returns the ordered words and their
// counts, ready for -mutate expansion. The ordering mirrors
// output.WriteWordlist so mutated and non-mutated runs agree on which words win.
func curate(counts map[string]int, exclude map[string]bool, top int) ([]string, map[string]int) {
	ordered := make([]string, 0, len(counts))
	for w := range counts {
		ordered = append(ordered, w)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if counts[ordered[i]] != counts[ordered[j]] {
			return counts[ordered[i]] > counts[ordered[j]]
		}
		return ordered[i] < ordered[j]
	})
	words := make([]string, 0, len(ordered))
	out := make(map[string]int, len(ordered))
	for _, w := range ordered {
		if exclude != nil && exclude[strings.ToLower(w)] {
			continue
		}
		words = append(words, w)
		out[w] = counts[w]
		if top > 0 && len(words) >= top {
			break
		}
	}
	return words, out
}

// expandOrdered applies -mutate to an ordered, curated word list: each base
// word is immediately followed by its variants, so the base ranking is
// preserved and mutation acts only on words that survived curation. Output is
// de-duplicated globally; a variant inherits the highest count among the bases
// that produced it, mirroring mutate.Expand.
func expandOrdered(words []string, counts map[string]int, opts mutate.Options) ([]string, map[string]int) {
	out := make([]string, 0, len(words)*2)
	outCounts := make(map[string]int, len(words)*2)
	seen := make(map[string]struct{}, len(words)*2)
	for _, w := range words {
		n := counts[w]
		for _, v := range mutate.Variants(w, opts) {
			if _, ok := seen[v]; !ok {
				seen[v] = struct{}{}
				out = append(out, v)
			}
			if n > outCounts[v] {
				outCounts[v] = n
			}
		}
	}
	return out, outCounts
}

// targetKeepSet returns the one host label worth force-keeping in the wordlist
// even when it is a common word: the leftmost label of the start URL's
// registrable domain — the organization's name. It is a prime password seed but
// may be an everyday word ("apple", "shell") the blocklist would otherwise drop.
// Using the public-suffix list means subdomains ("blog", "shop"), "www" and
// suffix labels ("co", "uk") are NOT kept — only the registrable name. A bare
// host or IP (no registrable domain) yields an empty set.
func targetKeepSet(startURL string) map[string]bool {
	keep := make(map[string]bool)
	u, err := url.Parse(startURL)
	if err != nil {
		return keep
	}
	host := strings.ToLower(u.Hostname())
	etld1, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return keep // e.g. an IP or a bare hostname: no org label to protect
	}
	if i := strings.IndexByte(etld1, '.'); i > 0 {
		keep[etld1[:i]] = true
	}
	return keep
}
