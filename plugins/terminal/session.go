package terminal

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kodecable/crosspty"

	"toolbox/vt"
)

// session is one live terminal: a PTY running an interactive shell, and the VT
// emulator (vt/, the engine Motty ships) the bytes are fed to. Everything a
// tab shows comes from here; the painting code only reads it.
type session struct {
	mu   sync.Mutex
	tab  *tab
	m    *Terminal
	pty  crosspty.Pty
	done chan struct{}
	vt   *vt.Terminal

	cols, rows int
	// cellW and cellH are the metrics of the last frame, which pointer
	// hit-testing uses to find the cell under a point.
	cellW, cellH float32

	// Selection, in view coordinates: a pair of visible cells.
	selOn     bool
	selAnchor vt.Position
	selFocus  vt.Position
	dragging  bool

	dead     bool
	exitNote string

	hint      string
	hintUntil time.Time

	// Pointer feedback: the cell the pointer is over, and the link there.
	hoverCell vt.Position
	hoverLink string

	// pid is the shell's process, which the cwd poll asks where it runs.
	pid int

	// name is what the tab is called, published for the PTY goroutines (a
	// notification names the tab it came from) without reading the UI state.
	name atomic.Value // string
}

// startSession starts the shell of a tab, in the directory it remembers (or
// the plugin's start directory), and returns the new session.
func (m *Terminal) startSession(tb *tab) *session {
	s := &session{tab: tb, m: m, done: make(chan struct{})}
	cols, rows := 100, 24
	if mt := m.lastMetrics; mt.valid {
		cols, rows = mt.cols, mt.rows
	}
	s.cols, s.rows = cols, rows
	emu := vt.New(cols, rows, m.st.st.Settings.Scrollback)
	s.vt = emu
	s.applySettingsLocked()
	s.setName(m.tabName(tb))
	// The emulator's own events: the bell, a program's notifications, its
	// clipboard write and the directory its prompt reports. They run during
	// Write, under the session's lock, so they only touch what is safe from
	// there: the UI's channels, the settings snapshot and the system calls.
	emu.SetBell(func() { m.ringFromPTY() })
	emu.SetNotify(func(n vt.Notification) { m.notifyFromPTY(s, n.Title, n.Body) })
	emu.SetClipboardWrite(func(cw vt.ClipboardWrite) { m.clipboardFromProgram(tb.ID, cw.Text) })
	emu.SetCwdChange(func(cwd vt.Cwd) { m.reportCwd(tb.ID, cwd.Path) })
	tb.s = s

	if m.opts.Headless {
		// Tests, and a build that cannot start a process: a plain emulator with
		// a line of text, so the view still renders and the tests can write.
		_, _ = emu.Write([]byte("headless terminal\r\n"))
		return s
	}

	dir := tb.Cwd
	if dir == "" || !isDir(dir) {
		dir = m.defaultStartDir()
	}
	argv := m.st.st.Settings.shellArgv()
	env := os.Environ()
	pty, err := crosspty.Start(crosspty.CommandConfig{
		Argv:        argv,
		Dir:         dir,
		Env:         env,
		EnvFallback: map[string]string{"TERM": "xterm-256color"},
		EnvInject:   map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor", "TERM_PROGRAM": "toolBox"},
		Size:        crosspty.TermSize{Rows: uint16(rows), Cols: uint16(cols)},
	})
	if err != nil {
		s.dead, s.exitNote = true, "无法启动 shell："+err.Error()
		m.invalidate()
		return s
	}
	s.pty = pty
	s.pid = pty.Pid()
	tb.Cwd = dir
	// Answer the queries a program sends the terminal (DA1, cursor position,
	// device status, color queries) — without that, programs that probe wait.
	emu.SetReply(func(b []byte) { _, _ = pty.Write(b) })
	go m.pump(s)
	m.afterStart(s)
	return s
}

// afterStart types the configured startup commands into a new shell, a moment
// apart so they land after the prompt rather than inside its first redraw.
func (m *Terminal) afterStart(s *session) {
	lines := m.st.st.Settings.startupLines()
	if len(lines) == 0 {
		return
	}
	go func() {
		time.Sleep(400 * time.Millisecond)
		for _, line := range lines {
			s.mu.Lock()
			pty := s.pty
			s.mu.Unlock()
			if pty == nil {
				return
			}
			_, _ = pty.Write([]byte(line + "\r"))
			time.Sleep(150 * time.Millisecond)
		}
		m.invalidate()
	}()
}

// pump reads the PTY and feeds the emulator until the shell ends.
func (m *Terminal) pump(s *session) {
	buf := make([]byte, 32*1024)
	for {
		n, err := s.pty.Read(buf)
		if n > 0 {
			s.mu.Lock()
			if s.vt != nil {
				_, _ = s.vt.Write(buf[:n])
			}
			s.mu.Unlock()
			m.throttledInvalidate()
		}
		if err != nil {
			break
		}
	}
	s.mu.Lock()
	s.dead = true
	s.mu.Unlock()
	m.invalidate()
}

