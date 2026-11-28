package launcher

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
)

// TestStoreRoundTrip checks apps survive a save and load.
func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	m := New(Options{DataDir: dir, Version: "0.1.1"})
	if err := m.AddApp(&App{Name: "Docs", Kind: "web", URL: "http://localhost:3000"}); err != nil {
		t.Fatal(err)
	}
	if err := m.AddApp(&App{Name: "Serve", Kind: "command", Program: "/usr/bin/python3", Args: []string{"-m", "http.server", "8000"}}); err != nil {
		t.Fatal(err)
	}
	m2 := New(Options{DataDir: dir, Version: "0.1.1"})
	if len(m2.Apps()) != 2 {
		t.Fatalf("reloaded %d apps, want 2", len(m2.Apps()))
	}
	if m2.Apps()[1].Program != "/usr/bin/python3" {
		t.Errorf("program lost: %+v", m2.Apps()[1])
	}
}

// TestAppPluginsPerApp checks each app becomes its own plugin with its name and
// an id of the "app-<id>" form.
func TestAppPluginsPerApp(t *testing.T) {
	dir := t.TempDir()
	m := New(Options{DataDir: dir, Version: "0.1.1"})
	_ = m.AddApp(&App{Name: "SwitchHosts", Kind: "command", Program: "switchhost"})
	plugins := m.AppPlugins()
	if len(plugins) != 1 {
		t.Fatalf("got %d plugins, want 1", len(plugins))
	}
	info := plugins[0].Info()
	if info.Name != "SwitchHosts" {
		t.Errorf("name = %q", info.Name)
	}
	if info.ID != "app-"+m.Apps()[0].ID {
		t.Errorf("id = %q, want app-<id>", info.ID)
	}
}

// TestAppPluginViewRendersTerminal checks a command app's View draws its
// terminal (its name) headless.
func TestAppPluginViewRendersTerminal(t *testing.T) {
	dir := t.TempDir()
	m := New(Options{DataDir: dir, Version: "0.1.1"})
	_ = m.AddApp(&App{Name: "MyCmd", Kind: "command", Program: "/bin/echo", Args: []string{"hi"}})
	p := m.AppPlugins()[0]
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { p.View(c, &plugin.Host{}) })
	}, 700, 400)
	tt.Frame()
	if !tt.HasText("MyCmd") {
		t.Errorf("terminal toolbar missing the name; texts=%v", tt.Texts())
	}
}

// TestRemoveApp checks removing an app forgets it and saves.
func TestRemoveApp(t *testing.T) {
	dir := t.TempDir()
	m := New(Options{DataDir: dir, Version: "0.1.1"})
	_ = m.AddApp(&App{Name: "X", Kind: "web", URL: "http://x"})
	id := m.Apps()[0].ID
	m.RemoveApp(id)
	if _, err := os.Stat(filepath.Join(dir, "apps.json")); err != nil {
		t.Fatalf("apps.json missing: %v", err)
	}
	if len(New(Options{DataDir: dir}).Apps()) != 0 {
		t.Error("app not removed after reload")
	}
}

// TestAppIconAndUpdate covers the manager's icon copy and editing: an app's
// icon lives in its own plugin folder as plugin.<ext>, replacing any earlier
// icon, and an edited app keeps its id and is saved.
func TestAppIconAndUpdate(t *testing.T) {
	root := t.TempDir()
	m := New(Options{
		DataDir: filepath.Join(root, "pluginsData", "launcher"),
		AppDir: func(id string) string {
			return filepath.Join(root, "pluginsData", "app-"+id)
		},
	})
	a := &App{Name: "Panel", Kind: "web", URL: "http://localhost:3000"}
	if err := m.AddApp(a); err != nil {
		t.Fatal(err)
	}

	src := filepath.Join(root, "icon.png")
	if err := os.WriteFile(src, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.SetIcon(a.ID, src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.AppDir(a.ID), "plugin.png")); err != nil {
		t.Fatalf("icon not copied: %v", err)
	}

	// Another format replaces it: one icon per app, not two.
	svg := filepath.Join(root, "icon.svg")
	if err := os.WriteFile(svg, []byte("<svg/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.SetIcon(a.ID, svg); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.AppDir(a.ID), "plugin.png")); !os.IsNotExist(err) {
		t.Fatal("the previous icon file should go")
	}
	if _, err := os.Stat(filepath.Join(m.AppDir(a.ID), "plugin.svg")); err != nil {
		t.Fatalf("svg icon not there: %v", err)
	}

	// A file the rail cannot draw is refused rather than copied.
	bad := filepath.Join(root, "icon.txt")
	if err := os.WriteFile(bad, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := m.SetIcon(a.ID, bad); err == nil {
		t.Fatal("an unsupported icon format should be refused")
	}

	// Editing keeps the id and persists.
	a.Name, a.URL = "面板", "http://localhost:4000"
	if err := m.UpdateApp(a); err != nil {
		t.Fatal(err)
	}
	reloaded := New(Options{DataDir: m.opts.DataDir})
	got := reloaded.Find(a.ID)
	if got == nil || got.Name != "面板" || got.URL != "http://localhost:4000" {
		t.Fatalf("reloaded app = %+v", got)
	}

	// The app's plugin points the platform at that same icon folder.
	if dir := reloaded.AppPlugins()[0].Dir(); dir != reloaded.AppDir(a.ID) {
		t.Fatalf("plugin dir = %q, want %q", dir, reloaded.AppDir(a.ID))
	}
}
