package terminal

import (
	"github.com/egoist/mygo/ui"

	"toolbox/vt"
)

// findState is the find bar: whether it shows, what it looks for, and the
// matches it found in one tab's retained buffer.
type findState struct {
	open    bool
	query   string
	tabID   string
	matches []vt.SearchMatch
	current int
	gen     uint64
	// focus asks the query field for the keyboard focus, once per opening.
	focus bool
}

// openFind shows the find bar over the chosen tab.
func (m *Terminal) openFind() {
	tb := m.activeTab()
	if tb == nil {
		return
	}
	m.find.open = true
	m.find.tabID = tb.ID
	m.find.focus = true
	m.refreshFind()
	m.invalidate()
}

// closeFind hides the find bar and drops the matches.
func (m *Terminal) closeFind() {
	m.find.open = false
	m.find.matches = m.find.matches[:0]
	m.find.current = 0
	m.focusTerminal()
	m.invalidate()
}

// refreshFind recomputes the matches of the chosen tab.
func (m *Terminal) refreshFind() {
	f := &m.find
	f.matches = f.matches[:0]
	f.current = 0
	if f.query == "" {
		return
	}
	tb := m.st.find(f.tabID)
	if tb == nil || tb.s == nil {
		return
	}
	matches, _ := tb.s.search(f.query, 5000)
	f.matches = matches
	f.gen = tb.s.bufferGeneration()
}

// findMatches hands the painter the matches of a session, recomputing them
// when the buffer changed under them. current is -1 when nothing matches.
func (m *Terminal) findMatches(s *session, out *[]vt.SearchMatch, current *int) {
	*out = (*out)[:0]
	*current = -1
	f := &m.find
	if !f.open || f.query == "" || s.tab == nil || s.tab.ID != f.tabID {
		return
	}
	if gen := s.bufferGeneration(); gen != f.gen {
		f.matches, _ = s.search(f.query, 5000)
		f.gen = gen
		if f.current >= len(f.matches) {
			f.current = max(len(f.matches)-1, 0)
		}
	}
	*out = f.matches
	if len(f.matches) > 0 {
		*current = clampInt(f.current, 0, len(f.matches)-1)
	}
}

// findStep moves to the next or previous match and scrolls it into view.
func (m *Terminal) findStep(step int) {
	f := &m.find
	if !f.open || len(f.matches) == 0 {
		return
	}
	f.current = (f.current + step + len(f.matches)) % len(f.matches)
	if tb := m.st.find(f.tabID); tb != nil && tb.s != nil {
		tb.s.reveal(f.matches[f.current].Start.Line)
	}
	m.invalidate()
}

// findBar draws the find row above the terminal: the query, the count, the
// arrows and a close button.
func (m *Terminal) findBar(c *ui.Context) {
	t := c.Theme()
	f := &m.find
	ui.Row(c).Height(38).Padding(4, 10).Gap(6).AlignItems(ui.Center).
		Background(t.Surface).Border(0, t.Border).Children(func() {
		ui.Icon(c, searchIcon).Size(14, 14).TextColor(t.TextMuted)
		field := ui.TextInput(c, &f.query).Placeholder("在终端中查找…").Grow(1).Height(28)
		if f.focus {
			field.Focus()
			f.focus = false
		}
		label := "0/0"
		if n := len(f.matches); n > 0 {
			label = itoa(f.current+1) + "/" + itoa(n)
		}
		ui.Text(c, label).FontSize(11).TextColor(t.TextMuted).Width(56)
		arrow := func(id string, icon *ui.SVG, step int) {
			b := ui.Row(c).Size(24, 24).Radius(5).AlignItems(ui.Center).Justify(ui.Center)
			b.Label(id)
			b.Tooltip(id)
			if b.Hovered() {
				b.Background(t.SurfaceHover)
			}
			if b.Clicked() {
				m.findStep(step)
			}
			b.Children(func() { ui.Icon(c, icon).Size(13, 13).TextColor(t.TextMuted) })
		}
		arrow("上一个", upChevron, -1)
		arrow("下一个", downChevron, 1)
		close := ui.Row(c).Size(24, 24).Radius(5).AlignItems(ui.Center).Justify(ui.Center)
		close.Label("关闭查找")
		close.Tooltip("关闭查找（Esc）")
		if close.Hovered() {
			close.Background(t.SurfaceHover)
		}
		if close.Clicked() {
			m.closeFind()
		}
		close.Children(func() { ui.Icon(c, closeIcon).Size(12, 12).TextColor(t.TextMuted) })
		// A query typed here re-searches at once; Enter walks the matches.
		field.OnSubmit(func() { m.findStep(1) })
		field.OnChange(func() { m.refreshFind() })
		field.OnShortcut(0, ui.KeyEscape, func() { m.closeFind() })
		field.OnShortcut(ui.Shift, ui.KeyEnter, func() { m.findStep(-1) })
	})
}
