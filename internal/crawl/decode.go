// decode.go converts a fetched HTML body to UTF-8 before it reaches the parser.
// golang.org/x/net/html assumes UTF-8, so a page served in a legacy encoding
// would otherwise have its non-ASCII vocabulary — exactly the org-specific terms
// a wordlist is after — turned into replacement runes.
//
// The full solution (golang.org/x/net/html/charset) pulls in golang.org/x/text,
// a second external module kyoshin deliberately does not depend on. So this is a
// stdlib-only decoder covering the encodings that need no charset tables:
// UTF-8, UTF-16 (BOM or explicit label), ISO-8859-1/Latin-1, and Windows-1252.
// A legacy CJK charset (Shift-JIS, GBK, EUC, Big5) is passed through unchanged —
// the one gap versus x/text. See DECISIONS.md.
package crawl

import (
	"mime"
	"strings"
	"unicode/utf16"
)

// toUTF8 returns body re-encoded as UTF-8, choosing the source encoding from a
// leading byte-order mark or the Content-Type charset. A body already in UTF-8
// (the default) and any unrecognised charset are returned unchanged.
func toUTF8(body []byte, contentType string) []byte {
	// A byte-order mark is authoritative and overrides any declared charset.
	switch {
	case len(body) >= 3 && body[0] == 0xEF && body[1] == 0xBB && body[2] == 0xBF:
		return body[3:] // UTF-8 BOM: already UTF-8, just drop the mark
	case len(body) >= 2 && body[0] == 0xFF && body[1] == 0xFE:
		return decodeUTF16(body[2:], false) // little-endian
	case len(body) >= 2 && body[0] == 0xFE && body[1] == 0xFF:
		return decodeUTF16(body[2:], true) // big-endian
	}
	switch charsetFromContentType(contentType) {
	case "", "utf-8", "utf8", "us-ascii", "ascii":
		return body
	case "iso-8859-1", "iso8859-1", "latin1", "latin-1", "l1", "cp819":
		return decodeLatin1(body)
	case "windows-1252", "cp1252":
		return decodeWindows1252(body)
	case "utf-16", "utf-16le":
		return decodeUTF16(body, false)
	case "utf-16be":
		return decodeUTF16(body, true)
	default:
		return body // unknown charset: hand the raw bytes on, best effort
	}
}

// charsetFromContentType returns the lowercased charset parameter of a
// Content-Type header ("text/html; charset=iso-8859-1" -> "iso-8859-1"), or ""
// if there is none or the header does not parse.
func charsetFromContentType(ct string) string {
	_, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(params["charset"]))
}

// decodeLatin1 decodes ISO-8859-1, where each byte 0x00-0xFF is the code point
// U+0000-U+00FF.
func decodeLatin1(b []byte) []byte {
	var sb strings.Builder
	sb.Grow(len(b) * 2)
	for _, c := range b {
		sb.WriteRune(rune(c))
	}
	return []byte(sb.String())
}

// windows1252Hi maps the 0x80-0x9F range where Windows-1252 differs from
// ISO-8859-1. The five unassigned positions (0x81, 0x8D, 0x8F, 0x90, 0x9D) map
// to the replacement rune.
var windows1252Hi = [...]rune{
	0x20AC, 0xFFFD, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0xFFFD, 0x017D, 0xFFFD,
	0xFFFD, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0xFFFD, 0x017E, 0x0178,
}

// decodeWindows1252 decodes Windows-1252: identical to ISO-8859-1 except for the
// printable punctuation and symbols in 0x80-0x9F.
func decodeWindows1252(b []byte) []byte {
	var sb strings.Builder
	sb.Grow(len(b) * 2)
	for _, c := range b {
		if c >= 0x80 && c <= 0x9F {
			sb.WriteRune(windows1252Hi[c-0x80])
		} else {
			sb.WriteRune(rune(c))
		}
	}
	return []byte(sb.String())
}

// decodeUTF16 decodes a UTF-16 body (BOM already stripped) in the given byte
// order. A trailing odd byte is dropped rather than misread.
func decodeUTF16(b []byte, bigEndian bool) []byte {
	n := len(b) &^ 1
	u16 := make([]uint16, n/2)
	for i := 0; i < n; i += 2 {
		if bigEndian {
			u16[i/2] = uint16(b[i])<<8 | uint16(b[i+1])
		} else {
			u16[i/2] = uint16(b[i+1])<<8 | uint16(b[i])
		}
	}
	return []byte(string(utf16.Decode(u16)))
}
