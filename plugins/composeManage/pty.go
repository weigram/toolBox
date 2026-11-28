//go:build !js

package composeManage

import (
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kodecable/crosspty"

	"toolbox/vt"
)

// term holds the live terminal of one project's 命令 tab: a real PTY running an
// interactive shell in the compose folder. crosspty gives a real tty on both
// Unix and Windows (ConPTY). The bytes are fed to the vendored VT emulator
// (vt/, taken from motty) and drawn natively.
type term struct {
	mu   sync.Mutex
	pid  string // project id, for per-project state
	pty  crosspty.Pty
	done chan struct{}

	vt        *vt.Terminal
	cols      int
	rows      int
	pidNum    int    // the shell's pid, to ask ps what runs in the foreground
	line      []rune // shadow of the line being typed, see submitLine
	streaming bool   // a command that follows logs may still be running

	// Text selection, in view coordinates. It follows the content the way the
	// caret does: a selection is a pair of visible cells, and copying asks the
	// emulator for the text between them.
	selOn     bool
	selAnchor vt.Position
	selFocus  vt.Position
	dragging  bool
	cellW     float32 // measured advance of one column, set by the painter
	hint      string
	hintUntil time.Time
}

// termAvailable reports whether a real PTY terminal is available.
func termAvailable() bool { return true }

// ensureTerm starts the PTY shell for a project if not running.
func (m *ComposeManage) ensureTerm(p *Project, cols, rows int) *term {
	if m.opts.NoDocker {
		return nil
	}
	if t := m.terms[p.ID]; t != nil && t.alive() {
		return t
	}
	shell := os.Getenv("SHELL")
	shellArgs := []string{shell, "-l", "-i"}
	if shell == "" {
		if isWindows() {
			shellArgs = []string{"powershell.exe", "-NoLogo"}
		} else {
			shellArgs = []string{"/bin/zsh", "-l", "-i"}
		}
	}
	cols = clampInt(cols, 20, 400)
	rows = clampInt(rows, 6, 300)
	pty, err := crosspty.Start(crosspty.CommandConfig{
		Argv:        shellArgs,
		Dir:         p.Dir(),
		Env:         os.Environ(),
		EnvFallback: map[string]string{"TERM": "xterm-256color"},
		EnvInject:   map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"},
		Size:        crosspty.TermSize{Rows: uint16(rows), Cols: uint16(cols)},
	})
	if err != nil {
		m.appendCmd(p, "PTY 启动失败："+err.Error(), true)
		return nil
	}
	emu := vt.New(cols, rows, vt.DefaultScrollback)
	// Let the emulator answer DA1 / cursor-position / device-status queries,
	// or programs that probe the terminal wait forever. The reply goes
	// straight to the PTY: it runs while the emulator holds its own lock, so
	// it must not take tm.mu.
	emu.SetReply(func(b []byte) { _, _ = pty.Write(b) })
	emu.SetCellPixels(8, 16)
	t := &term{pty: pty, pid: p.ID, pidNum: pty.Pid(), done: make(chan struct{}), vt: emu, cols: cols, rows: rows}
	m.terms[p.ID] = t
	go m.pumpTerm(p, t)
	return t
}

// pumpTerm reads the PTY and feeds the emulator.
func (m *ComposeManage) pumpTerm(p *Project, t *term) {
	buf := make([]byte, 32*1024)
	for {
		n, err := t.pty.Read(buf)
		if n > 0 {
			t.mu.Lock()
			_, _ = t.vt.Write(buf[:n])
			t.mu.Unlock()
			m.throttledInvalidate()
		}
		if err != nil {
			break
		}
	}
	close(t.done)
	m.throttledInvalidate()
}

func (t *term) alive() bool {
	select {
	case <-t.done:
		return false
	default:
		return true
	}
}

// write sends input (keystrokes / a pasted line) to the PTY.
func (t *term) write(s string) {
	t.mu.Lock()
	pty := t.pty
	t.mu.Unlock()
	if pty != nil {
		_, _ = pty.Write([]byte(s))
	}
}

// resize sets the PTY's window size and the emulator's grid, and resets the
// scrollback view so a resize does not leave the user mid-history.
func (t *term) resize(cols, rows int) {
	rows, cols = clampInt(rows, 6, 300), clampInt(cols, 20, 400)
	t.mu.Lock()
	changed := t.cols != cols || t.rows != rows
	if changed {
		t.vt.Resize(cols, rows)
		t.cols, t.rows = cols, rows
	}
	t.mu.Unlock()
	if changed && t.pty != nil {
		_ = t.pty.Resize(crosspty.TermSize{Rows: uint16(rows), Cols: uint16(cols)})
	}
}

// scroll moves the scrollback view (positive goes back in time) and reports
// whether it moved.
func (t *term) scroll(lines int) bool {
	t.mu.Lock()
	moved := t.vt.Scroll(lines)
	t.mu.Unlock()
	return moved
}

