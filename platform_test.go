package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"toolbox/plugins/launcher"
	"toolbox/plugins/terminal"
)

// seedJSPlugin writes a minimal JS plugin (id) into dir/plugins before the
// platform loads it, so tests have a JS plugin to disable, configure and
// switch to without a shipped example.
func seedJSPlugin(t *testing.T, dir, id, name string, settings bool) {
	t.Helper()
	d := filepath.Join(dir, "plugins", id)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	set := ""
	if settings {
		set = `,"settings":[{"key":"greeting","label":"Greeting"}]`
	}
	manifest := `{"id":"` + id + `","name":"` + name + `","version":"1.0.0","kind":"js","main":"index.js"` + set + `}`
	js := "var exports={};exports.home=function(){return {title:host.setting('greeting')||'Hi',sections:[]}};globalThis.exports=exports;"
	if err := os.WriteFile(filepath.Join(d, "plugin.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "index.js"), []byte(js), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newTestAppWithJS builds an app whose data dir already has a JS plugin, then
// builds the platform so it loads it.
func newTestAppWithJS(t *testing.T, id, name string, settings bool) *app {
	t.Helper()
	dir := t.TempDir()
	seedJSPlugin(t, dir, id, name, settings)
	a := &app{dataDir: dir, pluginSettingsDraft: map[string]string{}}
	a.platform = newPlatform(a)
	return a
}

// TestPlatformRailListsPlugins checks the shell's left rail has an entry for
// the built-in chatBox plugin.
func TestPlatformRailListsPlugins(t *testing.T) {
	a := testApp(t)
	a.platform = newPlatform(a)

	ids := []string{}
	for _, p := range a.platform.reg.All() {
		ids = append(ids, p.Info().ID)
	}
	if !contains(ids, "chatbox") {
		t.Fatalf("plugins = %v, want chatbox", ids)
	}
}

// TestChatboxDockIsInThePlugin checks the chatBox plugin draws its own
// session dock: its View shows the dock's chats and the new-chat button,
// while the platform's settings gear is NOT duplicated inside it.
func TestChatboxDockIsInThePlugin(t *testing.T) {
	a := testApp(t)
	a.platform = newPlatform(a)
	a.platform.switchTo("chatbox")

	tt := ui.NewTester(a.platform.view, 1200, 800)
	tt.Frame()
	if !tt.HasText("新增聊天") {
		t.Errorf("dock's new-chat button missing; texts = %v", tt.Texts())
	}
	// The setting gear lives on the rail once, not also at the dock's foot.
	n := 0
	for _, s := range tt.Texts() {
		if s == "设置" || s == "设置：全局快捷键、地址栏与数据目录" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("settings appears %d times, want 1 (rail only)", n)
	}
}

// TestRemovePlugin checks a JS plugin can be pulled from the rail, and the
// app falls back to another plugin when the removed one was showing.
func TestRemovePlugin(t *testing.T) {
	a := testApp(t)
	a.platform = newPlatform(a)
	a.platform.switchTo("hello")
	a.platform.removePlugin("hello")

	if a.platform.reg.Get("hello") != nil {
		t.Fatal("hello plugin still registered after remove")
	}
	if a.platform.active != "chatbox" {
		t.Errorf("active = %q, want chatbox after removing hello", a.platform.active)
	}
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

// TestDisablePluginHidesRail checks a plugin turned off leaves the rail, and
// turning it back on brings it back.
func TestDisablePluginHidesRail(t *testing.T) {
	a := newTestAppWithJS(t, "demo", "Demo", false)
	if !a.platform.isEnabled("demo") {
		t.Fatal("demo should start enabled")
	}
	a.platform.setEnabled("demo", false)
	tt := ui.NewTester(a.platform.view, 1200, 800)
	tt.Frame()
	if tt.HasText("打开 Demo") {
		t.Errorf("a disabled plugin still shows in the rail; texts = %v", tt.Texts())
	}
	a.platform.setEnabled("demo", true)
	tt.Frame()
	if !tt.HasText("打开 Demo") {
		t.Errorf("an enabled plugin is missing from the rail; texts = %v", tt.Texts())
	}
}

// TestPluginSettingsOpenAndSave checks a plugin's settings page opens from
// its declared settings, and saving writes the values into its storage.
func TestPluginSettingsOpenAndSave(t *testing.T) {
	a := newTestAppWithJS(t, "demo", "Demo", true)
	a.platform.openPluginSettings("demo")
	if a.pluginSettings != "demo" {
		t.Fatalf("pluginSettings = %q, want demo", a.pluginSettings)
	}
	tt := ui.NewTester(a.platform.view, 1200, 800)
	tt.Frame()
	if !tt.HasText("Demo 设置") {
		t.Errorf("settings page not drawn; texts = %v", tt.Texts())
	}
	// Simulate the user filling the greeting and saving.
	a.pluginSettingsDraft["greeting"] = "你好呀"
	pl := a.platform.reg.Get("demo")
	a.platform.savePluginSettings(pl)
	if v, ok := a.pluginKV("demo").Get("greeting"); !ok || v != "你好呀" {
		t.Errorf("saved greeting = %v (ok=%v), want 你好呀", v, ok)
	}
}

// TestChatboxGearOpensItsSettings checks the chat plugin's gear opens the
// chatBox settings dialog (address bar + search URL), and that the manager no
// longer shows a "使用中" tag — the switch says enabled.
func TestChatboxGearOpensItsSettings(t *testing.T) {
	a := testApp(t)
	a.platform = newPlatform(a)
	a.pluginsOpen = true
	tt := ui.NewTester(a.platform.view, 1200, 800)
	tt.Frame()
	if tt.HasText("使用中") {
		t.Errorf("the manager still shows 使用中; texts = %v", tt.Texts())
	}
	if err := tt.Click("设置 chatBox"); err != nil {
		t.Fatalf("click chatBox gear: %v", err)
	}
	tt.Frame()
	if !a.chatboxSettingsOpen {
		t.Fatal("chatBox gear did not open the chatBox settings dialog")
	}
	if !tt.HasText("chatBox 设置") || !tt.HasText("搜索用网址") {
		t.Errorf("chatBox settings dialog missing fields; texts = %v", tt.Texts())
	}
}

// TestTabsArePerPlugin checks the tab bar belongs to the active plugin: with
// chatBox active its chats show as tabs, and with Hello active the top is
// empty — no chat tabs leak into a plugin that has none.
func TestTabsArePerPlugin(t *testing.T) {
	a := newTestAppWithJS(t, "demo", "Demo", false)

	a.platform.switchTo("chatbox")
	tt := ui.NewTester(a.platform.view, 1200, 800)
	tt.Frame()
	if !tt.HasText("ChatGPT") {
		t.Fatalf("chatBox active should show chat tabs; texts=%v", tt.Texts())
	}

	a.platform.switchTo("demo")
	tt2 := ui.NewTester(a.platform.view, 1200, 800)
	tt2.Frame()
	for _, leak := range []string{"ChatGPT", "Claude", "Gemini", "DeepSeek"} {
		if tt2.HasText(leak) {
			t.Errorf("Demo active leaked a chat tab %q; texts=%v", leak, tt2.Texts())
		}
	}
}

// TestTerminalIconKeepsItsColors checks the terminal's mark is a full-colour
// picture of its own, drawn as it is rather than tinted like a monochrome icon.
func TestTerminalIconKeepsItsColors(t *testing.T) {
	a := testApp(t)
	a.platform = newPlatform(a)
	pl := a.platform.reg.Get("terminal")
	if pl == nil {
		t.Fatal("no terminal plugin")
	}
	svg, img, own := a.platform.pluginIconSource(pl)
	if svg == nil || img != nil || !own {
		t.Fatalf("terminal icon: svg=%v img=%v own=%v (want an own-coloured SVG)", svg != nil, img != nil, own)
	}
}

// TestTerminalPluginShowsItsOwnTabs checks the terminal plugin puts its own tab
// strip in the window's top band and nothing of the chat tabs there, and that
// its canvas fills the content area.
func TestTerminalPluginShowsItsOwnTabs(t *testing.T) {
	a := testApp(t)
	a.platform = newPlatform(a)
	if a.platform.reg.Get("terminal") == nil {
		t.Fatal("the terminal plugin is not registered")
	}
	// A headless terminal: the test wants the drawing, not a shell.
	a.platform.reg.Register(terminal.New(terminal.Options{
		DataDir:    filepath.Join(a.dataDir, "pluginsData", "terminal"),
		Version:    "test",
		Headless:   true,
		Invalidate: func() {},
	}))
	a.platform.switchTo("terminal")
	tt := ui.NewTester(a.platform.view, 1200, 800)
	tt.Frame()
	if !tt.HasText("新建终端") {
		t.Fatalf("terminal tab strip missing; texts=%v", tt.Texts())
	}
	if !tt.HasText("查找") || !tt.HasText("设置") {
		t.Fatalf("terminal buttons missing; texts=%v", tt.Texts())
	}
	for _, leak := range []string{"ChatGPT", "Claude"} {
		if tt.HasText(leak) {
			t.Errorf("terminal active leaked a chat tab %q", leak)
		}
	}
	// The rail names the plugin, and its icon resolves (a rail entry with no
	// falling-back letter).
	if r, ok := tt.Find("打开 终端"); !ok || r.H <= 0 {
		t.Fatalf("terminal rail entry missing: %v", tt.Texts())
	}
}

// TestRailClearsTrafficLights checks that with chatBox disabled (so the rail's
// first icon is another plugin's) the top band keeps the first icon clear of
// the window's traffic lights, which sit in the top-left.
func TestRailClearsTrafficLights(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "pluginsEnabled.json"), []byte(`{"chatbox":false}`), 0o644)
	a := &app{dataDir: dir, pluginSettingsDraft: map[string]string{}}
	a.platform = newPlatform(a)
	if a.platform.isEnabled("chatbox") {
		t.Fatal("chatbox should start disabled")
	}
	tt := ui.NewTester(a.platform.view, 1200, 800)
	tt.SetTitleBar(ui.TitleBar{Height: 28, Left: 61, Right: 0})
	tt.Frame()
	for _, name := range []string{"打开 Compose Manager", "打开 Hello"} {
		// The row is a transparent click target; its icon (30px chip centered
		// in the row) is what must clear the lights. Starting below the tab
		// band (>= 30) puts the visible icon at ~y47, past the lights.
		if r, ok := tt.Find(name); ok && r.Y < 30 {
			t.Errorf("%s at Y=%v starts inside the tab band (need >= 30)", name, r.Y)
		}
	}
}

// TestAppsInPluginManager checks where apps are managed: the plugin manager
// offers adding one, an app's gear opens it in the app manager's form, and
// closing that form returns to the plugin list.
func TestAppsInPluginManager(t *testing.T) {
	a := testApp(t)
	l := a.platform.launcher()
	if l == nil {
		t.Skip("launcher not available")
	}
	ap := &launcher.App{Name: "Redis", Kind: "web", URL: "http://localhost:18086"}
	if err := l.AddApp(ap); err != nil {
		t.Fatal(err)
	}

	// The 应用 tab offers adding an app.
	a.pluginsOpen = true
	a.pluginsTab = 1
	tt := ui.NewTester(a.platform.view, 1200, 800)
	tt.Frame()
	if _, ok := tt.Find("＋ 添加应用"); !ok {
		t.Fatal("the plugin manager should offer adding an app")
	}

	// The gear hands the app to the app manager, already filled in.
	a.openLauncherEditor(ap.ID)
	if a.pluginsOpen {
		t.Fatal("the plugin manager should give way to the app manager")
	}
	if !a.launcherOpen {
		t.Fatal("the app manager should open")
	}
	if a.launcherDraft.Editing != ap.ID || a.launcherDraft.Name != "Redis" ||
		a.launcherDraft.URL != "http://localhost:18086" {
		t.Fatalf("draft = %+v", a.launcherDraft)
	}

	// Closing the app manager comes back to the plugin list.
	a.launcherOpen = false
	tt = ui.NewTester(a.platform.view, 1200, 800)
	tt.Frame()
	if !a.pluginsOpen {
		t.Fatal("closing the app manager should return to the plugin list")
	}
}

// TestRailReorder checks a plugin can be moved up or down the rail and that
// the order is kept across a reload (a new platform over the same data dir).
func TestRailReorder(t *testing.T) {
	a := testApp(t)
	p := a.platform
	ids := []string{}
	for _, pl := range p.orderedEnabled() {
		ids = append(ids, pl.Info().ID)
	}
	if len(ids) < 2 {
		t.Skip("need at least two enabled plugins")
	}
	first := ids[0]
	if !p.moveRailItem(first, 1) {
		t.Fatal("moveRailItem returned false")
	}
	after := []string{}
	for _, pl := range p.orderedEnabled() {
		after = append(after, pl.Info().ID)
	}
	if after[1] != first {
		t.Errorf("%q should be second after moving down, order = %v", first, after)
	}
	// A fresh platform over the same data dir keeps the order.
	a2 := &app{dataDir: a.dataDir, pluginSettingsDraft: map[string]string{}}
	re := []string{}
	for _, pl := range newPlatform(a2).orderedEnabled() {
		re = append(re, pl.Info().ID)
	}
	if len(re) >= 2 && re[1] != first {
		t.Errorf("order not persisted across reload: %v", re)
	}
}

// TestRailStableAcrossPlugins checks the rail does not move vertically when the
// active plugin changes — including a web app (whose tab strip is a top row) —
// so selecting or unselecting a plugin never makes the list jump.
func TestRailStableAcrossPlugins(t *testing.T) {
	a := testApp(t)
	ids := []string{}
	for _, pl := range a.platform.orderedEnabled() {
		ids = append(ids, pl.Info().ID)
	}
	if len(ids) < 2 {
		t.Skip("need at least two plugins")
	}
	measure := func() map[string]ui.Rect {
		m := map[string]ui.Rect{}
		tt := ui.NewTester(a.platform.view, 900, 700)
		tt.SetTitleBar(ui.TitleBar{Height: 28, Left: 61})
		tt.Frame()
		for _, id := range ids {
			if r, ok := tt.Find("rail:" + id); ok {
				m[id] = r
			}
		}
		return m
	}
	a.platform.active = ids[0]
	base := measure()
	for _, id := range ids {
		a.platform.active = id
		r := measure()
		for _, x := range ids {
			if base[x] != r[x] {
				t.Errorf("active=%s moved rail %q: %v -> %v", id, x, base[x], r[x])
			}
		}
	}
}
