package terminal

import (
	"bytes"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/vivaui/viva/gfx"

	"toolbox/plugin"
	"toolbox/vt"
)

// render draws the plugin in a headless window.
func render(t *testing.T, m *Terminal) *ui.Tester {
	t.Helper()
	tester := ui.NewTester(func(c *ui.Context) {
		m.TabBar(c)
		m.View(c, &plugin.Host{
			Lang:       func() string { return "zh-CN" },
			T:          func(s string) string { return s },
			Invalidate: func() {},
		})
	}, 1100, 760)
	tester.Frame()
	return tester
}

// TestTerminalSettings covers the defaults, the clamping the normalization
// does for an edited state file, and a JSON round trip.
func TestTerminalSettings(t *testing.T) {
	d := defaultSettings()
	if d.FontSize != 13 || d.CursorShape != "block" || d.SchemeDark != "windows-terminal" {
		t.Fatalf("unexpected defaults: %+v", d)
	}
	if d.Scrollback != 5000 || !d.CursorBlink || d.Gutter != "off" {
		t.Fatalf("unexpected defaults: %+v", d)
	}

	s := settings{}
	s.normalizeDefaults()
	if s.FontSize != 13 || s.TabTitle != "auto" || s.ClipboardAccess != "ask" {
		t.Fatalf("empty settings did not normalize to defaults: %+v", s)
	}
	over := settings{FontSize: 99, Padding: -4, Scrollback: 1 << 30, CursorThickness: "nope", LineHeight: ""}
	over.clamp()
	if over.FontSize != 28 || over.Padding != 0 || over.Scrollback != 200000 {
		t.Fatalf("out-of-range settings not clamped: %+v", over)
	}
	if over.LineHeight != "normal" || over.CursorThickness != "medium" {
		t.Fatalf("unknown choices not defaulted: %+v", over)
	}
	// A file of this version keeps a deliberate zero: no padding, no history.
	zero := settings{FontSize: 13, LineHeight: "normal", CursorShape: "block", CursorThickness: "thin",
		Bell: "off", ClipboardAccess: "allow", StartDir: "home", TabTitle: "auto", Gutter: "off",
		Scrollback: 0, Padding: 0}
	zero.clamp()
	if zero.Scrollback != 0 || zero.Padding != 0 {
		t.Fatalf("deliberate zeros must survive: %+v", zero)
	}

	raw, err := json.Marshal(defaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	var back settings
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, d) {
		t.Fatalf("round trip changed settings: %+v", back)
	}
}