// write sends input to the PTY.
func (s *session) write(b []byte) {
	if len(b) == 0 {
		return
	}
	s.mu.Lock()
	pty := s.pty
	// A headless session (tests, a screenshot) echoes what it is given, so the
	// view shows what would have gone to the shell.
	if pty == nil && s.m.opts.Headless && s.vt != nil {
		_, _ = s.vt.Write(b)
	}
	s.mu.Unlock()
	if pty != nil {
		_, _ = pty.Write(b)
	}
}

// writeString is write for text.
func (s *session) writeString(text string) { s.write([]byte(text)) }

// alive reports whether the shell still runs.
func (s *session) alive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.dead
}

// close ends the shell (crosspty asks politely, then kills it).
func (s *session) close() {
	s.mu.Lock()
	pty := s.pty
	s.mu.Unlock()
	if pty != nil {
		_ = pty.Close()
	}
}

// resize sets the PTY's window size and the emulator's grid.
func (s *session) resize(cols, rows int) {
	cols, rows = clampInt(cols, 10, 500), clampInt(rows, 2, 300)
	s.mu.Lock()
	if s.vt == nil || (s.cols == cols && s.rows == rows) {
		s.mu.Unlock()
		return
	}
	s.vt.Resize(cols, rows)
	s.cols, s.rows = cols, rows
	pty := s.pty
	s.mu.Unlock()
	if pty != nil {
		_ = pty.Resize(crosspty.TermSize{Rows: uint16(rows), Cols: uint16(cols)})
	}
}

// applySettingsLocked pushes the settings that live in the emulator into it:
// the cursor shape, scrollback, word separators and the default colors it
// answers OSC 10/11 with.
func (s *session) applySettingsLocked() {
	if s.vt == nil {
		return
	}
	st := s.m.st.st.Settings
	s.vt.SetScrollbackLimit(st.Scrollback)
	s.vt.SetDefaultCursor(st.CursorStyle())
	s.vt.SetWordSeparators(st.WordSeparators)
	sc := s.m.schemes.get(st.SchemeDark)
	if !s.m.dark {
		sc = s.m.schemes.get(st.SchemeLight)
	}
	s.vt.SetDefaultColors(sc.Foreground, sc.Background)
	s.vt.SetClock(func() int64 { return time.Now().Unix() })
}

// applySettings re-applies the settings to every live session after the user
// changes them.
func (m *Terminal) applySettings() {
	for _, tb := range m.st.st.Tabs {
		if tb.s == nil {
			continue
		}
		tb.s.mu.Lock()
		tb.s.applySettingsLocked()
		tb.s.mu.Unlock()
	}
}

// scroll moves the scrollback view (positive goes back in time) and reports
// whether it moved.
func (s *session) scroll(lines int) bool {
	s.mu.Lock()
	moved := s.vt.Scroll(lines)
	s.mu.Unlock()
	return moved
}

// bottom returns the view to the live screen and reports whether it moved.
func (s *session) bottom() bool {
	s.mu.Lock()
	moved := s.vt.ScrollToBottom()
	s.mu.Unlock()
	return moved
}

func (s *session) appCursorKeys() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vt.Modes().AppCursorKeys
}

func (s *session) modes() vt.Modes {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vt.Modes()
}

func (s *session) keyboardFlags() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vt.KeyboardFlags()
}

func (s *session) size() (cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vt.Size()
}

// cellAt maps a point in the terminal box to a visible cell. The metrics come
// from the last frame, which the painter recorded.
func (s *session) cellAt(x, y float32) vt.Position {
	s.mu.Lock()
	cols, rows := s.vt.Size()
	cw, ch := s.cellW, s.cellH
	s.mu.Unlock()
	if cw <= 0 {
		cw = 8
	}
	if ch <= 0 {
		ch = 18
	}
	col := int(x / cw)
	row := int(y / ch)
	return vt.Position{Row: clampInt(row, 0, rows-1), Column: clampInt(col, 0, cols-1)}
}

// startSelection begins a selection at pos: a plain click starts a drag, a
// double click takes the word under the pointer and a triple click its line.
func (s *session) startSelection(pos vt.Position, clicks int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case clicks >= 3:
		s.selAnchor = vt.Position{Row: pos.Row, Column: 0}
		s.selFocus = vt.Position{Row: pos.Row, Column: s.cols - 1}
		s.selOn, s.dragging = true, false
	case clicks == 2:
		from, to := s.vt.WordBounds(pos)
		s.selAnchor, s.selFocus = from, to
		s.selOn, s.dragging = true, false
	default:
		s.selAnchor, s.selFocus = pos, pos
		s.selOn, s.dragging = true, true
	}
}

// dragTo extends the selection while the pointer is held, reporting whether
// that moved it.
func (s *session) dragTo(pos vt.Position) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dragging || s.selFocus == pos {
		return false
	}
	s.selFocus = pos
	return true
}

// endSelection stops the drag and reports whether anything is selected.
func (s *session) endSelection() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dragging = false
	if s.selOn && s.selAnchor == s.selFocus {
		s.selOn = false
	}
	return s.selOn
}

// hasSelection reports whether a range is selected, so a copy shortcut knows
// there is something to copy.
func (s *session) hasSelection() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.selOn && s.selAnchor != s.selFocus
}

