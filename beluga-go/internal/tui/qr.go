package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"rsc.io/qr"
)

// qrRender draws text as a QR code, always dark on light with a two-module quiet zone, so phone scanners read it on
// dark terminal themes too. It tries half blocks first (two modules per cell, square modules), then quarter blocks
// (four modules per cell, half the size again; modules come out twice as tall as wide, which scanners handle as a
// plain affine distortion). When neither fits in maxW × maxH cells it returns "" and the size the half-block
// version would need, so the caller can say exactly how big the window must be.
func qrRender(text string, maxW, maxH int) (art string, needW, needH int, quarter bool) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return "", 0, 0, false
	}
	const quiet = 2
	n := code.Size + 2*quiet
	dark := func(x, y int) bool { return x >= 0 && y >= 0 && x < n && y < n && code.Black(x-quiet, y-quiet) }
	style := lipgloss.NewStyle().Foreground(lipgloss.Color("#000000")).Background(lipgloss.Color("#FFFFFF"))
	render := func(cols, rows int, cell func(cx, cy int) string) string {
		lines := make([]string, rows)
		for cy := range rows {
			var b strings.Builder
			for cx := range cols {
				b.WriteString(cell(cx, cy))
			}
			lines[cy] = style.Render(b.String())
		}
		return strings.Join(lines, "\n")
	}
	if n <= maxW && (n+1)/2 <= maxH {
		return render(n, (n+1)/2, func(x, cy int) string {
			return halfBlock[b2i(dark(x, 2*cy))<<1|b2i(dark(x, 2*cy+1))]
		}), n, (n + 1) / 2, false
	}
	if q := (n + 1) / 2; q <= maxW && q <= maxH {
		return render(q, q, func(cx, cy int) string {
			x, y := 2*cx, 2*cy
			return quarterBlock[b2i(dark(x, y))<<3|b2i(dark(x+1, y))<<2|b2i(dark(x, y+1))<<1|b2i(dark(x+1, y+1))]
		}), q, q, true
	}
	return "", n, (n + 1) / 2, false
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// halfBlock is indexed by (top<<1 | bottom); quarterBlock by (topLeft<<3 | topRight<<2 | bottomLeft<<1 | bottomRight).
var (
	halfBlock    = [4]string{" ", "▄", "▀", "█"}
	quarterBlock = [16]string{" ", "▗", "▖", "▄", "▝", "▐", "▞", "▟", "▘", "▚", "▌", "▙", "▀", "▜", "▛", "█"}
)