// TestTerminalStore covers the state file: one tab to begin with, the chosen
// tab, saving and reading back, and a corrupt file that must not break the
// plugin.
func TestTerminalStore(t *testing.T) {
	dir := t.TempDir()
	st, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(st.st.Tabs) != 1 || st.st.Active != st.st.Tabs[0].ID {
		t.Fatalf("a fresh store wants one chosen tab: %+v", st.st)
	}
	st.st.Settings.FontSize = 16
	tabs := st.st.Tabs
	if err := st.save(); err != nil {
		t.Fatal(err)
	}
	again, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again.st.Settings.FontSize != 16 {
		t.Fatalf("settings not saved: %+v", again.st.Settings)
	}
	// A saved file writes its zero values, so the reader tells it from an
	// older file by its version.
	raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil || !strings.Contains(string(raw), `"version": 1`) {
		t.Fatalf("state file not versioned: %v %s", err, raw)
	}
	if again.st.Tabs[0].ID != tabs[0].ID {
		t.Fatalf("tab ids not preserved: %q vs %q", again.st.Tabs[0].ID, tabs[0].ID)
	}

	corrupt := filepath.Join(dir, "state.json")
	if err := os.WriteFile(corrupt, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	fixed, err := openStore(dir)
	if err != nil {
		t.Fatalf("a corrupt file must not fail the open: %v", err)
	}
	if len(fixed.st.Tabs) != 1 {
		t.Fatalf("corrupt file did not fall back to one tab: %+v", fixed.st)
	}
	if _, err := os.Stat(corrupt + ".corrupt"); err != nil {
		t.Fatalf("the corrupt file was not kept: %v", err)
	}
}

// TestTerminalTabs covers the strip: adding beside the chosen tab, wrapping
// neighbours, reordering, removing, and the last tab staying.
func TestTerminalTabs(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	first := m.st.st.Tabs[0]

	b := m.st.add("/tmp")
	c := m.st.add("/var")
	if m.st.st.Active != c.ID {
		t.Fatalf("a new tab should be chosen: %+v", m.st.st.Active)
	}
	if got := m.st.neighbor(c.ID, 1); got == nil || got.ID != first.ID {
		t.Fatalf("the next tab of the last wraps to the first, got %+v", got)
	}
	if got := m.st.neighbor(c.ID, -1); got == nil || got.ID != b.ID {
		t.Fatalf("the previous tab of the last is the one before it, got %+v", got)
	}
	if !m.moveTab(c.ID, 0) || m.st.st.Tabs[0].ID != c.ID {
		t.Fatalf("move to the front failed: %+v", tabIDs(m.st.st.Tabs))
	}
	if !m.st.remove(c.ID) {
		t.Fatal("remove failed")
	}
	if m.st.remove(first.ID) || len(m.st.st.Tabs) != 2 {
		// two tabs remain; removing them one by one stops at the last
		m.st.remove(m.st.st.Tabs[0].ID)
	}
	if len(m.st.st.Tabs) != 1 {
		t.Fatalf("want the last tab kept, got %d", len(m.st.st.Tabs))
	}
	if m.st.remove(m.st.st.Tabs[0].ID) {
		t.Fatal("the last tab must not be removed")
	}
}

func tabIDs(tabs []*tab) []string {
	var out []string
	for _, tb := range tabs {
		out = append(out, tb.ID)
	}
	return out
}

// TestSchemeLibrary covers the built-in schemes, a custom scheme file, and the
// parser's fallbacks for a file that sets only some colors.
func TestSchemeLibrary(t *testing.T) {
	dir := t.TempDir()
	schemesDir := filepath.Join(dir, "schemes")
	if err := os.MkdirAll(schemesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	custom := "*.background: #101010\n*.foreground: #eeeeee\n*.color1: #ff0000\n*.color2: #00ff00\n"
	if err := os.WriteFile(filepath.Join(schemesDir, "mine.conf"), []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	lib := loadSchemes(schemesDir)
	if s := lib.get("windows-terminal"); s.Background != [3]uint8{0x0c, 0x0c, 0x0c} {
		t.Fatalf("windows-terminal background: %v", s.Background)
	}
	mine, ok := lib.byName["mine"]
	if !ok {
		t.Fatalf("custom scheme not loaded: %v", lib.order)
	}
	if !mine.Dark || mine.ANSI[1] != [3]uint8{0xff, 0, 0} {
		t.Fatalf("custom scheme colors: %+v", mine)
	}
	if mine.ANSI[7] != mine.Foreground {
		t.Fatalf("unset colors should fall back to the foreground: %+v", mine.ANSI)
	}
	if mine.Selection == ([3]uint8{}) {
		t.Fatal("a scheme without a selection color needs a derived one")
	}
	if !containsString(lib.names(true), "mine") || containsString(lib.names(false), "mine") {
		t.Fatalf("a dark file belongs in the dark list only: %v %v", lib.names(true), lib.names(false))
	}
	if lib.get("no-such-scheme").Name != "windows-terminal" {
		t.Fatal("a missing scheme should fall back to the default")
	}

	// The parser refuses a file that holds too little to be a scheme.
	if _, ok := parseScheme("nope", "*.color1: #ff0000\n"); ok {
		t.Fatal("a one-color file is not a scheme")
	}
	if c, ok := parseHexColor("#abc"); !ok || c != [3]uint8{0xaa, 0xbb, 0xcc} {
		t.Fatalf("#abc parsed as %v %v", c, ok)
	}
	if _, ok := parseHexColor("nope"); ok {
		t.Fatal("nope is not a color")
	}
}

// TestTerminalRealShell runs a real PTY shell when the machine has one, to
// check the crosspty wiring: the shell starts, prints its prompt, and answers a
// command typed into the emulator's input path.
func TestTerminalRealShell(t *testing.T) {
	if testing.Short() {
		t.Skip("a real shell is not part of a short run")
	}
	if os.Getenv("SHELL") == "" {
		t.Skip("no SHELL in the environment")
	}
	m := New(Options{DataDir: t.TempDir()})
	tb := m.activeTab()
	s := m.sessionFor(tb)
	t.Cleanup(func() { m.Dispose() })
	if s == nil || !s.alive() {
		t.Fatalf("the shell did not start: %v", s)
	}
	s.writeString("echo toolbox-ok\r")
	// Render while the shell works: the painter reading the emulator and the
	// PTY goroutine writing it is the race the snapshot copies guard against.
	tester := render(t, m)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		tester.Frame()
		s.mu.Lock()
		text := s.vt.Text()
		s.mu.Unlock()
		if strings.Contains(text, "toolbox-ok") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t.Fatalf("the shell never printed the marker; screen was %q", s.vt.Text())
}

// TestTerminalRender draws the plugin and its tab strip, then the terminal's
// own text: the headless session's welcome line must be in the emulator, the
// chosen tab's name in the bar.
func TestTerminalRender(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	tester := render(t, m)

	tb := m.activeTab()
	if tb == nil || tb.s == nil {
		t.Fatal("no session for the chosen tab")
	}
	if !strings.Contains(tb.s.vt.Text(), "headless terminal") {
		t.Fatalf("welcome line missing: %q", tb.s.vt.Text())
	}
	if !tester.HasText("查找") {
		t.Fatalf("tab bar buttons missing: %v", tester.Texts())
	}

	// A second tab shows in the bar, and the first keeps its session.
	m.newTab("/tmp")
	tester.Frame()
	if len(m.st.st.Tabs) != 2 {
		t.Fatalf("want 2 tabs, got %d", len(m.st.st.Tabs))
	}
	if !tester.HasText(m.tabName(m.st.st.Tabs[0])) {
		t.Fatalf("first tab's name missing from the bar: %v", tester.Texts())
	}

	// Clicking the canvas takes the keyboard and shows the IME caret.
	tester.ClickAt(400, 400)
	tester.Frame()
	if _, ok := tester.TextCaret(); !ok {
		t.Fatal("the canvas did not take text input")
	}
}

// TestTerminalTypeAndFind types into the headless terminal and looks for it.
func TestTerminalTypeAndFind(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	tester := render(t, m)
	tester.ClickAt(400, 400)
	tester.Frame()

	tester.Type("echo hello")
	tester.Frame()
	tb := m.activeTab()
	if !strings.Contains(tb.s.vt.Text(), "echo hello") {
		t.Fatalf("typed text not echoed: %q", tb.s.vt.Text())
	}
	// The input method's committed text goes through the same path, which is
	// what makes typing Chinese into the shell work.
	tester.Type("你好，终端")
	tester.Frame()
	if !strings.Contains(tb.s.vt.Text(), "你好，终端") {
		t.Fatalf("wide text not echoed: %q", tb.s.vt.Text())
	}

	m.openFind()
	tester.Frame()
	m.find.query = "hello"
	m.refreshFind()
	if len(m.find.matches) == 0 {
		t.Fatal("find found nothing in the typed line")
	}
	m.closeFind()
	tester.Frame()
}

// TestTerminalScrollbackAndSelection covers the emulator side the view depends
// on: rolling back, selecting, and copying what was selected.
func TestTerminalScrollbackAndSelection(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	tb := m.activeTab()
	s := m.sessionFor(tb)
	s.mu.Lock()
	for i := 0; i < 60; i++ {
		tb.s.vt.Write([]byte("line " + itoa(i) + "\r\n"))
	}
	s.mu.Unlock()
	s.resize(20, 6)
	if !s.scroll(10) {
		t.Fatal("scroll did not move the view")
	}
	if s.vt.ViewOffset() == 0 {
		t.Fatal("view offset stayed at the bottom")
	}
	s.selectAll()
	if got := s.selectedText(); got == "" || !strings.Contains(got, "line") {
		t.Fatalf("select all lost the text: %q", got)
	}
	s.clearScreen()
	if s.vt.ViewOffset() != 0 {
		t.Fatal("clear screen did not return to the live screen")
	}
}

// TestTerminalShortcuts covers the tab keys: a new tab, choosing one by its
// number, and closing one.
func TestTerminalShortcuts(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	m.st.st.Settings.TabConfirm = false
	tester := render(t, m)
	tester.ClickAt(400, 400)
	tester.Frame()

	tester.Key(shortcutMod(), ui.KeyT)
	tester.Frame()
	if len(m.st.st.Tabs) != 2 {
		t.Fatalf("⌘T did not open a tab: %d", len(m.st.st.Tabs))
	}
	tester.Key(shortcutMod(), ui.Key1)
	tester.Frame()
	if m.st.st.Active != m.st.st.Tabs[0].ID {
		t.Fatalf("⌘1 did not choose the first tab: %s", m.st.st.Active)
	}
	tester.Key(shortcutMod(), ui.KeyW)
	tester.Frame()
	if len(m.st.st.Tabs) != 1 {
		t.Fatalf("⌘W did not close a tab: %d", len(m.st.st.Tabs))
	}
	// ⌘= widens the text, ⌘0 puts it back.
	tester.Key(shortcutMod(), ui.KeyEqual)
	tester.Frame()
	if m.zoom <= 1 {
		t.Fatalf("⌘= did not zoom in: %v", m.zoom)
	}
	tester.Key(shortcutMod(), ui.Key0)
	tester.Frame()
	if m.zoom != 1 {
		t.Fatalf("⌘0 did not reset the zoom: %v", m.zoom)
	}
}

// TestTerminalSelectionCopy selects a range with the pointer and copies it.
func TestTerminalSelectionCopy(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	tester := render(t, m)
	tb := m.activeTab()
	s := m.sessionFor(tb)
	s.mu.Lock()
	_, _ = s.vt.Write([]byte("\r\ncopy-me-please\r\n"))
	s.mu.Unlock()
	tester.Frame()

	// The marker's row, in the canvas's own coordinates: the tab bar is 30
	// DIPs tall in this build, then the canvas's padding starts the grid.
	mt := m.lastMetrics
	row := 2
	y := float32(30) + mt.padY + float32(row)*mt.lineH + mt.lineH/2
	tester.Press(mt.padX+2, y)
	tester.Move(mt.padX+mt.cellW*15, y)
	tester.Release(mt.padX+mt.cellW*15, y)
	tester.Frame()
	if !s.hasSelection() {
		t.Fatal("the drag made no selection")
	}
	tester.Key(shortcutMod(), ui.KeyC)
	tester.Frame()
	if got := tester.Clipboard(); !strings.Contains(got, "copy-me-please") {
		t.Fatalf("clipboard holds %q (selection %q, hint %q)", got, s.selectedText(), s.hintText())
	}
}

// TestTerminalCloseConfirm covers the question a close asks while the shell
// runs.
func TestTerminalCloseConfirm(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	m.st.st.Settings.TabConfirm = true
	tester := render(t, m)
	m.newTab("")
	tester.Frame()
	if len(m.st.st.Tabs) != 2 {
		t.Fatalf("want 2 tabs, got %d", len(m.st.st.Tabs))
	}
	active := m.activeTab()
	m.askClose(active)
	tester.Frame()
	if m.confirmClose != active.ID {
		t.Fatal("a running shell's close did not ask first")
	}
	if err := tester.Click("关闭"); err != nil {
		t.Fatalf("confirm dialog button: %v", err)
	}
	tester.Frame()
	if len(m.st.st.Tabs) != 1 {
		t.Fatalf("confirming did not close the tab: %d", len(m.st.st.Tabs))
	}
}

// TestTerminalPasteConfirm covers a multiline paste: it asks first, and the
// text lands in the terminal once the question is answered.
func TestTerminalPasteConfirm(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	tester := render(t, m)
	tester.ClickAt(500, 400)
	tester.Frame()
	tester.SetClipboard("echo one\necho two")
	tester.Key(shortcutMod(), ui.KeyV)
	tester.Frame()
	if m.pasteAsk == nil {
		t.Fatal("a multiline paste did not ask first")
	}
	if !tester.HasText("粘贴多行文本？") {
		t.Fatalf("the paste question is not drawn: %v", tester.Texts())
	}
	if err := tester.Click("粘贴"); err != nil {
		t.Fatalf("paste button: %v", err)
	}
	tester.Frame()
	s := m.sessionFor(m.activeTab())
	s.mu.Lock()
	text := s.vt.Text()
	s.mu.Unlock()
	// A pasted line break is the carriage return Enter sends; a headless
	// session has no shell to echo it as a newline, so the last line overwrites
	// the first and is the one that stays.
	if !strings.Contains(text, "echo two") {
		t.Fatalf("the pasted text is not in the terminal: %q", text)
	}
}

// TestTerminalRightClickPaste covers the right-click-pastes setting.
func TestTerminalRightClickPaste(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	m.st.st.Settings.RightClickPaste = true
	tester := render(t, m)
	tester.ClickAt(500, 400)
	tester.Frame()
	tester.SetClipboard("typed-by-menu")
	tester.RightClickAt(500, 400)
	tester.Frame()
	tester.Frame()
	s := m.sessionFor(m.activeTab())
	s.mu.Lock()
	text := s.vt.Text()
	s.mu.Unlock()
	if !strings.Contains(text, "typed-by-menu") {
		t.Fatalf("a right click did not paste: %q", text)
	}
	if len(tester.Menu()) != 0 {
		t.Fatalf("a right click still opened the menu: %v", tester.Menu())
	}
}

// TestTerminalRename covers a tab's own name, which outranks its directory.
func TestTerminalRename(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	tester := render(t, m)
	tb := m.activeTab()
	tb.Cwd = "/tmp"
	m.openRename(tb)
	tester.Frame()
	m.renameDraft = "构建服务器"
	m.applyRename()
	tester.Frame()
	if tb.Title != "构建服务器" || m.tabName(tb) != "构建服务器" {
		t.Fatalf("rename did not stick: %q / %q", tb.Title, m.tabName(tb))
	}
	if !tester.HasText("构建服务器") {
		t.Fatalf("the new name is not in the tab strip: %v", tester.Texts())
	}
}

// TestTerminalTabTitleSources covers the title source setting.
func TestTerminalTabTitleSources(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	tb := m.activeTab()
	tb.Cwd = "/Users/example/project"
	if got := m.tabName(tb); got != "project" {
		t.Fatalf("auto title from the directory: %q", got)
	}
	tb.s = m.sessionFor(tb)
	tb.s.mu.Lock()
	_, _ = tb.s.vt.Write([]byte("\x1b]2;custom-title\x07"))
	tb.s.mu.Unlock()
	if got := m.tabName(tb); got != "custom-title" {
		t.Fatalf("auto title should prefer the program's: %q", got)
	}
	m.st.st.Settings.TabTitle = "directory"
	if got := m.tabName(tb); got != "project" {
		t.Fatalf("directory title: %q", got)
	}
	// With the program's title as the only source, the same title shows.
	m.st.st.Settings.TabTitle = "title"
	if got := m.tabName(tb); got != "custom-title" {
		t.Fatalf("program title only: %q", got)
	}
	// A tab the user named keeps that name whatever the source.
	tb.Title = "mine"
	if got := m.tabName(tb); got != "mine" {
		t.Fatalf("a custom name should win: %q", got)
	}
}

// TestTerminalFindBar covers opening the find bar with the key, its query and
// Escape closing it again.
func TestTerminalFindBar(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	tester := render(t, m)
	tester.ClickAt(400, 400)
	tester.Frame()
	tester.Key(shortcutMod(), ui.KeyF)
	tester.Frame()
	if !m.find.open {
		t.Fatal("⌘F did not open the find bar")
	}
	m.find.query = "head"
	m.refreshFind()
	tester.Frame()
	if len(m.find.matches) == 0 {
		t.Fatal("the find bar found no match for the welcome line")
	}
	if !tester.HasText("1/1") {
		t.Fatalf("the match count is not shown: %v", tester.Texts())
	}
	tester.Key(0, ui.KeyEscape)
	tester.Frame()
	if m.find.open {
		t.Fatal("Escape did not close the find bar")
	}
}

// TestTerminalKeyEncoding checks the chords the input path encodes: Control
// letters stay control bytes, Alt letters carry the Escape prefix, and the
// special keys keep their sequences.
func TestTerminalKeyEncoding(t *testing.T) {
	cases := []struct {
		key  ui.Key
		mods ui.Modifiers
		want string
	}{
		{ui.KeyC, ui.Ctrl, "\x03"},
		{ui.KeyD, ui.Ctrl, "\x04"},
		{ui.KeyEscape, 0, "\x1b"},
		{ui.KeyEnter, 0, "\r"},
		{ui.KeyTab, 0, "\t"},
		{ui.KeyBackspace, 0, "\x7f"},
	}
	for _, tc := range cases {
		ev := ui.InputEvent{Kind: ui.InputKeyDown, Key: tc.key, Mods: tc.mods}
		got := encodeForTest(ev)
		if got != tc.want {
			t.Fatalf("%v%v encoded as %q, want %q", tc.mods, tc.key, got, tc.want)
		}
	}
	// Alt+b is the word movement the shell reads.
	if got := encodeForTest(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyB, Mods: ui.Alt}); got != "\x1bb" {
		t.Fatalf("Alt+b encoded as %q", got)
	}
}

// encodeForTest is the key-encoding half of handleKeyDown, without a session.
func encodeForTest(ev ui.InputEvent) string {
	mods := gfxMods(ev.Mods)
	if mods != 0 {
		if r, ok := chordRune(ev); ok && (ev.Mods&ui.Alt != 0 || ev.Mods&ui.Ctrl != 0) {
			b := vt.EncodeKeyEvent(gfx.KeyEvent{Key: gfx.KeyUnknown, Modifiers: mods, Text: string(r)}, 0, false)
			if len(b) > 0 {
				return string(b)
			}
		}
	}
	key := uiKeyToGfx(ev.Key)
	if key == gfx.KeyUnknown {
		return ""
	}
	text := ev.Text
	if ev.Mods&(ui.Ctrl|ui.Alt|ui.Super) != 0 {
		text = ""
	}
	return string(vt.EncodeKeyEvent(gfx.KeyEvent{Key: key, Modifiers: mods, Text: text}, 0, false))
}

// TestProcessCwd reads this very process's directory, which is what the tab
// titles and "new tab here" follow without shell integration.
func TestProcessCwd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no process cwd on Windows")
	}
	got := processCwd(os.Getpid())
	if got == "" {
		t.Skip("no lsof on this machine")
	}
	if !isDir(got) {
		t.Fatalf("process cwd %q is not a directory", got)
	}
}

