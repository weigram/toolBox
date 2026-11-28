package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

// testApp makes the platform shell over a temporary data directory, with
// the plugin platform built (the chatBox plugin holding the chats). Win is
// nil: the tests that render the view use the empty-page paths.
func testApp(t *testing.T) *app {
	t.Helper()
	dir := t.TempDir()
	a := &app{
		dataDir:             dir,
		pluginSettingsDraft: map[string]string{},
	}
	a.platform = newPlatform(a)
	return a
}

// TestMoveLegacyDataDir checks the move the app makes when its name changed
// to toolBox: a directory it kept under an old name (chatBox, MyChatBox)
// becomes the one it uses now, so that a rename is not a fresh install.
func TestMoveLegacyDataDir(t *testing.T) {
	base := t.TempDir()
	legacy := filepath.Join(base, "MyChatBox")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(legacy, "storage.json")
	if err := os.WriteFile(marker, []byte(`{"seeded":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// The old MyChatBox directory moves to the new toolBox one.
	fresh := filepath.Join(base, "toolBox")
	moveLegacyDataDir(fresh)
	if _, err := os.Stat(filepath.Join(fresh, "storage.json")); err != nil {
		t.Fatalf("the data did not move: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Error("the old directory is still there")
	}

	// A directory that already exists is not touched.
	other := filepath.Join(base, "second")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	moveLegacyDataDir(other)
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the directory that exists was moved: %v", err)
	}

	// The chatBox name moves too, when nothing newer is there.
	chat := filepath.Join(base, "chatBox")
	if err := os.MkdirAll(chat, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(chat, "storage.json"), []byte(`{}`), 0o644)
	fresh2 := filepath.Join(base, "toolBox2")
	moveLegacyDataDir(fresh2)
	if _, err := os.Stat(filepath.Join(fresh2, "storage.json")); err != nil {
		t.Fatalf("the chatBox data did not move: %v", err)
	}

	// A directory that is itself a legacy name is left alone.
	keep := filepath.Join(base, "chatBox")
	os.MkdirAll(keep, 0o755)
	moveLegacyDataDir(keep)
	if _, err := os.Stat(keep); err != nil {
		t.Error("a legacy path was moved onto itself")
	}
}

// stubProbe replaces the system check of an accelerator for a test, and
// puts the real one back when the test ends.
func stubProbe(t *testing.T, fn func(string) error) {
	t.Helper()
	old := probe
	probe = fn
	t.Cleanup(func() { probe = old })
}

// TestAcceleratorOf checks what a key press becomes: the accelerator's
// canonical text, and nothing for a key with no modifier.
func TestAcceleratorOf(t *testing.T) {
	cases := []struct {
		ev   ui.InputEvent
		want string
	}{
		{ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyM, Mods: ui.Super | ui.Shift}, "Super+Shift+M"},
		{ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySpace, Mods: ui.Alt}, "Alt+Space"},
		{ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyF5, Mods: ui.Ctrl | ui.Alt}, "Ctrl+Alt+F5"},
		{ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeySlash, Mods: ui.Super}, "Super+/"},
		// No modifier: a global shortcut would take the key from every app.
		{ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyM}, ""},
		// A key up, or a key held down, is none either.
		{ui.InputEvent{Kind: ui.InputKeyUp, Key: ui.KeyM, Mods: ui.Super}, ""},
		{ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyM, Mods: ui.Super, Repeat: true}, ""},
	}
	for _, c := range cases {
		got, ok := acceleratorOf(c.ev)
		if c.want == "" {
			if ok {
				t.Errorf("%+v became %q, want nothing", c.ev, got)
			}
			continue
		}
		if !ok || got != c.want {
			t.Errorf("%+v became %q (%v), want %q", c.ev, got, ok, c.want)
		}
	}
}

// TestDisplayAccel checks the accelerator as the settings show it.
func TestDisplayAccel(t *testing.T) {
	// CmdOrCtrl is the ⌘ of macOS and the ⌃ of the others, as it is in mygo.
	cmd := "⌘"
	if runtime.GOOS != "darwin" {
		cmd = "⌃"
	}
	for spec, want := range map[string]string{
		"":                  "未设置",
		"Super+Shift+M":     "⌘⇧M",
		"Ctrl+Alt+Space":    "⌃⌥空格",
		"Super+Shift+Slash": "⌘⇧Slash",
		"CmdOrCtrl+Shift+M": cmd + "⇧M",
	} {
		if got := displayAccel(spec); got != want {
			t.Errorf("%q shows as %q, want %q", spec, got, want)
		}
	}
}

// TestRecordedTakesOrAsks checks what recording a shortcut does: one the
// system takes is kept, and one it refuses asks first.
func TestRecordedTakesOrAsks(t *testing.T) {
	a := testApp(t)
	// Another application holds the accelerator: the system refuses it.
	stubProbe(t, func(string) error { return errors.New("already registered") })

	a.recording = true
	a.recorded("Super+Shift+K")
	if !a.confirmShortcut {
		t.Fatalf("a refused accelerator asked nothing")
	}
	if a.setShortcut == "Super+Shift+K" {
		t.Error("the refused accelerator was kept before the answer")
	}
	if a.recError == "" {
		t.Error("nothing says why it was refused")
	}

	// Saying yes keeps the key, and leaves the shortcut off: turning it on
	// asks about the conflict again.
	a.keepRecorded()
	if a.setShortcut != "Super+Shift+K" {
		t.Errorf("saying yes gave %q", a.setShortcut)
	}
	if a.setShortcutOn {
		t.Error("saying yes turned the shortcut on")
	}
	if a.recording || a.confirmShortcut {
		t.Error("the recorder or the question stayed open")
	}
}

// TestRecordKey checks the keys the recorder handles on its own.
func TestRecordKey(t *testing.T) {
	a := testApp(t)
	a.recording = true
	a.setShortcut, a.setShortcutOn = defaultShortcut, true

	// ⌫ clears the shortcut, and stops the recording.
	if !a.recordKey(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyBackspace}) {
		t.Fatal("the recorder let ⌫ through")
	}
	if a.setShortcut != "" || a.setShortcutOn || a.recording {
		t.Errorf("⌫ gave %q on=%v recording=%v", a.setShortcut, a.setShortcutOn, a.recording)
	}

	// Esc puts the recording away and keeps what there was.
	a.recording, a.setShortcut = true, defaultShortcut
	if !a.recordKey(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyEscape}) {
		t.Fatal("the recorder let Esc through")
	}
	if a.recording || a.setShortcut != defaultShortcut {
		t.Errorf("Esc gave recording=%v, shortcut %q", a.recording, a.setShortcut)
	}

	// A key with no modifier is refused, with a word about it.
	a.recording = true
	if !a.recordKey(ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyM}) {
		t.Fatal("the recorder let a bare key through")
	}
	if a.recError == "" || a.setShortcut != defaultShortcut {
		t.Errorf("a bare key gave %q, error %q", a.setShortcut, a.recError)
	}
}

// TestRecorderTakesKeys checks the recorder through the view: a click on
// the box listens, and the keys pressed after it become the shortcut.
func TestRecorderTakesKeys(t *testing.T) {
	a := testApp(t)
	stubProbe(t, func(string) error { return nil })
	a.openSettings()
	tt := ui.NewTester(a.view, 1200, 800)

	if err := tt.Click("快捷键"); err != nil {
		t.Fatalf("click the recorder: %v", err)
	}
	tt.Frame()
	if !a.recording {
		t.Fatal("the box did not start recording")
	}
	tt.Key(ui.Super|ui.Shift, ui.KeyK)
	tt.Frame()
	if a.recording {
		t.Error("the recorder kept listening after a key")
	}
	if a.setShortcut != "Super+Shift+K" {
		t.Errorf("the recording gave %q", a.setShortcut)
	}
	if a.setShortcutOn {
		t.Error("a new shortcut came on by itself")
	}
}

// TestRecordingTurnsTheShortcutOff checks that a new key is not in use
// until it is turned on, and that recording the same key changes nothing.
func TestRecordingTurnsTheShortcutOff(t *testing.T) {
	a := testApp(t)
	stubProbe(t, func(string) error { return nil })
	a.setShortcut, a.setShortcutOn = "Super+Shift+M", true

	// The same key again: it stays on.
	a.recorded("Super+Shift+M")
	if !a.setShortcutOn {
		t.Error("recording the key in use turned the shortcut off")
	}

	// A different key: off, until the switch says otherwise.
	a.recorded("Super+Shift+K")
	if a.setShortcut != "Super+Shift+K" || a.setShortcutOn {
		t.Errorf("a new key gave %q on=%v", a.setShortcut, a.setShortcutOn)
	}
}

// TestEnablingChecksTheKey checks the switch: it turns the shortcut on only
// when the system takes the key, and asks when it does not.
func TestEnablingChecksTheKey(t *testing.T) {
	a := testApp(t)
	a.setShortcut, a.setShortcutOn = "", false

	// No key to turn on.
	a.tryEnable()
	if a.setShortcutOn || a.recError == "" {
		t.Errorf("no key gave on=%v, error %q", a.setShortcutOn, a.recError)
	}

	// A key the system takes.
	stubProbe(t, func(string) error { return nil })
	a.setShortcut = "Super+Shift+K"
	a.tryEnable()
	if !a.setShortcutOn {
		t.Error("a free key did not turn the shortcut on")
	}

	// A key another application holds: asked about, and off until answered.
	stubProbe(t, func(string) error { return errors.New("already registered") })
	a.setShortcutOn = false
	a.tryEnable()
	if a.setShortcutOn {
		t.Error("a held key turned the shortcut on without asking")
	}
	if !a.confirmShortcut || !a.confirmForEnable {
		t.Errorf("nothing asked: confirm=%v forEnable=%v", a.confirmShortcut, a.confirmForEnable)
	}
	a.enableRecorded()
	if !a.setShortcutOn || a.confirmShortcut {
		t.Errorf("saying yes gave on=%v, question %v", a.setShortcutOn, a.confirmShortcut)
	}

	// Saying no keeps it off.
	a.setShortcutOn = false
	a.tryEnable()
	a.confirmShortcut, a.confirmForEnable = false, false
	if a.setShortcutOn {
		t.Error("saying no turned the shortcut on")
	}
}

// TestSwitchAsksAboutTheKey checks the switch in the view: turning it on
// with a key the system refuses asks before anything happens.
func TestSwitchAsksAboutTheKey(t *testing.T) {
	a := testApp(t)
	a.openSettings()
	a.setShortcut, a.setShortcutOn = "Super+Shift+K", false
	stubProbe(t, func(string) error { return errors.New("already registered") })

	tt := ui.NewTester(a.view, 1200, 800)
	if err := tt.Click("启用快捷键"); err != nil {
		t.Fatalf("click the switch: %v", err)
	}
	tt.Frame()
	if a.setShortcutOn {
		t.Error("the switch turned a held key on")
	}
	if !a.confirmShortcut || !a.confirmForEnable {
		t.Errorf("the switch asked nothing: %v %v", a.confirmShortcut, a.confirmForEnable)
	}
	if !tt.HasText("这个快捷键用不了") {
		t.Errorf("the question does not say what happened: %q", tt.Texts())
	}
}

// TestBuiltinConflict checks the shortcuts of the window the app warns
// about before the system does.
func TestBuiltinConflict(t *testing.T) {
	if got := builtinConflict("Super+N"); got == "" {
		t.Error("⌘N is no conflict")
	}
	if got := builtinConflict("Super+Shift+M"); got != "" {
		t.Errorf("%q is a conflict: %s", "Super+Shift+M", got)
	}
}

// TestSettingsKeepsTheShortcut checks the settings dialog: it shows what
// the app has, and what it saves is what the app keeps.
func TestSettingsKeepsTheShortcut(t *testing.T) {
	a := testApp(t)
	if got := a.chatboxSettings(); got.ShortcutOn || got.Shortcut != defaultShortcut {
		t.Fatalf("the first run has %q on=%v, want the key offered, off",
			got.Shortcut, got.ShortcutOn)
	}
	tt := ui.NewTester(a.view, 1200, 800)
	a.openSettings()
	tt.Frame()
	// 平台设置里只有这几项；地址栏与搜索移到了 chatBox 插件自己的设置。
	for _, want := range []string{"设置", "全局快捷键", "数据目录"} {
		if !tt.HasText(want) {
			t.Errorf("the settings dialog does not show %q: %q", want, tt.Texts())
		}
	}

	// 录制/改成新键位后，启用是关着的；打开它（系统接受）才会生效。
	stubProbe(t, func(string) error { return nil })
	a.setShortcut = "Alt+Shift+C"
	a.tryEnable()
	if !a.setShortcutOn {
		t.Fatal("enabling a free shortcut left it off")
	}
	tt.Click("保存")
	tt.Frame()
	if a.settings {
		t.Error("the settings dialog stayed open")
	}
	if got := a.chatboxSettings(); got.Shortcut != "Alt+Shift+C" || !got.ShortcutOn {
		t.Errorf("saved %q on=%v", got.Shortcut, got.ShortcutOn)
	}

	// Turning the switch off keeps the keys, and stops using them.
	a.openSettings()
	a.setShortcutOn = false
	tt.Frame()
	tt.Click("保存")
	tt.Frame()
	if got := a.chatboxSettings(); got.ShortcutOn {
		t.Error("the shortcut is still on")
	} else if got.Shortcut != "Alt+Shift+C" {
		t.Errorf("the keys were lost: %q", got.Shortcut)
	}
}

// TestToolbarSetting checks the switch that shows the row of page
// controls: off at first, kept in the file, and drawn or not as it says.
func TestToolbarSetting(t *testing.T) {
	a := testApp(t)
	if got := a.chatboxSettings(); got.ShowToolbar {
		t.Error("the toolbar is on at first")
	}
	a.openChatboxSettings()
	tt := ui.NewTester(a.view, 1200, 800)
	// 先出一帧：没画过就没有可点的位置。
	tt.Frame()
	if err := tt.Click("显示地址栏"); err != nil {
		t.Fatalf("click the switch: %v", err)
	}
	tt.Frame()
	if !a.setToolbar {
		t.Fatal("the switch did not turn the toolbar on")
	}
	tt.Click("保存")
	tt.Frame()
	if got := a.chatboxSettings(); !got.ShowToolbar {
		t.Error("saving kept the toolbar off")
	}
}
