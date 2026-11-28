package switchHost

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
)

func buildTester(t *testing.T, m *SwitchHost) *ui.Tester {
	t.Helper()
	return ui.NewTester(func(c *ui.Context) {
		m.View(c, &plugin.Host{
			Lang:       func() string { return "zh-CN" },
			T:          func(s string) string { return s },
			Settings:   map[string]string{},
			Invalidate: func() {},
		})
	}, 1200, 820)
}

func hasText(t *ui.Tester, sub string) bool {
	for _, tx := range t.Texts() {
		if strings.Contains(tx, sub) {
			return true
		}
	}
	return false
}

// TestAggregateAndDedup covers entry aggregation and duplicate-record removal.
func TestAggregateAndDedup(t *testing.T) {
	nodes := []*Node{
		{ID: "a", Type: TypeLocal, Title: "A", On: true},
		{ID: "b", Type: TypeLocal, Title: "B", On: false},
		{ID: "c", Type: TypeLocal, Title: "C", On: true},
	}
	entries := map[string]string{
		"a": "127.0.0.1 a.test\n127.0.0.1 both.test\n",
		"b": "9.9.9.9 should-not-appear\n",
		"c": "127.0.0.1 c.test\n127.0.0.1 both.test\n",
	}
	read := func(id string) (string, error) { return entries[id], nil }
	out, err := AggregateSelected(nodes, read, false)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "should-not-appear") {
		t.Fatal("disabled node content leaked into aggregate")
	}
	if !strings.Contains(out, "a.test") || !strings.Contains(out, "c.test") {
		t.Fatalf("missing enabled entries: %q", out)
	}

	deduped, _ := AggregateSelected(nodes, read, true)
	if !strings.Contains(deduped, "# invalid hosts (repeated): 127.0.0.1 both.test") {
		t.Fatalf("dedup marker missing: %q", deduped)
	}
	// The first occurrence survives as a normal line; the repeat is only in
	// the "# invalid hosts (repeated)" marker, and the c.test line still exists.
	if !strings.Contains(deduped, "\n127.0.0.1 both.test\n") &&
		!strings.HasPrefix(deduped, "127.0.0.1 both.test") {
		t.Fatalf("surviving domain missing: %q", deduped)
	}
	if !strings.Contains(deduped, "127.0.0.1 c.test") {
		t.Fatalf("c.test missing: %q", deduped)
	}
}

// TestAppendMode covers the managed-section append writer.
func TestAppendMode(t *testing.T) {
	prev := "127.0.0.1 localhost\n# tail line\n"
	newContent := "1.2.3.4 example.test\n"
	out := MakeAppendContent(prev, newContent)
	if !strings.Contains(out, ContentStartMarker) || !strings.Contains(out, ContentEndMarker) {
		t.Fatalf("markers missing: %q", out)
	}
	if !strings.Contains(out, "127.0.0.1 localhost") || !strings.Contains(out, "# tail line") {
		t.Fatalf("head/tail not preserved: %q", out)
	}
	// Idempotent-ish: re-applying keeps one managed section.
	out2 := MakeAppendContent(out, newContent)
	if strings.Count(out2, ContentStartMarker) != 1 {
		t.Fatalf("re-apply duplicated section: %q", out2)
	}
}

// TestStoreRoundTrip covers the v5 layout write/read.
func TestStoreRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	// Fresh install seeds the system node.
	if len(st.Nodes) != 1 || st.Nodes[0].ID != SystemNodeID {
		t.Fatalf("expected seeded system node, got %+v", st.Nodes)
	}
	st.Nodes = append(st.Nodes, &Node{ID: "e1", Type: TypeLocal, Title: "My Hosts", On: true})
	if err := st.Paths.WriteEntry("e1", "127.0.0.1 x.test\n"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveManifest(); err != nil {
		t.Fatal(err)
	}
	st.Config.RemoveDuplicateRecords = true
	if err := st.SaveConfig(); err != nil {
		t.Fatal(err)
	}

	// Reopen: everything survives.
	st2, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if FindNode(st2.Nodes, "e1") == nil {
		t.Fatal("entry lost on reopen")
	}
	if !st2.Config.RemoveDuplicateRecords {
		t.Fatal("config lost on reopen")
	}
	got, _ := st2.Paths.ReadEntry("e1")
	if got != "127.0.0.1 x.test\n" {
		t.Fatalf("entry content lost: %q", got)
	}
	// v5 format envelope present.
	raw, _ := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if !strings.Contains(string(raw), `"format": "switchhosts-data"`) {
		t.Fatalf("manifest not in v5 envelope: %s", raw)
	}
}

