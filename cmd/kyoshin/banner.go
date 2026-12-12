package main

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"strings"
)

// bannerArt is the startup banner. It lives in a plain-text file embedded at
// build time, so the art can be regenerated or replaced (a figlet wordmark,
// custom spider art, anything) without touching Go — and //go:embed means there
// is no runtime file dependency and no new module.
//
//go:embed banner.txt
var bannerArt string

// printBanner writes the startup banner to w, but only when w is a real terminal
// — never when output is redirected or piped — so a piped wordlist on stdout
// stays byte-for-byte clean. Color is applied unless NO_COLOR is set (see
// https://no-color.org). The banner is purely decorative: callers ignore it.
func printBanner(w io.Writer) {
	f, ok := w.(*os.File)
	if !ok || !isTerminal(f) {
		return
	}
	art := strings.TrimRight(bannerArt, "\n")
	if art == "" {
		return
	}
	if os.Getenv("NO_COLOR") == "" {
		art = "\x1b[1;31m" + art + "\x1b[0m" // bold red
	}
	fmt.Fprintln(w, art)
}

// isTerminal reports whether f is attached to a character device (a TTY). It
// uses only the standard library: golang.org/x/term would pull in a second
// external module, which this tool deliberately does not depend on.
func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
