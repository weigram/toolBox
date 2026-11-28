package terminal

import (
	"time"

	"github.com/egoist/mygo/ui"

	"toolbox/vt"
)

// termMetrics is what one frame's box makes of the terminal: the cell size in
// DIPs, where the grid starts, and the grid that fits. Pointer hit-testing and
// the PTY's window size both come from it, so they always agree with what was
// drawn.
type termMetrics struct {
	size    float32 // the font size after zoom
	family  string
	lineH   float32 // row height (the cell's box)
	textH   float32 // the font's line box, which glyphs are centered in
	cellW   float32 // column width
	padX    float32
	padY    float32
	gutterW float32
	cols    int
	rows    int
	valid   bool // the box was large enough to fit a grid
}

// metricsFor computes the cell metrics for a box, without touching a session.
func (m *Terminal) metricsFor(width, height float32) termMetrics {
	st := m.st.st.Settings
	size := st.zoomedSize(float32(m.zoom))
	family := m.fontFamilyList()
	// The cell's height comes from the font's own line box, not from an
	// assumption about the size: a Nerd Font such as Meslo LGL has a much
	// taller box, and drawing its powerline glyphs in a shorter cell is what
	// pulled the prompt's blocks apart.
	cellW, textH := m.cellMetrics(size, family)
	lineH := maxF(textH*st.LineHeightFactor(), size)
	pad := float32(st.Padding)
	gutter := float32(0)
	if st.Gutter != "off" && st.Gutter != "" {
		// A gutter holds its rule plus a number and/or a time, measured at the
		// same size as the text.
		gutter = size * 3
		if st.Gutter == "time" || st.Gutter == "both" {
			gutter += size * 5.4
		}
		if st.Gutter == "numbers" || st.Gutter == "both" {
			gutter += size * 2.4
		}
	}
	return termMetrics{
		size:    size,
		family:  family,
		lineH:   lineH,
		textH:   textH,
		cellW:   cellW,
		padX:    pad,
		padY:    pad,
		gutterW: gutter,
	}
}

// cellMetrics measures one cell: the advance of a glyph of the family (the
// grid's column) and the font's line box (which its glyphs are drawn in).
func (m *Terminal) cellMetrics(size float32, family string) (cellW, textH float32) {
	w, h := m.measureSpan(size, family, "M")
	if w <= 0 {
		// No font engine (a Tester without a window): the classic 0.6 em.
		w = size * 0.6
	}
	if h <= 0 {
		h = size * 1.2
	}
	return w, h
}

// measureSpan measures text in the terminal's font, using the last frame's
// painter. It is only called from the drawing path, where a painter exists.
func (m *Terminal) measureSpan(size float32, family, text string) (float32, float32) {
	if m.measure == nil {
		return 0, 0
	}
	return m.measure(size, family, text)
}