func (s *session) clearSelection() {
	s.mu.Lock()
	s.selOn, s.dragging = false, false
	s.mu.Unlock()
}

// selectAll selects every visible cell.
func (s *session) selectAll() {
	s.mu.Lock()
	cols, rows := s.vt.Size()
	s.selAnchor = vt.Position{Row: 0, Column: 0}
	s.selFocus = vt.Position{Row: rows - 1, Column: cols - 1}
	s.selOn, s.dragging = true, false
	s.mu.Unlock()
}

// selection is the current visible selection.
func (s *session) selection() (vt.Position, vt.Position, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.selAnchor, s.selFocus, s.selOn
}

// selectedText is the text the selection covers, soft-wrapped rows joined.
func (s *session) selectedText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.selOn || s.selAnchor == s.selFocus {
		return ""
	}
	return s.vt.SelectedText(s.selAnchor, s.selFocus)
}

// paste writes clipboard text, wrapped for programs that asked for bracketed
// paste so vim and less take it as one paste.
func (s *session) paste(text string) {
	if text == "" {
		return
	}
	s.mu.Lock()
	bracketed := s.vt.Modes().BracketedPaste
	s.mu.Unlock()
	s.write(vt.EncodePaste(text, bracketed))
	s.bottom()
}

// clearScreen clears the screen and the scrollback, and drops the selection.
func (s *session) clearScreen() {
	s.mu.Lock()
	s.selOn, s.dragging = false, false
	s.vt.ClearScreen()
	s.vt.ClearScrollback()
	s.mu.Unlock()
}

// setHint shows a short notice over the terminal for a moment.
func (s *session) setHint(text string) {
	s.mu.Lock()
	s.hint, s.hintUntil = text, time.Now().Add(1600*time.Millisecond)
	s.mu.Unlock()
}

// hintText is the notice to draw, if it has not expired.
func (s *session) hintText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hint == "" || time.Now().After(s.hintUntil) {
		return ""
	}
	return s.hint
}

// bellRate is how often a bell may ring or flash: a program that rings in a
// loop must not turn into a stroboscope.
const bellRate = 400

// ringFromPTY is the program's bell: a system beep, a flash of the canvas, or
// nothing, by the settings. It runs on the PTY goroutine, so it reads the
// settings snapshot and an atomic clock rather than the UI state.
func (m *Terminal) ringFromPTY() {
	st := m.settings()
	if st.Bell == "off" {
		return
	}
	last := m.lastBell.Load()
	if nowMS()-last < bellRate {
		return
	}
	m.lastBell.Store(nowMS())
	if st.Bell == "system" {
		m.beep()
		return
	}
	m.flashBell()
}

// notifyFromPTY shows a notification a program asked for (OSC 9 / 99), when the
// setting allows it. The title names the tab the program runs in, read from the
// name the UI thread published for it.
func (m *Terminal) notifyFromPTY(s *session, title, body string) {
	if !m.settings().Notifications {
		return
	}
	name := s.publishedName()
	if strings.TrimSpace(title) == "" {
		title = name
	} else if title != name && name != "" {
		title = name + " · " + title
	}
	m.notifySystem(title, body)
}

// setName publishes what the UI calls this tab, for the PTY goroutines.
func (s *session) setName(name string) { s.name.Store(name) }

// publishedName is the tab's name as the UI last wrote it.
func (s *session) publishedName() string {
	if v, ok := s.name.Load().(string); ok && v != "" {
		return v
	}
	return "终端"
}

// oscTitle is the window title a program set (OSC 0/2), for the tab's name.
func (s *session) oscTitle() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.TrimSpace(s.vt.Title())
}

// workingDirectory is the directory the shell reported (OSC 7).
func (s *session) workingDirectory() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cwd, ok := s.vt.WorkingDirectory(); ok {
		return cwd.Path
	}
	return ""
}

// linkAt returns the hyperlink (OSC 8) covering a view cell.
func (s *session) linkAt(pos vt.Position) (vt.Link, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vt.LinksAt(vt.BufferPosition{Line: s.vt.ViewLine(pos.Row), Column: pos.Column})
}

// search finds a literal in the retained buffer, for the find bar.
func (s *session) search(query string, limit int) ([]vt.SearchMatch, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vt.Search(nil, query, limit)
}

// reveal scrolls the view so a buffer line shows, reporting whether it moved.
func (s *session) reveal(line int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vt.RevealLine(line)
}

// bufferGeneration changes when line numbers name other text, which tells the
// find bar its match list is stale.
func (s *session) bufferGeneration() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vt.BufferGeneration()
}

// viewLine maps a view row to the retained buffer's line index.
func (s *session) viewLine(row int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.vt.ViewLine(row)
}

// exitLabel is the line drawn over a dead shell.
func (s *session) exitLabel() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exitNote != "" {
		return s.exitNote
	}
	return "进程已退出"
}

// seedText writes text into the emulator, for the headless mode and tests.
func (s *session) seedText(text string) {
	s.mu.Lock()
	if s.vt != nil {
		_, _ = s.vt.Write([]byte(text))
	}
	s.mu.Unlock()
}