// TestServiceApplySandboxed exercises toggle → aggregate → write to a sandbox
// hosts file, plus undo.
func TestServiceApplySandboxed(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "hosts")
	if err := os.WriteFile(target, []byte("127.0.0.1 localhost\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New(Options{DataDir: filepath.Join(dir, "data"), SandboxHostsPath: target})
	svc := m.svc

	// Add a local entry with content, enabled.
	if err := svc.AddNode(&Node{ID: "h1", Type: TypeLocal, Title: "Test", On: true}, ""); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetContent("h1", "10.0.0.1 my.test\n"); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(target)
	if !strings.Contains(string(body), "10.0.0.1 my.test") {
		t.Fatalf("apply did not write entry: %q", body)
	}
	// Toggle off then apply removes it again.
	if err := svc.SetContent("h1", "10.0.0.1 my.test\n"); err != nil {
		t.Fatal(err)
	}
	if err := svc.ToggleNode("h1", false); err != nil {
		t.Fatal(err)
	}
	body, _ = os.ReadFile(target)
	if strings.Contains(string(body), "10.0.0.1 my.test") {
		t.Fatalf("disabled entry still applied: %q", body)
	}
}

// TestCancelEdit covers the header's 取消 action: it reloads the entry from
// disk and clears the modified flag.
func TestCancelEdit(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "hosts")
	_ = os.WriteFile(target, []byte("127.0.0.1 localhost\n"), 0o644)
	m := New(Options{DataDir: filepath.Join(dir, "data"), SandboxHostsPath: target})
	if err := m.svc.AddNode(&Node{ID: "h1", Type: TypeLocal, Title: "T", On: true}, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.svc.SetContent("h1", "127.0.0.1 keep.test\n"); err != nil {
		t.Fatal(err)
	}
	app := m.app()
	app.selectNode("h1")
	if app.editor == nil {
		t.Fatal("editor not loaded")
	}
	app.editor.Buffer.Set("127.0.0.1 edited.test\n")
	if !app.editor.Buffer.Modified() {
		t.Fatal("buffer should be modified")
	}
	app.CancelEdit()
	if app.editor.Buffer.Modified() {
		t.Fatal("cancel did not clear the modified flag")
	}
	if got := app.editor.Buffer.String(); got != "127.0.0.1 keep.test\n" {
		t.Fatalf("cancel did not restore disk content, got %q", got)
	}
}

// TestSearchByContent covers the sidebar search matching an IP or a domain
// inside an entry's content, not only its title, and the snippet hint that
// says why it matched.
func TestSearchByContent(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "hosts")
	_ = os.WriteFile(target, []byte("127.0.0.1 localhost\n"), 0o644)
	m := New(Options{DataDir: filepath.Join(dir, "data"), SandboxHostsPath: target})
	if err := m.svc.AddNode(&Node{ID: "a", Type: TypeLocal, Title: "alpha", On: true}, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.svc.SetContent("a", "# 云能投\n10.20.162.68 bdss-dm8\n"); err != nil {
		t.Fatal(err)
	}
	if err := m.svc.AddNode(&Node{ID: "b", Type: TypeLocal, Title: "beta", On: true}, ""); err != nil {
		t.Fatal(err)
	}
	if err := m.svc.SetContent("b", "127.0.0.1 localhost\n"); err != nil {
		t.Fatal(err)
	}
	app := m.app()

	// A domain that appears only inside alpha's content.
	app.treeSearch = "bdss-dm8"
	tester := buildTester(t, m)
	tester.Frame()
	if !hasText(tester, "alpha") {
		t.Fatalf("alpha should match by content; texts=%v", tester.Texts())
	}
	if hasText(tester, "beta") {
		t.Fatalf("beta should be filtered out; texts=%v", tester.Texts())
	}
	if !hasText(tester, "bdss-dm8") {
		t.Fatalf("matched content line should be shown; texts=%v", tester.Texts())
	}

	// An IP prefix works the same way.
	app.treeSearch = "10.20.162"
	tester.Frame()
	if !hasText(tester, "alpha") {
		t.Fatalf("alpha should match by IP; texts=%v", tester.Texts())
	}
	if hasText(tester, "beta") {
		t.Fatalf("beta should be filtered out by IP search")
	}

	// Title search still works, and clearing the query shows everything.
	app.treeSearch = "beta"
	tester.Frame()
	if !hasText(tester, "beta") {
		t.Fatalf("title search broken")
	}
	app.treeSearch = ""
	tester.Frame()
	if !hasText(tester, "alpha") || !hasText(tester, "beta") {
		t.Fatalf("clearing the query should show every node")
	}
}

// TestRender ensures every pane renders headlessly and the tree lists nodes.
func TestRender(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "hosts")
	_ = os.WriteFile(target, []byte("127.0.0.1 localhost\n"), 0o644)
	m := New(Options{DataDir: filepath.Join(dir, "data"), SandboxHostsPath: target})
	_ = m.svc.AddNode(&Node{ID: "h1", Type: TypeLocal, Title: "MyHosts", On: true}, "")
	_ = m.svc.SetContent("h1", "127.0.0.1 demo.test\n")

	tester := buildTester(t, m)
	tester.Frame()
	if !hasText(tester, "Switch Hosts") {
		t.Fatalf("toolbar missing; texts=%v", tester.Texts())
	}
	if !hasText(tester, "HOSTS") {
		t.Fatalf("sidebar missing; texts=%v", tester.Texts())
	}
	if !hasText(tester, "MyHosts") {
		t.Fatalf("tree did not list entry; texts=%v", tester.Texts())
	}
	// Select the system node -> editor pane shows the system hosts content.
	app := m.app()
	app.selectNode(SystemNodeID)
	tester.Frame()
	if app.editor == nil {
		t.Fatal("editor not built for system node")
	}
	// Preferences overlay renders without panic.
	app.OpenPreferences()
	tester.Frame()
	app.showPrefs = false
}

// TestThemePreferenceApplied checks the appearance preference reaches the app:
// it is applied at startup from the saved config, and again when the user saves
// a new one.
func TestThemePreferenceApplied(t *testing.T) {
	var applied []string
	m := New(Options{DataDir: t.TempDir(), SetTheme: func(s string) { applied = append(applied, s) }})
	if len(applied) != 1 {
		t.Fatalf("startup should apply the saved appearance once, got %v", applied)
	}
	a := m.app()
	a.prefs = prefsFromConfig(a.cfg)
	a.prefs.theme = "dark"
	a.SavePreferences()
	if len(applied) < 2 || applied[len(applied)-1] != "dark" {
		t.Fatalf("saving the preference did not apply it: %v", applied)
	}
	if a.appearance != "dark" {
		t.Fatalf("appearance = %q", a.appearance)
	}
}
