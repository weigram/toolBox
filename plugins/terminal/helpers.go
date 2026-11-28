package terminal

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// Small helpers: the file system, the clipboard, notifications, the bell's
// flash, and the events the PTY goroutines hand to the UI thread.

func trimSpace(s string) string    { return strings.TrimSpace(s) }
func userHomeDir() (string, error) { return os.UserHomeDir() }
func nowMS() int64                 { return time.Now().UnixMilli() }

// flushClipboard does the clipboard work the input handlers asked for. The
// framework's clipboard calls are only answered while a view builds, so a copy
// or a paste made in an input handler is noted here and done at the start of
// the next frame.
func (m *Terminal) flushClipboard(c *ui.Context) {
	if text := m.copyPending; text != "" {
		m.copyPending = ""
		c.WriteClipboard(text)
	}
	if s := m.pastePending; s != nil {
		m.pastePending = nil
		text := c.ReadClipboard()
		m.pasteText(s, text)
	}
	if text := m.allowClip; text != "" {
		m.allowClip = ""
		c.WriteClipboard(text)
	}
}

// wantCopy notes text for the clipboard, to be written at the next frame.
func (m *Terminal) wantCopy(text string) { m.copyPending = text }

// wantPaste notes a terminal whose paste should read the clipboard next frame.
func (m *Terminal) wantPaste(s *session) { m.pastePending = s }

// cwdEvent is a directory a shell reported, from its OSC 7 or from the
// process's own working directory, sent from a goroutine to the UI thread.
type cwdEvent struct {
	tabID string
	dir   string
}

// drainEvents folds what the goroutines collected into the UI state: the
// directories the shells moved to, and the clipboard writes a program asked
// for that are waiting for an answer.
func (m *Terminal) drainEvents() {
	moved := false
	for {
		select {
		case ev := <-m.cwdCh:
			if tb := m.st.find(ev.tabID); tb != nil && ev.dir != "" && ev.dir != tb.Cwd {
				tb.Cwd = ev.dir
				m.st.st.LastDir = ev.dir
				m.save()
				moved = true
			}
		default:
			goto clips
		}
	}
clips:
	for {
		select {
		case c := <-m.clipCh:
			m.clipAsk = &c
		default:
			break clips
		}
	}
	// A tab's name follows its directory: the tab strip above was built with
	// the old one, so ask for the frame that shows the new name.
	if moved {
		m.invalidate()
	}
}

// reportCwd publishes a directory the shell moved to, without blocking the
// PTY goroutine.
func (m *Terminal) reportCwd(tabID, dir string) {
	if dir == "" {
		return
	}
	select {
	case m.cwdCh <- cwdEvent{tabID: tabID, dir: dir}:
	default:
	}
}

// clipboardFromProgram applies the OSC 52 clipboard policy: write it, ask the
// user first, or refuse.
func (m *Terminal) clipboardFromProgram(tabID, text string) {
	switch m.st.st.Settings.ClipboardAccess {
	case "allow":
		mygo.Clipboard.WriteText(text)
	case "ask":
		select {
		case m.clipCh <- clipRequest{TabID: tabID, Text: text}:
		default:
		}
	}
}

// notifyThread hands a notification from a PTY goroutine to the system; a
// notification is safe to show from any goroutine.
func (m *Terminal) notifySystem(title, body string) {
	if !mygo.NotificationsSupported() {
		return
	}
	note := mygo.NewNotification(mygo.NotificationOptions{Title: title, Body: body, Group: "toolBox-terminal"})
	go func() { _ = note.Show() }()
}

// beep rings the system bell.
func (m *Terminal) beep() { mygo.Shell.Beep() }

// flashBell flashes the canvas for a moment, the visual bell.
func (m *Terminal) flashBell() {
	m.flashUntil.Store(nowMS() + 130)
	m.invalidate()
}

// bellOn is whether the canvas is inside a visual bell flash.
func (m *Terminal) bellOn() bool { return m.flashUntil.Load() > nowMS() }

// openURL opens a link in the system browser.
func (m *Terminal) openURL(url string) {
	url = strings.TrimSpace(url)
	if url == "" {
		return
	}
	if err := mygo.Shell.OpenExternal(url); err != nil {
		m.toast("打开链接失败：" + err.Error())
	}
}

// revealDir shows a directory in the Finder (Explorer, the file manager).
func (m *Terminal) revealDir(dir string) {
	if dir == "" || !isDir(dir) {
		m.toast("目录不存在")
		return
	}
	if err := mygo.Shell.OpenPath(dir); err != nil {
		m.toast("打开目录失败：" + err.Error())
	}
}

// chooseDirectory shows a native folder chooser.
func (m *Terminal) chooseDirectory(title, start string) (string, bool) {
	opts := mygo.OpenDialogOptions{
		Title:       title,
		DefaultPath: start,
		ButtonLabel: "选择此文件夹",
		Directory:   true,
	}
	if m.opts.Win != nil {
		opts.Parent = m.opts.Win
	}
	picked, err := mygo.Dialog.Open(opts)
	if err != nil || len(picked) == 0 {
		return "", false
	}
	return picked[0], true
}

// pollCwd asks the shell's process for its working directory, so a tab's name
// and "new tab here" follow `cd` even when the shell reports nothing (no OSC 7
// prompt integration). It runs at most every second and a half, and only for
// the chosen tab.
func (m *Terminal) pollCwd() {
	if m.opts.Headless || runtime.GOOS == "windows" {
		return
	}
	if nowMS() < m.nextCwdPoll {
		return
	}
	m.nextCwdPoll = nowMS() + 1500
	tb := m.activeTab()
	if tb == nil || tb.s == nil || !tb.s.alive() {
		return
	}
	tb.s.mu.Lock()
	pid := tb.s.pid
	gen := tb.s.vt.BufferGeneration()
	tb.s.mu.Unlock()
	if pid <= 0 {
		return
	}
	// Only ask when the screen changed since the last ask (or the tab did):
	// an idle shell at its prompt costs nothing.
	if tb.ID == m.pollTab && gen == m.pollGen {
		return
	}
	m.pollTab, m.pollGen = tb.ID, gen
	go func(tabID string, pid int) {
		dir := processCwd(pid)
		if dir != "" {
			m.reportCwd(tabID, dir)
			m.throttledInvalidate()
		}
	}(tb.ID, pid)
}

// processCwd reads the working directory of a process: /proc on Linux, lsof on
// macOS, where the kernel offers no plain file for it.
func processCwd(pid int) string {
	if pid <= 0 {
		return ""
	}
	if runtime.GOOS == "linux" {
		if dir, err := os.Readlink(filepath.Join("/proc", strconv.Itoa(pid), "cwd")); err == nil {
			return dir
		}
		return ""
	}
	out, err := exec.Command("lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "n") && len(line) > 1 {
			return strings.TrimSpace(line[1:])
		}
	}
	return ""
}