// TestTerminalTabWidthStable covers the strip's frames: a tab keeps its width
// when it becomes the chosen one (no bold, close button always reserved), and
// every tab stays inside the width band.
func TestTerminalTabWidthStable(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	first := m.st.st.Tabs[0]
	first.Title = "short"
	second := m.st.add("")
	second.Title = "a-very-long-hostname-that-should-be-cut-with-an-ellipsis"
	m.save()
	tester := render(t, m)

	widthOf := func(id string) float32 {
		for _, r := range m.tabRects {
			if r.ID == id {
				return r.W
			}
		}
		return -1
	}
	before := widthOf(first.ID)
	if before < tabMinWidth || before > tabMaxWidth {
		t.Fatalf("first tab width %v outside the band [%v,%v]", before, tabMinWidth, tabMaxWidth)
	}
	if w := widthOf(second.ID); w < tabMinWidth || w > tabMaxWidth {
		t.Fatalf("long-named tab width %v outside the band", w)
	}

	m.activate(first.ID)
	tester.Frame()
	if after := widthOf(first.ID); after != before {
		t.Fatalf("the tab changed width when it was chosen: %v -> %v", before, after)
	}
	if after := widthOf(second.ID); after < tabMinWidth || after > tabMaxWidth {
		t.Fatalf("the other tab left the band: %v", after)
	}
}

