package terminal

import (
	"log"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
)

// Options is what the app lends the plugin: the window dialogs hang off, the
// directory its state lives in, and the ways to redraw and to show a message.
type Options struct {
	Win        *mygo.Window
	DataDir    string
	Version    string
	Toast      func(string)
	Invalidate func()
	// Headless keeps every tab on a local emulator instead of a real shell, so
	// tests and a screenshot can render without starting processes.
	Headless bool
}

// Terminal is the plugin: a strip of local terminal tabs, each a PTY shell
// drawn with the VT emulator Motty ships.
type Terminal struct {
	opts Options
	st   *store
	// schemes holds the built-in color schemes and the ones under
	// <dataDir>/schemes.
	schemes *schemeLibrary
	// zoom multiplies the font size (⌘= / ⌘- / ⌘0).
	zoom float32
	// dark is the app theme of the last frame, which picks the scheme slot.
	dark bool

	// The last frame's canvas: where it was, and what the grid it fitted was.
	// Pointer hit-testing and the PTY's size come from here.
	lastBox     ui.Rect
	lastMetrics termMetrics
	measure     func(size float32, family, text string) (float32, float32)

	find findState

	// The channels the PTY goroutines hand events to the UI thread: a shell's
	// new directory, and a program's clipboard write waiting for an answer.
	cwdCh  chan cwdEvent
	clipCh chan clipRequest
	// settingsSnap is the settings as the PTY goroutines may read them: a
	// copy published once per frame, so no lock is taken there.
	settingsSnap atomic.Value // settings
	// flashUntil and lastBell are the visual bell and its rate limit, shared
	// with the PTY goroutines.
	flashUntil atomic.Int64
	lastBell   atomic.Int64
	// nextCwdPoll is when the shell's directory is asked again, and pollGen
	// the screen generation it was asked at: an idle shell is not asked again.
	nextCwdPoll int64
	pollTab     string
	pollGen     uint64
	// canvasFocused is whether the terminal had the keyboard in the last
	// frame, which decides whether the caret blinks (and redraws at all).
	canvasFocused bool
	// fontOpen is the font picker overlay, fontFallbackOpen the fallback
	// picker, and fontQuery what either of them searches by.
	fontOpen         bool
	fontFallbackOpen bool
	fontQuery        string
	// nerdFonts are the installed Nerd Font families, found once.
	nerdOnce  sync.Once
	nerdFonts []string

	// Tab drag state: which tab is being dragged, where it started, and where
	// every tab sat in the last frame.
	dragTab     string
	dragTabFrom float32
	nextRects   []tabRect
	tabRects    []tabRect
	pasteAsk    *pasteRequest
	// Clipboard work noted by the input handlers, done at the next frame
	// (the framework's clipboard calls only answer while a view builds).
	copyPending  string
	pastePending *session
	allowClip    string

	settingsOpen bool
	settingsTab  int
	renameOpen   bool
	renameTab    string
	renameDraft  string
	confirmClose string // the tab a close is asking about
	clipAsk      *clipRequest

	toastMsg   string
	toastUntil time.Time

	focusReq bool
	focusTab string // the tab that owns the keyboard focus

	// lastInvalidate is when the last throttled redraw was asked for; the PTY
	// goroutines and the UI thread both touch it, so it is atomic.
	lastInvalidate atomic.Int64
}

// clipRequest is an OSC 52 clipboard write waiting for the user's answer, when
// the setting is "ask".
type clipRequest struct {
	TabID string
	Text  string
}

// New builds the plugin over dir, where its state.json and schemes/ live.
func New(opts Options) *Terminal {
	m := &Terminal{opts: opts, zoom: 1, dark: true,
		cwdCh:  make(chan cwdEvent, 16),
		clipCh: make(chan clipRequest, 8),
	}
	m.settingsSnap.Store(defaultSettings())
	st, err := openStore(opts.DataDir)
	if err != nil {
		log.Printf("terminal: 读取状态失败：%v", err)
	}
	m.st = st
	m.settingsSnap.Store(st.st.Settings)
	if opts.DataDir != "" {
		m.schemes = loadSchemes(opts.DataDir + "/schemes")
	} else {
		m.schemes = loadSchemes("")
	}
	return m
}

// fontFamilyList is the family list the painter draws spans in: the settings'
// list, plus every installed family whose name says Nerd Font, so whatever
// Nerd Font a machine has becomes a fallback without being configured.
func (m *Terminal) fontFamilyList() string {
	return m.st.st.Settings.fontList(m.installedNerdFonts())
}

// installedNerdFonts lists the installed families that are Nerd Fonts, which
// carry the icons a shell prompt and ls --icons draw.
func (m *Terminal) installedNerdFonts() []string {
	m.nerdOnce.Do(func() {
		for _, fam := range installedFamilies() {
			name := strings.ToLower(fam.Name)
			if strings.Contains(name, "nerd font") || strings.HasSuffix(name, " nf") {
				m.nerdFonts = append(m.nerdFonts, fam.Name)
			}
		}
	})
	return m.nerdFonts
}

