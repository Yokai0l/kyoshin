// parse.go isolates the HTML-parsing concern: it turns one fetched HTML
// document into (a) the page's visible text and (b) the absolute links found in
// its <a href> elements. It uses golang.org/x/net/html — the tolerant parser
// real browsers' logic is modelled on — rather than regular expressions,
// because real-world HTML is not a regular language and regex "parsing" of it
// is a well-known source of bugs.
package crawl

import (
	"io"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// elementsSkippedForText are elements whose text content is not human-visible
// page copy, so we never harvest their text into the visible body. (An inline
// <script>'s string literals are still harvested separately into the signal
// stream — see the atom.Script case in extractPage.)
var elementsSkippedForText = map[atom.Atom]bool{
	atom.Script:   true,
	atom.Style:    true,
	atom.Noscript: true,
	atom.Template: true,
	atom.Svg:      true,
}

// elementsForSignal are elements whose text is "high signal" — titles and
// headings tend to carry the org-specific terms (product names, section names)
// that a targeted wordlist is after. Their text is still harvested as ordinary
// body text too; this also routes it into the page's Signal string, which cmd
// folds into the word count (so <meta keywords> and the like are harvested).
var elementsForSignal = map[atom.Atom]bool{
	atom.Title: true,
	atom.H1:    true,
	atom.H2:    true,
	atom.H3:    true,
}

// signalMetaNames and signalMetaProps select the <meta> tags whose content is
// worth harvesting: author/description/keywords and the OpenGraph title/site.
var signalMetaNames = map[string]bool{"description": true, "keywords": true, "author": true}
var signalMetaProps = map[string]bool{"og:title": true, "og:description": true, "og:site_name": true}

// extractPage parses HTML from r and returns the page's visible text, its
// signal text (title, select meta tags, headings, image alt, HTML comments, and
// inline script/JSON string literals), and the absolute, http(s)-only,
// fragment-stripped links discovered in <a href>.
//
// base is the URL the document was fetched from; relative links resolve against
// it unless the document carries a <base href>, which (per the HTML spec) wins.
// Links are de-duplicated within the page to keep the frontier tidy.
func extractPage(base *url.URL, r io.Reader) (text, signal string, links, mailtos, authors []string, err error) {
	doc, perr := html.Parse(r)
	if perr != nil {
		return "", "", nil, nil, nil, perr
	}

	var (
		raw      []string // raw href strings, resolved after the walk
		baseHref *url.URL // effective <base href>, if the document sets one
		sb       strings.Builder
		sig      strings.Builder
	)
	addSignal := func(s string) {
		if strings.TrimSpace(s) != "" {
			sig.WriteString(s)
			sig.WriteByte('\n')
		}
	}

	var walk func(n *html.Node, skipText, inSignal bool)
	walk = func(n *html.Node, skipText, inSignal bool) {
		switch n.Type {
		case html.ElementNode:
			if elementsForSignal[n.DataAtom] {
				inSignal = true
			}
			switch n.DataAtom {
			case atom.A:
				if href, ok := attrVal(n, "href"); ok {
					raw = append(raw, href)
				}
			case atom.Base:
				if baseHref == nil {
					if href, ok := attrVal(n, "href"); ok {
						if u, e := url.Parse(strings.TrimSpace(href)); e == nil {
							baseHref = base.ResolveReference(u)
						}
					}
				}
			case atom.Meta:
				// Gate on skipText like the text path, so a <meta>/<img> inside an
				// inert container (<template>, <svg>, ...) is not harvested.
				if !skipText {
					rawName, _ := attrVal(n, "name")
					rawProp, _ := attrVal(n, "property")
					name := strings.ToLower(strings.TrimSpace(rawName))
					prop := strings.ToLower(strings.TrimSpace(rawProp))
					if signalMetaNames[name] || signalMetaProps[prop] {
						if content, ok := attrVal(n, "content"); ok {
							addSignal(content)
							// <meta name="author"> names a person: collect it so cmd
							// can route the name into usernames and out of the wordlist.
							if name == "author" && strings.TrimSpace(content) != "" {
								authors = append(authors, content)
							}
						}
					}
				}
			case atom.Img:
				if !skipText {
					if alt, ok := attrVal(n, "alt"); ok {
						addSignal(alt)
					}
				}
			case atom.Script:
				// Inline <script> (no src) often embeds JSON/JS config whose string
				// literals carry org-specific vocabulary — project codenames, env
				// and service names — that a body-text dump never sees. Harvest
				// those literals (not code identifiers) into the signal stream.
				// Gated on the parent skipText, read BEFORE the inert override
				// below, so a <script> inside an inert container is ignored; an
				// external script (src=...) is never fetched, so there is nothing
				// to read here.
				if !skipText {
					if _, hasSrc := attrVal(n, "src"); !hasSrc {
						for _, lit := range scriptStrings(childText(n)) {
							addSignal(lit)
						}
					}
				}
			}
			// Mark this subtree inert (script/style/noscript/template/svg) only
			// AFTER the element's own harvest above, so that harvest still sees the
			// element's parent context rather than the override we set for its
			// children.
			if elementsSkippedForText[n.DataAtom] {
				skipText = true
			}
		case html.TextNode:
			if !skipText && strings.TrimSpace(n.Data) != "" {
				sb.WriteString(n.Data)
				sb.WriteByte('\n')
				if inSignal {
					addSignal(n.Data)
				}
			}
		case html.CommentNode:
			// HTML comments (<!-- ... -->) are where developers leave internal
			// notes: legacy system names, TODOs naming services, feature flags —
			// prime seed vocabulary. Harvest their text unless they sit inside an
			// inert container.
			if !skipText && strings.TrimSpace(n.Data) != "" {
				addSignal(n.Data)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, skipText, inSignal)
		}
	}
	walk(doc, false, false)

	eff := base
	if baseHref != nil {
		eff = baseHref
	}
	seen := make(map[string]struct{}, len(raw))
	for _, href := range raw {
		if isMailtoHref(href) {
			mailtos = append(mailtos, strings.TrimSpace(href))
			continue
		}
		abs := resolveLink(eff, href)
		if abs == "" {
			continue
		}
		if _, dup := seen[abs]; dup {
			continue
		}
		seen[abs] = struct{}{}
		links = append(links, abs)
	}
	return sb.String(), sig.String(), links, mailtos, authors, nil
}

// isMailtoHref reports whether href is a mailto: link (case-insensitive scheme).
func isMailtoHref(href string) bool {
	h := strings.TrimSpace(href)
	return len(h) >= 7 && strings.EqualFold(h[:7], "mailto:")
}

// attrVal returns the value of the named attribute on an element node.
func attrVal(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}
	return "", false
}

// childText concatenates the text of a node's direct child text nodes. For a
// <script> element the raw script source is parsed as a single such child, so
// this returns the inline script body.
func childText(n *html.Node) string {
	var b strings.Builder
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.TextNode {
			b.WriteString(c.Data)
		}
	}
	return b.String()
}

// scriptStrings extracts the contents of quoted string literals from JavaScript
// or JSON source: text inside '...', "...", or `...`, with backslash escapes
// skipped. It deliberately ignores identifiers and keywords, so generic code
// tokens (function, return, getElementById) are not harvested — only the string
// values, which is where human-meaningful vocabulary lives. An unterminated
// final literal is dropped.
func scriptStrings(src string) []string {
	var out []string
	var b strings.Builder
	var quote rune
	inStr, esc := false, false
	for _, r := range src {
		if inStr {
			switch {
			case esc:
				esc = false
				b.WriteRune(r)
			case r == '\\':
				esc = true
			case r == quote:
				if b.Len() > 0 {
					out = append(out, b.String())
				}
				b.Reset()
				inStr = false
			default:
				b.WriteRune(r)
			}
			continue
		}
		if r == '"' || r == '\'' || r == '`' {
			inStr, quote, esc = true, r, false
			b.Reset()
		}
	}
	return out
}