// TestTerminalFontList covers the family list: the primary first, then the
// user's fallbacks, then the registered fonts, then the built-ins, then the
// generic monospace, with duplicates dropped.
func TestTerminalFontList(t *testing.T) {
	st := settings{FontFamily: "Fira Code", FontFallbacks: stringList{"My Icons", "fira code"}}
	got := st.fontList(nil)
	parts := strings.Split(got, ", ")
	if len(parts) < 4 || parts[0] != "Fira Code" || parts[1] != "monospace" || parts[2] != "My Icons" {
		t.Fatalf("font list head wrong: %v", parts)
	}
	for _, want := range []string{"Symbols Nerd Font Mono", "Apple Symbols"} {
		if !containsString(parts, want) {
			t.Fatalf("built-in fallback %q missing: %v", want, parts)
		}
	}
	if got := strings.Count(strings.ToLower(got), "fira code"); got != 1 {
		t.Fatalf("the primary font must appear once, got %d: %s", got, st.fontList(nil))
	}
	// Without a primary the platform's own monospace leads (a concrete family,
	// so Core Text applies the cascade), then the icon families.
	emptyParts := strings.Split(settings{}.fontList(nil), ", ")
	if len(emptyParts) < 3 || emptyParts[0] != defaultPrimaryFamily() || emptyParts[1] != "monospace" {
		t.Fatalf("empty settings list: %v", emptyParts)
	}
	if !containsString(emptyParts, "Symbols Nerd Font Mono") {
		t.Fatalf("empty settings list lost the icon fallbacks: %v", emptyParts)
	}
}

