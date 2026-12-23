package console

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Printable is s with every character that would act on the terminal, rather
// than show on it, written out: \x1b for the one that begins an escape sequence.
//
// The names of files and the replies of servers are for the other side to
// choose, and end up on the screen of whoever runs goft. One with an escape
// sequence in it could clear that screen or write over the line that says the
// transfer failed. Characters that reverse the direction of the text are written
// out too: they would have a name read as another.
func Printable(s string) string {
	if !strings.ContainsFunc(s, isActive) {
		return s
	}
	var b strings.Builder
	for i, r := range s {
		switch {
		case !isActive(r):
			b.WriteRune(r)
		case r == utf8.RuneError:
			// A byte that is not part of any character, or the character that
			// stands for one.
			if _, size := utf8.DecodeRuneInString(s[i:]); size > 1 {
				b.WriteRune(r)
			} else {
				fmt.Fprintf(&b, `\x%02x`, s[i])
			}
		case r < utf8.RuneSelf:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

// PrintableLines is [Printable] for text of several lines, which it keeps.
func PrintableLines(s string) string {
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = Printable(line)
	}
	return strings.Join(lines, "\n")
}

// isActive reports whether r may do something to a terminal other than show. An
// invalid byte may: one between 0x80 and 0x9f is a control character to a
// terminal that is not set to UTF-8.
func isActive(r rune) bool {
	return r == utf8.RuneError || unicode.In(r, unicode.Cc, unicode.Bidi_Control, unicode.Zl, unicode.Zp)
}
