package composeManage

import (
	"toolbox/vt"

	"github.com/egoist/mygo/ui"
)

// ansi16 is a dark-background terminal palette (VS Code "dark" style): color
// 0 (black) is lifted to a light gray so text meant to be "black" stays legible
// on the dark terminal, and the dark hues are brightened for contrast.
var ansi16 = [16][3]uint8{
	{0xc8, 0xc8, 0xcc}, /* 0 black -> light gray */
	{0xf0, 0x6c, 0x6c}, /* 1 red */
	{0x98, 0xc3, 0x79}, /* 2 green */
	{0xe5, 0xc0, 0x7b}, /* 3 yellow */
	{0x61, 0xaf, 0xef}, /* 4 blue */
	{0xc6, 0x78, 0xdd}, /* 5 magenta */
	{0x56, 0xb6, 0xc2}, /* 6 cyan */
	{0xe0, 0xe0, 0xe0}, /* 7 white */
	{0x9a, 0x9a, 0xa0}, /* 8 bright black */
	{0xff, 0x8a, 0x8a}, /* 9 bright red */
	{0xb4, 0xe0, 0x8c}, /* 10 bright green */
	{0xf0, 0xd0, 0x80}, /* 11 bright yellow */
	{0x7d, 0xc5, 0xeb}, /* 12 bright blue */
	{0xe0, 0x9a, 0xf0}, /* 13 bright magenta */
	{0x74, 0xd0, 0xd8}, /* 14 bright cyan */
	{0xff, 0xff, 0xff}, /* 15 bright white */
}

// ansi16bg is the same palette for backgrounds. A background has to stay dark:
// programs paint status bars and prompt segments with ANSI 0-7, and the lifted
// foreground palette would turn a "black" segment into a glaring light-gray
// block. These are the same hues, muted to sit behind text.
var ansi16bg = [16][3]uint8{
	{0x24, 0x24, 0x2a}, /* 0 black */
	{0x7a, 0x2f, 0x33}, /* 1 red */
	{0x3f, 0x6b, 0x3f}, /* 2 green */
	{0x6b, 0x5a, 0x2a}, /* 3 yellow */
	{0x2f, 0x4f, 0x7a}, /* 4 blue */
	{0x5a, 0x3a, 0x6b}, /* 5 magenta */
	{0x2f, 0x5f, 0x66}, /* 6 cyan */
	{0xb0, 0xb0, 0xb6}, /* 7 white */
	{0x3a, 0x3a, 0x44}, /* 8 bright black */
	{0x9a, 0x3f, 0x44}, /* 9 bright red */
	{0x4f, 0x82, 0x4c}, /* 10 bright green */
	{0x82, 0x70, 0x3a}, /* 11 bright yellow */
	{0x3a, 0x62, 0x96}, /* 12 bright blue */
	{0x70, 0x48, 0x86}, /* 13 bright magenta */
	{0x3a, 0x74, 0x7c}, /* 14 bright cyan */
	{0xd0, 0xd0, 0xd6}, /* 15 bright white */
}

// xterm256 maps an indexed color >= 16 to RGB (6x6x6 cube + grayscale).
func xterm256(n uint8) [3]uint8 {
	if n >= 232 {
		v := uint8(8 + (int(n)-232)*10)
		return [3]uint8{v, v, v}
	}
	n -= 16
	r := n / 36
	g := (n % 36) / 6
	b := n % 6
	step := func(v uint8) uint8 { return uint8(55 + int(v)*40) }
	return [3]uint8{step(r), step(g), step(b)}
}

// vtRGB resolves an emulator color to RGB, using def for the default color and
// the muted palette for an ANSI background.
func vtRGB(c vt.Color, def [3]uint8, forBG bool) [3]uint8 {
	switch c.Kind() {
	case vt.PaletteColor:
		n := c.Index()
		if n < 16 {
			if forBG {
				return ansi16bg[n]
			}
			return ansi16[n]
		}
		return xterm256(n)
	case vt.TrueColor:
		r, g, b := c.Components()
		return [3]uint8{r, g, b}
	}
	return def
}

// blend mixes a toward b by weight w (0 keeps a, 1 gives b).
func blend(a, b [3]uint8, w float32) [3]uint8 {
	mix := func(x, y uint8) uint8 {
		return uint8(float32(x)*(1-w) + float32(y)*w + 0.5)
	}
	return [3]uint8{mix(a[0], b[0]), mix(a[1], b[1]), mix(a[2], b[2])}
}

func rgbColor(c [3]uint8) ui.Color { return ui.RGBA(c[0], c[1], c[2], 255) }