// TestDefaultFontShowsNerdIcons checks a Nerd Font installed on the machine is
// actually reached from the default font list: the icon glyph renders through
// it rather than as the monospace font's missing-glyph box.
func TestDefaultFontShowsNerdIcons(t *testing.T) {
	if len(New(Options{DataDir: t.TempDir(), Headless: true}).installedNerdFonts()) == 0 {
		t.Skip("no Nerd Font installed on this machine")
	}
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	withIcons := renderGlyph(t, m.fontFamilyList(), "\ue5ff\ue0b0")
	mono := renderGlyph(t, "monospace", "\ue5ff\ue0b0")
	if bytes.Equal(withIcons, mono) {
		t.Fatalf("the default font list still draws the icons as boxes: %s", m.fontFamilyList())
	}
}

// renderGlyph draws one string in a family and returns the PNG.
func renderGlyph(t *testing.T, family, text string) []byte {
	t.Helper()
	tr := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Background(ui.RGB(30, 30, 34)).Padding(8).Children(func() {
			ui.RichText(c, ui.Span{Text: text, Font: family, Size: 22, Color: ui.RGB(255, 255, 255)})
		})
	}, 260, 70)
	tr.Frame()
	var b bytes.Buffer
	if err := png.Encode(&b, tr.Image()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// TestInstalledNerdFonts covers the automatic fallback: whatever Nerd Font a
// machine has installed joins the family list without being configured.
func TestInstalledNerdFonts(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	nerds := m.installedNerdFonts()
	if len(nerds) == 0 {
		t.Skip("no Nerd Font installed on this machine")
	}
	list := m.fontFamilyList()
	for _, name := range nerds {
		if !strings.Contains(list, name) {
			t.Fatalf("installed Nerd Font %q missing from %s", name, list)
		}
	}
}

// TestTerminalFallbackPicker covers the fallback chooser: a family can be
// added and dropped again, and the list feeds the family list.
func TestTerminalFallbackPicker(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	if len(installedFamilies()) == 0 {
		t.Skip("no fonts on this machine to pick")
	}
	name := installedFamilies()[0].Name
	m.fontFallbackOpen = true
	tester := render(t, m)
	if !tester.HasText("选择回退字体") {
		t.Fatalf("the fallback chooser did not draw: %v", tester.Texts())
	}
	if err := tester.Click(name); err != nil {
		t.Fatalf("pick %q: %v", name, err)
	}
	tester.Frame()
	if !containsString(m.st.st.Settings.FontFallbacks, name) {
		t.Fatalf("%q was not added: %v", name, m.st.st.Settings.FontFallbacks)
	}
	if !strings.Contains(m.fontFamilyList(), name) {
		t.Fatalf("the fallback is not in the family list: %s", m.fontFamilyList())
	}
	// Choosing the same family again takes it out.
	if err := tester.Click(name); err != nil {
		t.Fatalf("unpick %q: %v", name, err)
	}
	tester.Frame()
	if containsString(m.st.st.Settings.FontFallbacks, name) {
		t.Fatalf("%q was not removed: %v", name, m.st.st.Settings.FontFallbacks)
	}
}

// TestTerminalFontPicker covers the chooser: it lists the machine's fonts, and
// its "default" row clears the choice.
func TestTerminalFontPicker(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	m.st.st.Settings.FontFamily = "Fira Code"
	m.fontOpen = true
	tester := render(t, m)
	if !tester.HasText("选择字体") || !tester.HasText("默认（系统等宽）") {
		t.Fatalf("the font chooser did not draw: %v", tester.Texts())
	}
	if err := tester.Click("默认（系统等宽）"); err != nil {
		t.Fatalf("default row: %v", err)
	}
	tester.Frame()
	if m.st.st.Settings.FontFamily != "" {
		t.Fatalf("the default row did not clear the font: %q", m.st.st.Settings.FontFamily)
	}
	if m.fontOpen {
		t.Fatal("choosing a font did not close the chooser")
	}
}

// TestTerminalSettingsDialogSizeStable covers the dialog's fixed frame: every
// page is the same height, and the buttons stay at the foot.
func TestTerminalSettingsDialogSizeStable(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Headless: true})
	m.settingsOpen = true
	tester := render(t, m)
	done, ok := tester.Find("完成")
	if !ok {
		t.Fatalf("the dialog has no 完成 button: %v", tester.Texts())
	}
	if done.Y < 400 {
		t.Fatalf("the buttons are not at the dialog's foot: y=%v", done.Y)
	}
	for tab := 1; tab <= 4; tab++ {
		m.settingsTab = tab
		tester.Frame()
		next, ok := tester.Find("完成")
		if !ok {
			t.Fatalf("tab %d lost the 完成 button", tab)
		}
		if d := next.Y - done.Y; d > 0.5 || d < -0.5 {
			t.Fatalf("the dialog moved %v DIPs on tab %d (%v -> %v)", d, tab, done.Y, next.Y)
		}
		if d := next.X - done.X; d > 0.5 || d < -0.5 {
			t.Fatalf("the dialog moved sideways on tab %d", tab)
		}
	}
}