// paintTerminal draws one session into r: the cells, the selection, the find
// bar's matches, the gutter, the cursor and the scrollbar. Everything it needs
// is read under the session's lock once, so a chatty program cannot change the
// grid in the middle of a frame.
func (m *Terminal) paintTerminal(pt *ui.Painter, r ui.Rect, tb *tab, s *session) {
	sc := m.currentScheme()
	st := m.st.st.Settings
	mt := m.metricsFor(r.W, r.H)
	m.measure = func(size float32, family, text string) (float32, float32) {
		return pt.MeasureText(1e6, ui.Span{Text: text, Font: family, Size: size})
	}
	// The box's own metrics, for pointer hit-testing.
	if mt.cellW > 0 && mt.lineH > 0 && r.W > 0 && r.H > 0 {
		cols := int((r.W - mt.padX*2 - mt.gutterW) / mt.cellW)
		rows := int((r.H - mt.padY*2) / mt.lineH)
		if cols >= 10 && rows >= 2 {
			mt.cols, mt.rows, mt.valid = cols, rows, true
			m.lastBox = r
			m.lastMetrics = mt
			if s != nil {
				s.mu.Lock()
				s.cellW, s.cellH = mt.cellW, mt.lineH
				s.mu.Unlock()
				s.resize(cols, rows)
			}
		}
	}
	if s == nil {
		return
	}
	bgA := 1 - float32(st.Transparency)/100
	pt.Fill(r, withAlpha(sc.Background, bgA), 0)
	if !mt.valid {
		return
	}

	rows := mt.rows
	cols := mt.cols
	matches, current := []vt.SearchMatch(nil), -1
	m.findMatches(s, &matches, &current)
	gutterOn := st.Gutter != "off" && st.Gutter != ""
	gutterNums := st.Gutter == "numbers" || st.Gutter == "both"
	gutterTime := st.Gutter == "time" || st.Gutter == "both"

	// One snapshot of the screen, deep-copied under the lock: the cells are
	// slices into the emulator's live lines, which the PTY goroutine writes.
	s.mu.Lock()
	cur := s.vt.Cursor()
	off := s.vt.ViewOffset()
	selOn, sa, sf, dead := s.selOn, s.selAnchor, s.selFocus, s.dead
	_, rowsShown := s.vt.Size()
	if rowsShown > rows {
		rowsShown = rows
	}
	if rowsShown < 0 {
		rowsShown = 0
	}
	viewLines := make([]int, rowsShown)
	lineNums := make([]uint64, rowsShown)
	lineTimes := make([]int64, rowsShown)
	touched := make([]bool, rowsShown)
	rowsData := make([]vt.Row, rowsShown)
	for i := 0; i < rowsShown; i++ {
		viewLines[i] = s.vt.ViewLine(i)
		row := s.vt.Row(i)
		if gutterNums {
			lineNums[i] = s.vt.LineNumber(i)
		}
		if gutterTime {
			lineTimes[i] = row.Written
		}
		touched[i] = row.Written > 0 || row.Used > 0
		row.Cells = append([]vt.Cell(nil), row.Cells...)
		row.Marks = append([]vt.Mark(nil), row.Marks...)
		rowsData[i] = row
	}
	s.mu.Unlock()
	hint := s.hintText()

	style := paintStyle{
		scheme:     sc,
		intense:    st.IntenseBold,
		mainWeight: st.FontMainWeight,
		boldWeight: st.FontBoldWeight,
		family:     mt.family,
		size:       mt.size,
	}
	selColor := withAlpha(sc.Selection, 0.85)
	// The find bar's matches are amber, which reads as "a search" on both a
	// dark and a light scheme (Motty colors its own find bar the same way).
	findColor := ui.RGBA(0xFF, 0xD7, 0x5A, 0.28)
	findCurrent := ui.RGBA(0xFF, 0xC1, 0x2E, 0.55)

	if selOn && (sf.Row < sa.Row || (sf.Row == sa.Row && sf.Column < sa.Column)) {
		sa, sf = sf, sa
	}

	gridX := r.X + mt.padX + mt.gutterW
	gridY := r.Y + mt.padY

	for i := 0; i < rowsShown; i++ {
		row := rowsData[i]
		y := gridY + float32(i)*mt.lineH
		line := viewLines[i]

		// Search matches on this line, painted under the text.
		for k := range matches {
			mtch := matches[k]
			if mtch.Start.Line != line && mtch.End.Line != line {
				continue
			}
			from, to := 0, cols-1
			if mtch.Start.Line == line {
				from = mtch.Start.Column
			}
			if mtch.End.Line == line {
				to = mtch.End.Column - 1
			}
			if to < from {
				to = from
			}
			c := findColor
			if k == current {
				c = findCurrent
			}
			pt.Fill(ui.Rect{X: gridX + float32(from)*mt.cellW, Y: y,
				W: float32(to-from+1) * mt.cellW, H: mt.lineH}, c, 2)
		}

		// The selection, over any background the cells carry.
		if selOn && i >= sa.Row && i <= sf.Row {
			from, to := 0, cols-1
			if i == sa.Row {
				from = sa.Column
			}
			if i == sf.Row {
				to = sf.Column
			}
			if to >= from {
				pt.Fill(ui.Rect{X: gridX + float32(from)*mt.cellW, Y: y,
					W: float32(to-from+1) * mt.cellW, H: mt.lineH}, selColor, 0)
			}
		}

		m.paintRow(pt, row, cols, gridX, y, mt, style, sc)

		if gutterOn {
			m.paintGutter(pt, i, mt, sc, r, y, gutterNums, gutterTime, lineNums, lineTimes, touched)
		}
	}

	// Cursor: only while the live screen shows. A program's own cursor shape
	// wins over the setting; steadiness is the program's or the user's.
	if cur.Visible && off == 0 && cur.Y >= 0 && cur.Y < rowsShown {
		cy := gridY + float32(cur.Y)*mt.lineH
		cx := gridX + float32(cur.X)*mt.cellW
		cursorColor := rgbColor(sc.Cursor)
		blink := st.CursorBlink && !cur.Steady && m.canvasFocused
		if !blink || (pt.Now().UnixMilli()/530)%2 == 0 {
			switch cur.Style {
			case vt.CursorBar:
				pt.Fill(ui.Rect{X: cx, Y: cy, W: st.CursorWidth(mt.size), H: mt.lineH}, cursorColor, 0)
			case vt.CursorUnderline:
				h := st.CursorWidth(mt.size)
				pt.Fill(ui.Rect{X: cx, Y: cy + mt.lineH - h, W: mt.cellW, H: h}, cursorColor, 0)
			default:
				// A block fills its cell exactly, with square corners: a
				// rounded one reads as a stray pill beside the prompt.
				pt.Fill(ui.Rect{X: cx, Y: cy, W: mt.cellW, H: mt.lineH}, cursorColor, 0)
				if ch, ok := cursorCellGlyph(rowsData, cur, cols); ok && ch != " " {
					pt.Text(cx, cy+(mt.lineH-mt.textH)/2, ch, mt.size, withAlpha(sc.Background, 1))
				}
			}
		}
	}

	if st.Scrollbar {
		m.paintScrollbar(pt, r, s, sc)
	}

	if off > 0 {
		m.paintChip(pt, r, mt, "↑ 回看历史（滚动到底即返回）", sc)
	}
	if hint != "" {
		m.paintChip(pt, r, mt, hint, sc)
		pt.After(140 * time.Millisecond)
	}
	if dead {
		m.paintChip(pt, r, mt, s.exitLabel()+" — 按 Enter 重开", sc)
	}
	if hint == "" && !dead {
		pt.After(240 * time.Millisecond) // keep the caret blinking
	}
}

