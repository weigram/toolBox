package terminal

import (
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/vivaui/viva/gfx"

	"toolbox/vt"
)

// handleTerminalInput routes one input event to the terminal: text and keys to
// the PTY, the pointer to a selection or to the program's own mouse mode, and
// the wheel to the scrollback. It reports whether it took the event.
func (m *Terminal) handleTerminalInput(c *ui.Context, tb *tab, s *session, ev ui.InputEvent) bool {
	if s == nil {
		return false
	}
	switch ev.Kind {
	case ui.InputCommand:
		switch ev.Text {
		case "copy":
			m.copySelection(c, s)
			return true
		case "paste":
			m.pasteFromClipboard(c, s)
			return true
		case "selectAll":
			s.selectAll()
			m.invalidate()
			return true
		}
		return false

	case ui.InputText:
		if ev.Text == "" {
			return false
		}
		s.clearSelection()
		s.writeString(ev.Text)
		s.bottom()
		m.invalidate()
		return true

	case ui.InputScroll:
		return m.handleScroll(s, ev)

	case ui.InputPointerDown:
		return m.handlePointerDown(c, tb, s, ev)

	case ui.InputPointerMove:
		return m.handlePointerMove(s, ev)

	case ui.InputPointerUp:
		return m.handlePointerUp(c, s, ev)

	case ui.InputKeyDown:
		return m.handleKeyDown(c, tb, s, ev)
	}
	return false
}

// handleKeyDown turns a key into the bytes the program expects.
func (m *Terminal) handleKeyDown(c *ui.Context, tb *tab, s *session, ev ui.InputEvent) bool {
	mods := ev.Mods
	// A dead shell takes Enter as "start again", which is the one thing a
	// terminal that exited can still be asked for.
	if !s.alive() {
		if ev.Key == ui.KeyEnter && mods&^ui.Shift == 0 {
			m.restartTab(tb)
			return true
		}
		return false
	}
	// The copy / paste chords the menu does not cover. Ctrl+C stays the
	// interrupt when nothing is selected, and copies when something is.
	if mods&ui.Super != 0 {
		switch ev.Key {
		case ui.KeyC:
			m.copySelection(c, s)
			return true
		case ui.KeyV:
			m.pasteFromClipboard(c, s)
			return true
		case ui.KeyA:
			s.selectAll()
			m.invalidate()
			return true
		}
	}
	if mods&ui.Ctrl != 0 && mods&ui.Shift != 0 && mods&ui.Super == 0 {
		switch ev.Key {
		case ui.KeyC:
			m.copySelection(c, s)
			return true
		case ui.KeyV:
			m.pasteFromClipboard(c, s)
			return true
		}
	}
	if mods&ui.Ctrl != 0 && mods&ui.Shift == 0 && ev.Key == ui.KeyC && s.hasSelection() {
		m.copySelection(c, s)
		return true
	}
	// Platform conventions Motty layers on top of the protocol.
	if m.handlePlatformKey(s, ev) {
		return true
	}
	// Edit-menu commands arrive as keys too on some platforms; the shortcuts
	// above already answered them.
	if mods&^ui.Shift != 0 {
		// A chord: encode it as the character the key types with modifiers, so
		// Control+A is 0x01 and Alt+B is ESC b.
		if r, ok := chordRune(ev); ok && (mods&ui.Alt != 0 || mods&ui.Ctrl != 0) {
			if b := vt.EncodeKeyEvent(gfx.KeyEvent{Key: gfx.KeyUnknown, Modifiers: gfxMods(mods), Text: string(r)}, s.keyboardFlags(), s.appCursorKeys()); len(b) > 0 {
				s.write(b)
				s.bottom()
				s.clearSelection()
				m.invalidate()
				return true
			}
		}
	}
	if isTypingKey(ev.Key) {
		// A plain letter or digit comes as text, after this event.
		return false
	}
	key := uiKeyToGfx(ev.Key)
	if key == gfx.KeyUnknown {
		return false
	}
	text := ev.Text
	if mods&(ui.Ctrl|ui.Alt|ui.Super) != 0 {
		text = ""
	}
	b := vt.EncodeKeyEvent(gfx.KeyEvent{Key: key, Modifiers: gfxMods(mods), Text: text, Typed: ev.Text}, s.keyboardFlags(), s.appCursorKeys())
	if len(b) == 0 {
		return false
	}
	s.write(b)
	s.bottom()
	s.clearSelection()
	m.invalidate()
	return true
}