// TestTerminalThemeButton covers the theme button's three steps — 跟随系统、
// 浅色、深色 — and that it only changes the terminal's own scheme.
func TestTerminalThemeButton(t *testing.T) {
	dir := t.TempDir()
	m := New(Options{DataDir: dir, Headless: true})
	tester := render(t, m) // the tester's own appearance is light
	if m.st.st.Settings.Theme != "" || m.dark {
		t.Fatalf("want to start following the system (light): %q dark=%v", m.st.st.Settings.Theme, m.dark)
	}
	if !tester.HasText("终端外观：跟随系统") {
		t.Fatalf("the theme button's tip: %v", tester.Texts())
	}
	steps := []struct {
		tip    string
		choice string
		dark   bool
	}{
		{"终端外观：跟随系统", "light", false},
		{"终端外观：浅色", "dark", true},
		{"终端外观：深色", "", false},
	}
	for _, step := range steps {
		if err := tester.Click(step.tip); err != nil {
			t.Fatalf("click %q: %v", step.tip, err)
		}
		tester.Frame()
		if m.st.st.Settings.Theme != step.choice || m.dark != step.dark {
			t.Fatalf("after %q want %q dark=%v, got %q dark=%v",
				step.tip, step.choice, step.dark, m.st.st.Settings.Theme, m.dark)
		}
	}
	// The choice is remembered, and the terminal's scheme follows it.
	m.setTerminalTheme("dark", false)
	if got := m.currentScheme(); !got.Dark {
		t.Fatalf("dark terminal picked a light scheme: %s", got.Name)
	}
	again := New(Options{DataDir: dir, Headless: true})
	if again.st.st.Settings.Theme != "dark" {
		t.Fatalf("the terminal appearance was not saved: %q", again.st.st.Settings.Theme)
	}
}