// cursorCellGlyph is the character under a block cursor, which is drawn over
// the block in the background color.
func cursorCellGlyph(rows []vt.Row, cur vt.Cursor, cols int) (string, bool) {
	if cur.Y < 0 || cur.Y >= len(rows) || cur.X < 0 {
		return "", false
	}
	row := rows[cur.Y]
	if cur.X >= len(row.Cells) || cur.X >= cols {
		return "", true
	}
	c := row.Cells[cur.X]
	if c.Attr&vt.WideTail != 0 {
		return "", false
	}
	if c.R == 0 {
		return " ", true
	}
	return string(c.R), true
}

// paintRow draws one row's text and its cell backgrounds.
func (m *Terminal) paintRow(pt *ui.Painter, row vt.Row, cols int, x, y float32, mt termMetrics, style paintStyle, sc scheme) {
	cells := row.Cells
	n := len(cells)
	if n > cols {
		n = cols
	}
	if n == 0 {
		return
	}
	texts, styles := rowCells(row, n, style, sc)
	last := 0
	for i := 0; i < n; i++ {
		if texts[i] != "" || styles[i].bgSet {
			last = i + 1
		}
	}
	// Backgrounds first, in runs of one color.
	for run := 0; run < last; {
		bg, set := styles[run].bg, styles[run].bgSet
		if !set {
			run++
			continue
		}
		end := run + 1
		for end < last && styles[end].bgSet && styles[end].bg == bg {
			end++
		}
		pt.Fill(ui.Rect{X: x + float32(run)*mt.cellW, Y: y,
			W: float32(end-run) * mt.cellW, H: mt.lineH}, bg, 0)
		run = end
	}
	// Text: runs that share a style, so one layout draws a whole word.
	for run := 0; run < last; {
		if texts[run] == "" {
			run++
			continue
		}
		st := styles[run]
		end := run + 1
		var text []rune
		text = append(text, []rune(texts[run])...)
		for end < last && texts[end] != "" && styles[end] == st {
			text = append(text, []rune(texts[end])...)
			end++
		}
		span := ui.Span{
			Text:          string(text),
			Font:          st.family,
			Size:          st.size,
			Weight:        st.weight,
			Color:         st.fg,
			Italic:        st.italic,
			Underline:     st.underline,
			Strikethrough: st.strike,
		}
		pt.RichText(x+float32(run)*mt.cellW, y+(mt.lineH-st.size*1.22)/2, 1e6, span)
		run = end
	}
}

