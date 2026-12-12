// Package robots implements just enough of the Robots Exclusion Protocol
// (RFC 9309) for kyoshin to honour a site's robots.txt when the operator asks it
// to with -robots.
//
// It is deliberately opt-in. robots.txt is an advisory crawling convention, not
// an access-control mechanism, and an authorized penetration test often needs
// to reach exactly the paths a site asks public crawlers to skip. kyoshin
// therefore ignores robots.txt by default and consults it only when told to,
// choosing in that case to behave as a polite citizen.
//
// Supported: User-agent group selection by longest-prefix match with a "*"
// fallback; Allow and Disallow rules; the "*" wildcard and the "$" end-of-path
// anchor; and "most specific match wins", with an equal-length Allow and
// Disallow resolved in favour of Allow. Crawl-delay, Sitemap and other
// directives are intentionally not honoured (see DECISIONS.md); use -delay for
// politeness pacing.
package robots