// TestTerminalSnapshot writes PNGs of the view when TERMINAL_SNAPSHOT names a
// directory, for looking at the drawing while it is being built.
func TestTerminalSnapshot(t *testing.T) {
	dir := os.Getenv("TERMINAL_SNAPSHOT")
	if dir == "" {
		t.Skip("set TERMINAL_SNAPSHOT to a directory to write pictures of the view")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	seed := func(m *Terminal) {
		tb := m.activeTab()
		s := m.sessionFor(tb)
		s.mu.Lock()
		_, _ = tb.s.vt.Write([]byte("\x1b[1;32muser@host\x1b[0m \x1b[1;34m~\x1b[0m % ls -la\r\n"))
		_, _ = tb.s.vt.Write([]byte("drwxr-xr-x  5 user staff  160 11 26 21:00 .\r\n"))
		_, _ = tb.s.vt.Write([]byte("\x1b[31m-red\x1b[0m \x1b[32m-green\x1b[0m \x1b[33myellow\x1b[0m \x1b[35mmagenta\x1b[0m\r\n"))
		_, _ = tb.s.vt.Write([]byte("\x1b[7m反色\x1b[0m 中文宽字符 abcdef\r\n"))
		_, _ = tb.s.vt.Write([]byte("\x1b[4m下划线\x1b[0m \x1b[3m斜体\x1b[0m \x1b[1m粗体\x1b[0m\r\n"))
		_, _ = tb.s.vt.Write([]byte("PS1 % "))
		s.mu.Unlock()
	}
	shot := func(name string, m *Terminal, dark bool) {
		tester := render(t, m)
		tester.SetDark(dark)
		tester.SetSize(1100, 700)
		tester.Frame()
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tester.Image()); err != nil {
			t.Fatal(err)
		}
	}

	dark := New(Options{DataDir: t.TempDir(), Headless: true})
	dark.st.st.Settings.CursorBlink = false // a picture has one moment: no blink
	seed(dark)
	shot("dark.png", dark, true)

	light := New(Options{DataDir: t.TempDir(), Headless: true})
	light.st.st.Settings.CursorBlink = false
	light.st.st.Settings.Gutter = "both"
	light.st.st.Settings.SchemeLight = "solarized-light"
	seed(light)
	shot("light-gutter.png", light, false)

	settings := New(Options{DataDir: t.TempDir(), Headless: true})
	settings.st.st.Settings.Gutter = "numbers"
	seed(settings)
	settings.settingsOpen = true
	shot("settings.png", settings, true)
	for tab, name := range map[int]string{1: "settings-behaviour.png", 2: "settings-startup.png", 3: "settings-tabs.png", 4: "settings-keys.png"} {
		page := New(Options{DataDir: t.TempDir(), Headless: true})
		seed(page)
		page.settingsOpen = true
		page.settingsTab = tab
		shot(name, page, true)
	}

	picker := New(Options{DataDir: t.TempDir(), Headless: true})
	picker.st.st.Settings.FontFamily = "Fira Code"
	picker.fontOpen = true
	shot("font-picker.png", picker, true)

	tabsShot := New(Options{DataDir: t.TempDir(), Headless: true})
	seed(tabsShot)
	firstTab := tabsShot.st.st.Tabs[0]
	firstTab.Title = "a1@bogon"
	secondTab := tabsShot.st.add("/Users/a1")
	secondTab.Title = "a1@qiu{{SECRET_50750200}}Book-Pro.local"
	tabsShot.st.st.Active = firstTab.ID
	shot("tabs.png", tabsShot, true)

	fallback := New(Options{DataDir: t.TempDir(), Headless: true})
	fallback.st.st.Settings.FontFallbacks = stringList{"Menlo"}
	fallback.fontFallbackOpen = true
	shot("font-fallback.png", fallback, true)

	finding := New(Options{DataDir: t.TempDir(), Headless: true})
	seed(finding)
	finding.openFind()
	finding.find.query = "user"
	finding.refreshFind()
	finding.findStep(1)
	shot("find.png", finding, true)
}