// vtCellStyle is the resolved look of one cell, used to group cells into spans.
type vtCellStyle struct {
	fg, bg                     ui.Color
	bgSet                      bool
	bold, italic               bool
	underline, strike, inverse bool
	hidden                     bool
	dim                        bool
}

// vtRowSpans converts one visible row of the emulator into styled spans. Trailing
// cells that were never written and carry no background are dropped.
func vtRowSpans(row vt.Row, cols int, size float32, fgDef, bgDef [3]uint8) []ui.Span {
	cells := row.Cells
	n := len(cells)
	if n > cols {
		n = cols
	}
	if n == 0 {
		return nil
	}
	// Combining marks are appended to their column's text.
	texts := make([]string, n)
	for x := 0; x < n; x++ {
		c := cells[x]
		if c.R == 0 || c.Attr&vt.WideTail != 0 {
			continue
		}
		texts[x] = string(c.R)
	}
	for _, mk := range row.Marks {
		x := int(mk.Col)
		if x >= 0 && x < n && texts[x] != "" {
			texts[x] += string(mk.R)
		}
	}
	last := 0
	for x := 0; x < n; x++ {
		c := cells[x]
		if c.R != 0 || c.BG.Kind() != vt.DefaultColor || c.Attr != 0 {
			last = x + 1
		}
	}
	if last == 0 {
		return nil
	}
	var spans []ui.Span
	var run []byte
	var cur vtCellStyle
	flush := func() {
		if len(run) == 0 {
			return
		}
		bg := ui.Color{}
		if cur.bgSet {
			bg = cur.bg
		}
		spans = append(spans, ui.Span{
			Text:          string(run),
			Font:          "monospace",
			Size:          size,
			Color:         cur.fg,
			Background:    bg,
			Weight:        weightOfBold(cur.bold),
			Italic:        cur.italic,
			Underline:     cur.underline,
			Strikethrough: cur.strike,
		})
		run = run[:0]
	}
	for x := 0; x < last; x++ {
		c := cells[x]
		st := vtStyleOf(c, fgDef, bgDef)
		if len(run) > 0 && st != cur {
			flush()
		}
		cur = st
		if texts[x] == "" {
			// A wide-character tail holds no glyph of its own, but its
			// background may still be painted.
			if c.Attr&vt.WideTail != 0 {
				run = append(run, ' ')
			}
			continue
		}
		run = append(run, texts[x]...)
	}
	flush()
	return spans
}

// vtStyleOf resolves one cell's colors and attributes against the terminal's
// default foreground and background.
func vtStyleOf(c vt.Cell, fgDef, bgDef [3]uint8) vtCellStyle {
	fg := vtRGB(c.FG, fgDef, false)
	bg := vtRGB(c.BG, bgDef, true)
	if c.Attr&vt.Dim != 0 {
		fg = blend(fg, bg, 0.45)
	}
	if c.Attr&vt.Inverse != 0 {
		fg, bg = bg, fg
	}
	if c.Attr&vt.Hidden != 0 {
		fg = bg
	}
	return vtCellStyle{
		fg:        rgbColor(fg),
		bg:        rgbColor(bg),
		bgSet:     c.BG.Kind() != vt.DefaultColor || c.Attr&vt.Inverse != 0,
		bold:      c.Attr&vt.Bold != 0,
		italic:    c.Attr&vt.Italic != 0,
		underline: c.Attr&vt.Underline != 0,
		strike:    c.Attr&vt.Strike != 0,
		inverse:   c.Attr&vt.Inverse != 0,
		hidden:    c.Attr&vt.Hidden != 0,
		dim:       c.Attr&vt.Dim != 0,
	}
}

// weightOfBold is the font weight for a style (bold when set).
func weightOfBold(bold bool) int {
	if bold {
		return 700
	}
	return 400
}

// vtRowPrefix is the text of the first n columns of a row, used to place the
// caret at the width the row's own glyphs actually occupy.
func vtRowPrefix(row vt.Row, n int) string {
	cells := row.Cells
	if n > len(cells) {
		n = len(cells)
	}
	out := make([]rune, 0, n)
	for x := 0; x < n; x++ {
		c := cells[x]
		if c.R == 0 || c.Attr&vt.WideTail != 0 {
			if c.Attr&vt.WideTail != 0 {
				continue
			}
			out = append(out, ' ')
			continue
		}
		out = append(out, c.R)
		for _, mk := range row.Marks {
			if int(mk.Col) == x {
				out = append(out, mk.R)
			}
		}
	}
	return string(out)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