// rowCells resolves one row's glyphs and styles, one entry per column. A wide
// character's tail column holds an empty string (its head already took the
// width).
func rowCells(row vt.Row, cols int, style paintStyle, sc scheme) ([]string, []cellStyle) {
	texts := make([]string, cols)
	styles := make([]cellStyle, cols)
	for i := 0; i < cols; i++ {
		var c vt.Cell
		if i < len(row.Cells) {
			c = row.Cells[i]
		}
		styles[i] = style.cellStyle(c)
		if c.Attr&vt.WideTail != 0 || c.R == 0 {
			continue
		}
		texts[i] = string(c.R)
	}
	for _, mk := range row.Marks {
		x := int(mk.Col)
		if x >= 0 && x < cols && texts[x] != "" {
			texts[x] += string(mk.R)
		}
	}
	return texts, styles
}

// paintGutter draws the left column: line numbers, times, or both, and the
// rule that separates them from the text.
func (m *Terminal) paintGutter(pt *ui.Painter, i int, mt termMetrics, sc scheme, area ui.Rect, y float32, nums, times bool, lineNums []uint64, lineTimes []int64, touched []bool) {
	st := m.st.st.Settings
	muted := rgbColor(blend(sc.Foreground, sc.Background, 0.45))
	right := area.X + mt.padX + mt.gutterW - mt.size*0.7
	hasText := i < len(touched) && touched[i]
	if times && hasText && i < len(lineTimes) && lineTimes[i] > 0 {
		t := time.Unix(lineTimes[i], 0).Format("15:04:05")
		w, _ := m.measureSpan(mt.size, mt.family, t)
		pt.Text(right-w, y+(mt.lineH-mt.textH)/2, t, mt.size, muted)
		right -= w + mt.size*0.4
	}
	if nums && hasText && i < len(lineNums) {
		n := itoa(int(lineNums[i]))
		w, _ := m.measureSpan(mt.size, mt.family, n)
		pt.Text(right-w, y+(mt.lineH-mt.textH)/2, n, mt.size, muted)
	}
	// The rule, one glyph per row, so it reads as a continuous line.
	if st.GutterChar != "" {
		rule := area.X + mt.padX + mt.gutterW - mt.size*0.55
		pt.Text(rule, y+(mt.lineH-mt.textH)/2, st.GutterChar, mt.size, withAlpha(sc.BorderColor(), 0.9))
	}
}

// paintScrollbar draws the history's position at the right edge of the view.
func (m *Terminal) paintScrollbar(pt *ui.Painter, r ui.Rect, s *session, sc scheme) {
	s.mu.Lock()
	_, rows := s.vt.Size()
	hist := s.vt.Scrollback()
	off := s.vt.ViewOffset()
	s.mu.Unlock()
	if hist <= 0 {
		return
	}
	total := rows + hist
	trackH := r.H - float32(m.st.st.Settings.Padding)*2
	if trackH <= 20 {
		return
	}
	thumbH := maxF(float32(rows)/float32(total)*trackH, 24)
	frac := float32(off) / float32(total)
	if frac > 1 {
		frac = 1
	}
	x := r.X + r.W - 6
	y := r.Y + float32(m.st.st.Settings.Padding) + float32(total-rows)/float32(total)*trackH - frac*trackH
	if y < r.Y+float32(m.st.st.Settings.Padding) {
		y = r.Y + float32(m.st.st.Settings.Padding)
	}
	if y+thumbH > r.Y+trackH+float32(m.st.st.Settings.Padding) {
		y = r.Y + trackH + float32(m.st.st.Settings.Padding) - thumbH
	}
	pt.Fill(ui.Rect{X: x, Y: y, W: 4, H: thumbH}, withAlpha(blend(sc.Foreground, sc.Background, 0.55), 0.65), 2)
}