// handlePlatformKey applies the two conventions Motty's workbench layers on the
// protocol: Shift+PageUp/PageDown scrolls the view on the main screen, and on
// macOS Option+←/→/Delete send the word-movement escapes the shell knows.
func (m *Terminal) handlePlatformKey(s *session, ev ui.InputEvent) bool {
	modes := s.modes()
	if ev.Mods&ui.Shift != 0 && ev.Mods&ui.Super == 0 && !modes.AltScreen {
		_, rows := s.size()
		step := max(rows-1, 1)
		switch ev.Key {
		case ui.KeyPageUp:
			s.scroll(step)
			m.invalidate()
			return true
		case ui.KeyPageDown:
			s.scroll(-step)
			m.invalidate()
			return true
		}
	}
	if runtime.GOOS == "darwin" && ev.Mods == ui.Alt && s.keyboardFlags() == 0 && !modes.AltScreen {
		switch ev.Key {
		case ui.KeyLeft:
			s.writeString("\x1bb")
			m.invalidate()
			return true
		case ui.KeyRight:
			s.writeString("\x1bf")
			m.invalidate()
			return true
		case ui.KeyBackspace:
			s.writeString("\x1b\x7f")
			m.invalidate()
			return true
		}
	}
	return false
}

// handleScroll scrolls the program's view, or the terminal's own history.
func (m *Terminal) handleScroll(s *session, ev ui.InputEvent) bool {
	if ev.DY == 0 {
		return false
	}
	step := int(ev.DY / 20)
	if step == 0 {
		if ev.DY > 0 {
			step = 1
		} else {
			step = -1
		}
	}
	modes := s.modes()
	// A program that owns the mouse (vim, less, htop) gets the wheel; a
	// full-screen program that did not ask for it scrolls with the arrow keys,
	// the alternate scroll convention the emulator tracks.
	if modes.Mouse != vt.MouseOff && ev.Mods&ui.Shift == 0 {
		b := vt.MouseEventButton(vt.MouseWheelUp)
		if ev.DY < 0 {
			b = vt.MouseWheelDown
		}
		pos := m.cellUnder(s, ev.X, ev.Y)
		n := max(abs(step), 1)
		for i := 0; i < n; i++ {
			if buf, ok := vt.AppendMouse(nil, modes, vt.MouseEvent{
				Kind: vt.MouseWheel, Button: b, Column: pos.Column, Row: pos.Row,
			}); ok {
				s.write(buf)
			}
		}
		return true
	}
	if modes.AltScreen && modes.AlternateScroll {
		seq := "\x1b[A"
		if ev.DY > 0 {
			seq = "\x1b[B"
		}
		n := max(abs(step), 1)
		for i := 0; i < n; i++ {
			s.writeString(seq)
		}
		return true
	}
	if s.scroll(-step) {
		m.invalidate()
	}
	return true
}

// handlePointerDown starts a selection, or reports the press to a program that
// asked for the mouse; a right click pastes when the setting says so.
func (m *Terminal) handlePointerDown(c *ui.Context, tb *tab, s *session, ev ui.InputEvent) bool {
	m.focusReq = true
	m.focusTab = tb.ID
	modes := s.modes()
	if modes.Mouse != vt.MouseOff && ev.Mods&ui.Shift == 0 {
		pos := m.cellUnder(s, ev.X, ev.Y)
		if buf, ok := vt.AppendMouse(nil, modes, vt.MouseEvent{
			Kind: vt.MousePress, Button: mouseButton(ev.Button),
			Modifiers: mouseMods(ev.Mods),
			Column:    pos.Column, Row: pos.Row,
		}); ok {
			s.write(buf)
			return true
		}
	}
	switch ev.Button {
	case 0:
		pos := m.cellUnder(s, ev.X, ev.Y)
		s.startSelection(pos, ev.Clicks)
		m.invalidate()
		return true
	case 1:
		if m.st.st.Settings.RightClickPaste {
			m.pasteFromClipboard(c, s)
			return true
		}
	}
	return false
}

// handlePointerMove extends a drag or tracks the link under the pointer.
func (m *Terminal) handlePointerMove(s *session, ev ui.InputEvent) bool {
	modes := s.modes()
	if modes.Mouse != vt.MouseOff && ev.Mods&ui.Shift == 0 {
		pos := m.cellUnder(s, ev.X, ev.Y)
		if buf, ok := vt.AppendMouse(nil, modes, vt.MouseEvent{
			Kind: vt.MouseMotion, Button: mouseButton(ev.Button),
			Modifiers: mouseMods(ev.Mods),
			Column:    pos.Column, Row: pos.Row,
		}); ok {
			s.write(buf)
		}
		return true
	}
	if ev.Button == 0 {
		if s.dragTo(m.cellUnder(s, ev.X, ev.Y)) {
			m.invalidate()
		}
		return true
	}
	if ev.Button < 0 {
		// Hover: a link under the pointer reads as one (the pointer shape
		// follows on the next frame).
		pos := m.cellUnder(s, ev.X, ev.Y)
		s.mu.Lock()
		s.hoverCell = pos
		link := ""
		if l, ok := s.vt.LinksAt(vt.BufferPosition{Line: s.vt.ViewLine(pos.Row), Column: pos.Column}); ok {
			link = l.Target
		}
		changed := link != s.hoverLink
		s.hoverLink = link
		s.mu.Unlock()
		if changed {
			m.invalidate()
		}
		return true
	}
	return false
}