// SetWin gives the plugin the window after the app made it (the plugin is
// built before the window exists, so dialogs need it later).
func (m *Terminal) SetWin(w *mygo.Window) { m.opts.Win = w }

// Info is the plugin's manifest entry.
func (m *Terminal) Info() plugin.Manifest {
	return plugin.Manifest{
		ID:          "terminal",
		Name:        "终端",
		Version:     m.opts.Version,
		Description: "本地终端：多标签、配色方案、字体与滚回，参考 Motty 的设置，不连接远程。",
		Icon:        "terminal",
		Kind:        "builtin",
	}
}

// OnShown puts the keyboard on the terminal canvas when the plugin comes to the
// front from the rail, so the first key typed lands in the shell.
func (m *Terminal) OnShown() {
	m.focusReq = true
	m.invalidate()
}

// Dir is the plugin's own folder, where its icon may live.
func (m *Terminal) Dir() string { return "plugins/terminal" }

// Dispose ends every shell the plugin started.
func (m *Terminal) Dispose() {
	for _, tb := range m.st.st.Tabs {
		if tb.s != nil {
			tb.s.close()
			tb.s = nil
		}
	}
}

func (m *Terminal) invalidate() {
	if m.opts.Invalidate != nil {
		m.opts.Invalidate()
	}
	if m.opts.Win != nil {
		m.opts.Win.Invalidate()
	}
}

// throttledInvalidate asks for a redraw at most ten times a second, so a
// program printing thousands of lines does not spin the UI.
func (m *Terminal) throttledInvalidate() {
	now := nowMS()
	last := m.lastInvalidate.Load()
	if now-last < 100 {
		return
	}
	if m.lastInvalidate.CompareAndSwap(last, now) {
		m.invalidate()
	}
}

func (m *Terminal) toast(s string) {
	m.toastMsg, m.toastUntil = s, time.Now().Add(1800*time.Millisecond)
	if m.opts.Toast != nil {
		m.opts.Toast(s)
	}
	m.invalidate()
}

// terminalDark is the appearance the terminal shows: its own choice, or the
// app's when it follows the system. The app platform's own theme is never
// touched.
func (m *Terminal) terminalDark(systemDark bool) bool {
	switch m.st.st.Settings.Theme {
	case "dark":
		return true
	case "light":
		return false
	}
	return systemDark
}

// settings is the settings as a PTY goroutine may read them.
func (m *Terminal) settings() settings {
	if v, ok := m.settingsSnap.Load().(settings); ok {
		return v
	}
	return defaultSettings()
}

// publishSettings copies the settings for the PTY goroutines, when they changed
// since the last frame.
func (m *Terminal) publishSettings() { m.settingsSnap.Store(m.st.st.Settings) }

// currentScheme is the scheme the settings and the terminal's own appearance
// choose.
func (m *Terminal) currentScheme() scheme {
	return m.schemes.get(m.st.st.Settings.schemeFor(m.dark))
}

// activeTab is the chosen tab, or the first one when the choice went away.
func (m *Terminal) activeTab() *tab {
	if tb := m.st.active(); tb != nil {
		return tb
	}
	if len(m.st.st.Tabs) > 0 {
		m.st.st.Active = m.st.st.Tabs[0].ID
		return m.st.st.Tabs[0]
	}
	return nil
}

// sessionFor returns the tab's live session, starting its shell on first use.
func (m *Terminal) sessionFor(tb *tab) *session {
	if tb == nil {
		return nil
	}
	if tb.s == nil {
		tb.s = m.startSession(tb)
	}
	return tb.s
}

// restartTab ends a dead (or running) shell and starts a fresh one in the same
// directory.
func (m *Terminal) restartTab(tb *tab) {
	if tb == nil {
		return
	}
	if tb.s != nil {
		tb.s.close()
		tb.s = nil
	}
	tb.s = m.startSession(tb)
	m.invalidate()
}

// tabName is what a tab shows: the name the user gave it, else what the
// settings' title source offers, else its directory.
func (m *Terminal) tabName(tb *tab) string {
	if tb == nil {
		return "终端"
	}
	if name := trimSpace(tb.Title); name != "" {
		return name
	}
	st := m.st.st.Settings.TabTitle
	var osc string
	if tb.s != nil && st != "directory" {
		osc = tb.s.oscTitle()
	}
	if osc != "" {
		return osc
	}
	if tb.Cwd != "" {
		name := dirName(tb.Cwd, homeDir())
		if name != "" {
			return name
		}
	}
	return "终端"
}

// homeDir is os.UserHomeDir under a short name.
func homeDir() string {
	if home, err := userHomeDir(); err == nil {
		return home
	}
	return ""
}

// save writes the state, and reports a failure once per save rather than
// failing silently.
func (m *Terminal) save() {
	if err := m.st.save(); err != nil {
		log.Printf("terminal: 保存状态失败：%v", err)
	}
}
