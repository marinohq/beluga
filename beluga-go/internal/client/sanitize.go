package client

import (
	"strings"
	"unicode"
)

// Clean makes text that a contact controls (messages, names, file names) safe to show: escape sequences and other
// control characters could move the cursor, recolour or clear the screen, set the window title or, in some
// terminals, do worse. Newlines survive only where multiline is true; tabs become spaces; bidirectional overrides
// are dropped so a name can't render reversed.
func Clean(s string, multiline bool) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' && multiline:
			b.WriteRune('\n')
		case r == '\t':
			b.WriteString("    ")
		case r == '\n', r == '\r':
			b.WriteRune(' ')
		case unicode.IsControl(r): // C0, DEL and C1, including ESC (0x1b) and CSI (0x9b)
			b.WriteRune(0xFFFD)
		case isBidiControl(r):
			// dropped
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isBidiControl(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F || r == 0x061C
}