// paintChip draws a short notice at the top of the terminal (scrollback, hint,
// dead shell), over the text rather than beside it.
func (m *Terminal) paintChip(pt *ui.Painter, r ui.Rect, mt termMetrics, text string, sc scheme) {
	size := maxF(mt.size-2, 9)
	w, _ := m.measureSpan(size, mt.family, text)
	boxW := w + 18
	x := r.X + (r.W-boxW)/2
	if x < r.X+4 {
		x = r.X + 4
	}
	pt.Fill(ui.Rect{X: x, Y: r.Y + 4, W: boxW, H: size * 1.9}, withAlpha(blend(sc.Background, sc.Foreground, 0.10), 0.96), 6)
	pt.Text(x+9, r.Y+4+size*0.35, text, size, rgbColor(sc.Foreground))
}

// cellStyle is the resolved look of one cell, which row runs group by.
type cellStyle struct {
	fg, bg    ui.Color
	bgSet     bool
	weight    int
	italic    bool
	underline bool
	strike    bool
	family    string
	size      float32
}

// paintStyle is the frame's palette and typography, from which a cell's style
// is resolved.
type paintStyle struct {
	scheme     scheme
	intense    bool
	mainWeight int
	boldWeight int
	family     string
	size       float32
}

// cellStyle resolves one emulator cell into colors and font attributes.
func (p paintStyle) cellStyle(c vt.Cell) cellStyle {
	fg, ok := colorOf(c.FG, p.scheme.Foreground, p.scheme)
	if !ok {
		fg = p.scheme.Foreground
	}
	bg, bgOK := colorOf(c.BG, p.scheme.Background, p.scheme)
	if !bgOK {
		bg = p.scheme.Background
	}
	if c.Attr&vt.Dim != 0 {
		fg = blend(fg, bg, 0.45)
	}
	if c.Attr&vt.Inverse != 0 {
		fg, bg = bg, fg
	}
	if c.Attr&vt.Hidden != 0 {
		fg = bg
	}
	weight := p.mainWeight
	if c.Attr&vt.Bold != 0 {
		weight = p.boldWeight
		if p.intense && c.FG.Kind() == vt.PaletteColor && c.FG.Index() < 8 {
			fg = p.scheme.ANSI[c.FG.Index()+8]
		}
	}
	return cellStyle{
		fg:        rgbColor(fg),
		bg:        rgbColor(bg),
		bgSet:     c.BG.Kind() != vt.DefaultColor || c.Attr&vt.Inverse != 0,
		weight:    weight,
		italic:    c.Attr&vt.Italic != 0,
		underline: c.Attr&vt.Underline != 0,
		strike:    c.Attr&vt.Strike != 0,
		family:    p.family,
		size:      p.size,
	}
}

// colorOf resolves an emulator color: the palette (16 + 256 cube), a true
// color, or the default when the color is DefaultColor.
func colorOf(c vt.Color, def [3]uint8, sc scheme) ([3]uint8, bool) {
	switch c.Kind() {
	case vt.PaletteColor:
		n := c.Index()
		if n < 16 {
			return sc.ANSI[n], true
		}
		return xterm256(n), true
	case vt.TrueColor:
		r, g, b := c.Components()
		return [3]uint8{r, g, b}, true
	}
	return def, false
}

// BorderColor is the scheme's own line color for the gutter rule: the
// foreground, well muted.
func (s scheme) BorderColor() [3]uint8 { return blend(s.Foreground, s.Background, 0.55) }