// appCursorKeys reports whether the running program asked for application
// cursor keys (DECCKM), which changes the arrows' escape sequences.
func (t *term) appCursorKeys() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.vt.Modes().AppCursorKeys
}

// bottom returns the view to the live screen.
func (t *term) bottom() bool {
	t.mu.Lock()
	moved := t.vt.ScrollToBottom()
	t.mu.Unlock()
	return moved
}

// close terminates the PTY and its shell (crosspty does graceful-then-kill).
func (t *term) close() {
	if t.pty != nil {
		_ = t.pty.Close()
	}
}

// isWindows reports whether the app runs on Windows.
func isWindows() bool { return runtime.GOOS == "windows" }

// cellAt maps a point in the terminal element's box to a visible cell.
func (t *term) cellAt(x, y float32) vt.Position {
	t.mu.Lock()
	cols, rows := t.vt.Size()
	cw := t.cellW
	t.mu.Unlock()
	if cw <= 0 {
		cw = 7.2
	}
	col := int((x - termPadX) / cw)
	row := int((y - termPadY) / termLineH)
	return vt.Position{Row: clampInt(row, 0, rows-1), Column: clampInt(col, 0, cols-1)}
}

// startSelection begins a selection at pos: a plain click starts a drag, a
// double click takes the word under the pointer and a triple click its line.
func (t *term) startSelection(pos vt.Position, clicks int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case clicks >= 3:
		t.selAnchor = vt.Position{Row: pos.Row, Column: 0}
		t.selFocus = vt.Position{Row: pos.Row, Column: t.cols - 1}
		t.selOn, t.dragging = true, false
	case clicks == 2:
		from, to := t.vt.WordBounds(pos)
		t.selAnchor, t.selFocus = from, to
		t.selOn, t.dragging = true, false
	default:
		t.selAnchor, t.selFocus = pos, pos
		t.selOn, t.dragging = true, true
	}
}

// dragTo extends the selection while the pointer is held, reporting whether
// that moved it.
func (t *term) dragTo(pos vt.Position) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.dragging || t.selFocus == pos {
		return false
	}
	t.selFocus = pos
	return true
}

// endSelection stops the drag and reports whether anything is selected.
func (t *term) endSelection() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.dragging = false
	if t.selOn && t.selAnchor == t.selFocus {
		t.selOn = false
	}
	return t.selOn
}

// clearSelection drops the selection.
func (t *term) clearSelection() {
	t.mu.Lock()
	t.selOn, t.dragging = false, false
	t.mu.Unlock()
}

// selectAll selects every visible cell.
func (t *term) selectAll() {
	t.mu.Lock()
	cols, rows := t.vt.Size()
	t.selAnchor = vt.Position{Row: 0, Column: 0}
	t.selFocus = vt.Position{Row: rows - 1, Column: cols - 1}
	t.selOn, t.dragging = true, false
	t.mu.Unlock()
}

// selection is the current visible selection.
func (t *term) selection() (vt.Position, vt.Position, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.selAnchor, t.selFocus, t.selOn
}

// selectedText is the text the selection covers, with soft-wrapped rows joined.
func (t *term) selectedText() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.selOn || t.selAnchor == t.selFocus {
		return ""
	}
	return t.vt.SelectedText(t.selAnchor, t.selFocus)
}

// size is the emulator's grid size.
func (t *term) size() (cols, rows int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.vt.Size()
}

// modes is a snapshot of the terminal modes, for key-routing decisions.
func (t *term) modes() vt.Modes {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.vt.Modes()
}

// keyboardFlags is the kitty keyboard protocol the running program negotiated;
// 0 means it asked for nothing and plain sequences are owed.
func (t *term) keyboardFlags() uint32 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.vt.KeyboardFlags()
}

// hasSelection reports whether a range is selected, so Ctrl+C can copy it
// instead of sending the interrupt.
func (t *term) hasSelection() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.selOn && t.selAnchor != t.selFocus
}

// setHint shows a short notice over the terminal for a moment.
func (t *term) setHint(text string) {
	t.mu.Lock()
	t.hint, t.hintUntil = text, time.Now().Add(1500*time.Millisecond)
	t.mu.Unlock()
}

// hintText is the notice to draw, if it has not expired.
func (t *term) hintText() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.hint == "" || time.Now().After(t.hintUntil) {
		return ""
	}
	return t.hint
}

// clearScreen clears the view and the scrollback and drops the selection.
func (t *term) clearScreen() {
	t.mu.Lock()
	t.selOn, t.dragging = false, false
	t.vt.ClearScreen()
	t.vt.ClearScrollback()
	t.mu.Unlock()
}

// paste writes clipboard text into the PTY, wrapping it for programs that asked
// for bracketed paste so vim and less take it as one paste.
func (t *term) paste(text string) {
	if text == "" {
		return
	}
	t.mu.Lock()
	bracketed := t.vt.Modes().BracketedPaste
	t.mu.Unlock()
	t.write(string(vt.EncodePaste(text, bracketed)))
	t.bottom()
}