// handlePointerUp ends a selection (copying it when the setting says so), or
// opens the link that was clicked.
func (m *Terminal) handlePointerUp(c *ui.Context, s *session, ev ui.InputEvent) bool {
	modes := s.modes()
	if modes.Mouse != vt.MouseOff && ev.Mods&ui.Shift == 0 {
		pos := m.cellUnder(s, ev.X, ev.Y)
		if buf, ok := vt.AppendMouse(nil, modes, vt.MouseEvent{
			Kind: vt.MouseRelease, Button: mouseButton(ev.Button),
			Modifiers: mouseMods(ev.Mods),
			Column:    pos.Column, Row: pos.Row,
		}); ok {
			s.write(buf)
		}
		return true
	}
	if ev.Button != 0 {
		return false
	}
	sel := s.endSelection()
	if !sel {
		// A click without a drag: a link may be under it, if the pointer rests
		// on it and the user asked for plain clicks or holds ⌘.
		if link, ok := s.linkAt(m.cellUnder(s, ev.X, ev.Y)); ok && (m.st.st.Settings.LinkPlainClick || ev.Mods&ui.Super != 0) {
			m.openURL(link.Target)
			return true
		}
	}
	if sel && m.st.st.Settings.CopyOnSelect {
		m.copySelection(c, s)
	}
	m.invalidate()
	return true
}

// cellUnder maps element-local coordinates to a terminal cell.
func (m *Terminal) cellUnder(s *session, x, y float32) vt.Position {
	s.mu.Lock()
	cols, rows := s.vt.Size()
	s.mu.Unlock()
	mt := m.lastMetrics
	cw := maxF(mt.cellW, 1)
	ch := maxF(mt.lineH, 1)
	col := int((x - mt.gutterW - mt.padX) / cw)
	row := int((y - mt.padY) / ch)
	return vt.Position{Row: clampInt(row, 0, rows-1), Column: clampInt(col, 0, cols-1)}
}

// copySelection puts the selected text on the clipboard, with a hint saying how
// much went.
func (m *Terminal) copySelection(c *ui.Context, s *session) {
	text := s.selectedText()
	if text == "" {
		s.setHint("没有选中内容")
		m.invalidate()
		return
	}
	m.wantCopy(text)
	s.setHint("已复制 " + itoa(len([]rune(text))) + " 个字符")
	m.invalidate()
}

// pasteFromClipboard types the clipboard into the shell. Text with line breaks
// asks first when the setting wants it, because a paste of many lines can run
// commands the user did not read.
func (m *Terminal) pasteFromClipboard(c *ui.Context, s *session) {
	m.wantPaste(s)
	m.invalidate()
}

// pasteText types clipboard text into a session, asking first when it holds
// line breaks and the setting wants that.
func (m *Terminal) pasteText(s *session, text string) {
	if text == "" {
		s.setHint("剪贴板为空")
		m.invalidate()
		return
	}
	if m.st.st.Settings.PasteConfirm && strings.ContainsAny(text, "\r\n") {
		m.pasteAsk = &pasteRequest{TabID: s.tab.ID, Text: text}
		m.invalidate()
		return
	}
	s.paste(text)
	m.invalidate()
}

// focusTerminal asks for the keyboard focus on the terminal canvas.
func (m *Terminal) focusTerminal() {
	m.focusReq = true
}

// mouseButton maps the framework's button numbers to terminal mouse buttons.
func mouseButton(button int) vt.MouseEventButton {
	switch button {
	case 0:
		return vt.MouseButtonLeft
	case 1:
		return vt.MouseButtonRight
	case 2:
		return vt.MouseButtonMiddle
	}
	return vt.MouseButtonNone
}

// mouseMods maps the modifiers a mouse report carries.
func mouseMods(mods ui.Modifiers) vt.MouseModifiers {
	var out vt.MouseModifiers
	if mods&ui.Shift != 0 {
		out |= vt.MouseModifierShift
	}
	if mods&ui.Alt != 0 {
		out |= vt.MouseModifierMeta
	}
	if mods&ui.Ctrl != 0 {
		out |= vt.MouseModifierControl
	}
	return out
}

// gfxMods is the emulator's modifier set for a framework one.
func gfxMods(mods ui.Modifiers) gfx.Modifiers {
	var out gfx.Modifiers
	if mods&ui.Shift != 0 {
		out |= gfx.ModifierShift
	}
	if mods&ui.Ctrl != 0 {
		out |= gfx.ModifierControl
	}
	if mods&ui.Alt != 0 {
		out |= gfx.ModifierAlt
	}
	if mods&ui.Super != 0 {
		out |= gfx.ModifierMeta
	}
	return out
}

