// Command cobweb crawls a website you are authorized to test and builds a
// custom wordlist from the site's own vocabulary, for feeding password crackers
// such as hashcat or John the Ripper. This file wires command-line flags to the
// internal/crawl engine.
//
// Authorized use only: run cobweb against systems you own or have explicit
// written permission to test. See README.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strings"
	"time"

	"github.com/Yokai0l/cobweb/internal/crawl"
	"github.com/Yokai0l/cobweb/internal/extract"
	"github.com/Yokai0l/cobweb/internal/mutate"
	"github.com/Yokai0l/cobweb/internal/output"
)

const version = "0.3.0"

const authorizedUseNotice = "cobweb is for AUTHORIZED security testing only. " +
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
	fs := flag.NewFlagSet("cobweb", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		depth    = fs.Int("depth", 2, "max link hops from the start URL")
		pages    = fs.Int("pages", 0, "max pages to fetch (0 = unlimited)")
		workers  = fs.Int("workers", 10, "number of concurrent fetchers")
		delay    = fs.Duration("delay", 0, "politeness delay between requests, per worker (e.g. 200ms)")
		timeout  = fs.Duration("timeout", 10*time.Second, "per-request timeout")
		ua       = fs.String("ua", "cobweb/0.1", "User-Agent header")
		scopeStr = fs.String("scope", "domain", "crawl scope: domain | subdomains")
		proxy    = fs.String("proxy", "", "outbound HTTP(S) proxy URL (optional)")
		insecure = fs.Bool("insecure", false, "skip TLS certificate verification (dangerous; off by default)")
		robotsOn = fs.Bool("robots", false, "respect each host's robots.txt (off by default; robots.txt is advisory, not an access control)")

		minLen      = fs.Int("min", 3, "minimum word length (shorter words are dropped)")
		maxLen      = fs.Int("max", 0, "maximum word length (0 = no maximum)")
		lower       = fs.Bool("lower", false, "lowercase all words")
		withNumbers = fs.Bool("with-numbers", false, "keep words containing digits")

		wFile   = fs.String("w", "", "write the wordlist to this file instead of stdout")
		eFile   = fs.String("e", "", "write collected emails to this file")
		sortStr = fs.String("sort", "freq", "wordlist order: freq | alpha")
		count   = fs.Bool("count", false, "prefix each word with its frequency (for inspection)")

		uFile = fs.String("u", "", "write candidate usernames (from email local-parts and -names) to this file")
		names = fs.String("names", "", "comma-separated real names to expand into usernames (first.last, flast, f.last, firstl)")

		mutateOn = fs.Bool("mutate", false, "expand the wordlist with simple mutations (years, leetspeak, capitalization, !/123 suffixes)")
		yearsArg = fs.String("years", "", "when mutating, years to append: range \"2019-2026\" or list \"2023,2024\" (default: the last 10 years)")
	)
	hdr := &headerFlag{}
	fs.Var(hdr, "H", "extra request header \"Name: Value\" (repeatable)")

	fs.Usage = func() {
		fmt.Fprintf(stderr, "cobweb %s — custom wordlist crawler\n\n", version)
		fmt.Fprintf(stderr, "%s\n\n", authorizedUseNotice)
		fmt.Fprintf(stderr, "Usage:\n  cobweb [flags] <start-url>\n\nFlags:\n")
		fs.PrintDefaults()
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0 // -h/-help: flag already printed usage
		}
		return 2
	}

	rest := fs.Args()
	if len(rest) != 1 {
		fmt.Fprint(stderr, "error: exactly one start URL is required\n\n")
		fs.Usage()
		return 2
	}
	startURL := rest[0]

	mode, err := crawl.ParseScopeMode(*scopeStr)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 2
	}
	sortMode, err := output.ParseSortMode(*sortStr)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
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
		RespectRobots: *robotsOn,
		Logf: func(format string, a ...any) {
			fmt.Fprintf(stderr, format+"\n", a...)
		},
	}

	c, err := crawl.New(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if *insecure {
		fmt.Fprint(stderr, "warning: TLS certificate verification disabled (-insecure)\n")
	}
	robotsNote := ""
	if *robotsOn {
		robotsNote = " robots=on"
	}
	fmt.Fprintf(stderr, "crawling %s (scope=%s depth=%d workers=%d%s)\n", startURL, mode, *depth, *workers, robotsNote)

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
	for i := range result.Pages {
		counter.Add(result.Pages[i].Text)
		emails.AddText(result.Pages[i].Text)
		for _, m := range result.Pages[i].Mailtos {
			emails.AddMailto(m)
		}
	}
	counts := counter.Counts()
	found := emails.Emails()

	// Optional mutation expands the wordlist: each base word keeps its frequency
	// and its variants inherit it (see internal/mutate).
	if *mutateOn {
		counts = mutate.Expand(counts, mutateOpts)
	}

	// Wordlist: stdout by default, or the -w file. internal/output owns the
	// ordering (-sort) and the optional -count prefix.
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
	if werr := output.WriteWordlist(wordlistW, counts, output.WordlistOptions{Sort: sortMode, Count: *count}); werr != nil {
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

	// Candidate usernames (opt-in): from the local part of collected emails,
	// plus any real names passed with -names expanded into common formats.
	// Written to the -u file, or previewed on stderr when only -names was given;
	// stdout stays a clean, pipeable wordlist either way.
	var usernameCount int
	if *uFile != "" || *names != "" {
		us := extract.NewUsernameSet()
		for _, e := range found {
			us.AddEmail(e)
		}
		for _, nm := range strings.Split(*names, ",") {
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

	status := "done"
	if result.Stopped {
		status = "interrupted"
	}
	extra := ""
	if *uFile != "" || *names != "" {
		extra += fmt.Sprintf(", %d usernames", usernameCount)
	}
	if *mutateOn {
		extra += " (mutated)"
	}
	fmt.Fprintf(stderr, "%s: crawled %d pages, %d words, %d emails%s in %s\n",
		status, len(result.Pages), len(counts), len(found), extra, elapsed)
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