// typeLine records text typed at the terminal. It is a shadow of the shell's
// input line, used only to replay it after a log stream is interrupted: while
// `docker logs -f` owns the terminal, the shell never sees what was typed.
func (t *term) typeLine(s string) {
	t.mu.Lock()
	for _, r := range s {
		if r >= 0x20 && r != 0x7f {
			t.line = append(t.line, r)
		}
	}
	if len(t.line) > 512 {
		t.line = t.line[len(t.line)-512:]
	}
	t.mu.Unlock()
}

// backspaceLine drops the last shadowed rune.
func (t *term) backspaceLine() {
	t.mu.Lock()
	if n := len(t.line); n > 0 {
		t.line = t.line[:n-1]
	}
	t.mu.Unlock()
}

// clearLine forgets the shadowed line.
func (t *term) clearLine() {
	t.mu.Lock()
	t.line = t.line[:0]
	t.mu.Unlock()
}

// setStreaming notes whether a log follow was just started, so the next enter
// knows to check for one instead of running ps on every keystroke.
func (t *term) setStreaming(on bool) {
	t.mu.Lock()
	t.streaming = on
	t.mu.Unlock()
}

// foregroundCommand is the command line of whatever owns the terminal: the
// foreground process group when job control gives one, otherwise the shell's
// children. An empty result means the shell is at a prompt.
func (t *term) foregroundCommand() (string, bool) {
	if isWindows() {
		return "", false
	}
	t.mu.Lock()
	pid := t.pidNum
	t.mu.Unlock()
	if pid <= 0 {
		return "", false
	}
	// tpgid is the terminal's foreground process group: the shell itself at a
	// prompt, the running job otherwise. It is the reliable signal, because it
	// also covers jobs that fork their own children.
	if out, err := exec.Command("ps", "-o", "tpgid=", "-p", strconv.Itoa(pid)).Output(); err == nil {
		if tpgid, err := strconv.Atoi(strings.TrimSpace(string(out))); err == nil && tpgid > 0 && tpgid != pid {
			if cmd, err := exec.Command("ps", "-o", "command=", "-p", strconv.Itoa(tpgid)).Output(); err == nil {
				return strings.TrimSpace(string(cmd)), true
			}
		}
	}
	// No job control (a plain `sh`): fall back to whatever the shell spawned.
	kids, err := exec.Command("pgrep", "-P", strconv.Itoa(pid)).Output()
	if err != nil {
		return "", false
	}
	for _, field := range strings.Fields(string(kids)) {
		cmd, err := exec.Command("ps", "-o", "command=", "-p", field).Output()
		if err == nil {
			return strings.TrimSpace(string(cmd)), true
		}
	}
	return "", false
}

// busy reports whether a job holds the terminal, so a command typed into it
// would be swallowed.
func (t *term) busy() bool {
	_, ok := t.foregroundCommand()
	return ok
}

// logStream reports whether the job holding the terminal is a log follow, which
// is the one worth taking over from a typed line: it never reads its input, so
// anything typed into it is lost. Other programs (vim, less) must keep their
// keys, so they are not taken over.
func (t *term) logStream() bool {
	t.mu.Lock()
	streaming := t.streaming
	t.mu.Unlock()
	if !streaming {
		return false
	}
	cmd, ok := t.foregroundCommand()
	if !ok {
		t.setStreaming(false) // the follow has ended
		return false
	}
	return strings.Contains(strings.ToLower(cmd), "logs")
}

// endJobThen interrupts whatever holds the terminal and, once the shell has it
// back, types payload into it.
func (t *term) endJobThen(payload string, stream bool) {
	t.write("\x03")
	t.setStreaming(stream)
	go func() {
		for i := 0; i < 20; i++ {
			time.Sleep(75 * time.Millisecond)
			if !t.busy() {
				break
			}
		}
		if payload != "" {
			t.write(payload)
		}
		t.bottom()
	}()
}

// run types a command at the shell, ending a running log stream first.
func (t *term) run(cmd string) {
	t.clearLine()
	stream := strings.Contains(strings.ToLower(cmd), "logs")
	// Ask about the job that is there now: any job holding the terminal would
	// swallow the command, so it is ended first.
	if t.busy() {
		t.endJobThen(cmd+"\r", stream)
		return
	}
	t.setStreaming(stream)
	t.write(cmd + "\r")
	t.bottom()
}

// submitLine ends a running log stream and then runs the line the user typed
// while it was holding the terminal. It reports whether it took over the enter,
// so the caller does not also send a newline into the stream.
func (t *term) submitLine() bool {
	t.mu.Lock()
	line := string(t.line)
	t.line = t.line[:0]
	t.mu.Unlock()
	if !t.logStream() {
		// The line itself may start a follow; note it so the next enter checks.
		t.setStreaming(strings.Contains(strings.ToLower(line), "logs"))
		return false
	}
	stream := strings.Contains(strings.ToLower(line), "logs")
	if line == "" {
		t.endJobThen("", stream)
	} else {
		t.endJobThen(line+"\r", stream)
	}
	return true
}