// isTypingKey reports whether a key types a character by itself, so the text
// event that follows is what the program should get.
func isTypingKey(k ui.Key) bool {
	if k >= ui.KeyA && k <= ui.KeyZ {
		return true
	}
	if k >= ui.Key0 && k <= ui.Key9 {
		return true
	}
	switch k {
	case ui.KeySpace, ui.KeyMinus, ui.KeyEqual, ui.KeyComma, ui.KeyPeriod,
		ui.KeySlash, ui.KeySemicolon, ui.KeyQuote, ui.KeyBracketLeft,
		ui.KeyBracketRight, ui.KeyBackslash, ui.KeyBackquote:
		return true
	}
	return false
}

// chordRune returns the character a key types, before modifiers apply, so a
// Control or Alt chord can be encoded as its letter.
func chordRune(ev ui.InputEvent) (rune, bool) {
	if len([]rune(ev.Text)) == 1 {
		return []rune(ev.Text)[0], true
	}
	if r, ok := keyRune(ev.Key); ok {
		// Option+letter sends the unshifted letter; Shift+Option the capital.
		if ev.Mods&ui.Shift != 0 {
			return shiftRune(r), true
		}
		return r, true
	}
	return 0, false
}

// shiftRune is the character a key types with Shift.
func shiftRune(r rune) rune {
	if r >= 'a' && r <= 'z' {
		return r - 'a' + 'A'
	}
	if s, ok := shiftPairs[r]; ok {
		return s
	}
	return r
}

var shiftPairs = map[rune]rune{
	'1': '!', '2': '@', '3': '#', '4': '$', '5': '%', '6': '^', '7': '&', '8': '*', '9': '(', '0': ')',
	'-': '_', '=': '+', '[': '{', ']': '}', '\\': '|', ';': ':', '\'': '"', ',': '<', '.': '>', '/': '?', '`': '~',
	' ': ' ',
}

// keyRune is the unmodified character a key produces, for the keys of a US
// layout the framework names.
func keyRune(k ui.Key) (rune, bool) {
	if k >= ui.KeyA && k <= ui.KeyZ {
		return 'a' + rune(k-ui.KeyA), true
	}
	if k >= ui.Key0 && k <= ui.Key9 {
		return '0' + rune(k-ui.Key0), true
	}
	switch k {
	case ui.KeySpace:
		return ' ', true
	case ui.KeyMinus:
		return '-', true
	case ui.KeyEqual:
		return '=', true
	case ui.KeyComma:
		return ',', true
	case ui.KeyPeriod:
		return '.', true
	case ui.KeySlash:
		return '/', true
	case ui.KeySemicolon:
		return ';', true
	case ui.KeyQuote:
		return '\'', true
	case ui.KeyBracketLeft:
		return '[', true
	case ui.KeyBracketRight:
		return ']', true
	case ui.KeyBackslash:
		return '\\', true
	case ui.KeyBackquote:
		return '`', true
	}
	return 0, false
}

// uiKeyToGfx maps the framework's named keys to the emulator's.
func uiKeyToGfx(k ui.Key) gfx.Key {
	if k >= ui.KeyA && k <= ui.KeyZ {
		return gfx.KeyA + gfx.Key(k-ui.KeyA)
	}
	if k >= ui.Key0 && k <= ui.Key9 {
		return gfx.KeyUnknown // a digit alone is text
	}
	if k >= ui.KeyF1 && k <= ui.KeyF12 {
		return gfx.KeyF1 + gfx.Key(k-ui.KeyF1)
	}
	switch k {
	case ui.KeyEnter:
		return gfx.KeyEnter
	case ui.KeyEscape:
		return gfx.KeyEscape
	case ui.KeyBackspace:
		return gfx.KeyBackspace
	case ui.KeyTab:
		return gfx.KeyTab
	case ui.KeySpace:
		return gfx.KeySpace
	case ui.KeyDelete:
		return gfx.KeyDelete
	case ui.KeyInsert:
		return gfx.KeyInsert
	case ui.KeyHome:
		return gfx.KeyHome
	case ui.KeyEnd:
		return gfx.KeyEnd
	case ui.KeyPageUp:
		return gfx.KeyPageUp
	case ui.KeyPageDown:
		return gfx.KeyPageDown
	case ui.KeyLeft:
		return gfx.KeyLeft
	case ui.KeyRight:
		return gfx.KeyRight
	case ui.KeyUp:
		return gfx.KeyUp
	case ui.KeyDown:
		return gfx.KeyDown
	}
	return gfx.KeyUnknown
}

// pasteRequest is a multiline paste waiting for confirmation.
type pasteRequest struct {
	TabID string
	Text  string
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
