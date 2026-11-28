package composeManage

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
	"toolbox/vt"
)

// buildTester renders the plugin's View in a headless UI tester.
func buildTester(t *testing.T, m *ComposeManage) *ui.Tester {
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

// TestComposeManageData covers the data model: seed, services, conflicts,
// variants, start/stop logs.
func TestComposeManageData(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	if len(m.store.St.Projects) != 3 {
		t.Fatalf("want 3 seed projects, got %d", len(m.store.St.Projects))
	}
	running := 0
	for _, p := range m.store.St.Projects {
		if p.Running {
			running++
		}
	}
	if running != 2 {
		t.Fatalf("want 2 running, got %d", running)
	}

	sel := m.selected()
	if sel == nil {
		t.Fatal("no selected project")
	}
	rows := m.serviceRows(sel)
	if len(rows) == 0 {
		t.Fatalf("no service rows for %q", sel.Name)
	}

	// Start the selected project: it records the up command and sets running.
	m.store.St.Selected = m.store.St.Projects[0].ID
	p0 := m.store.St.Projects[0]
	p0.Running = false
	p0.Logs = nil
	m.start(p0)
	if !p0.Running {
		t.Fatal("start did not set running")
	}
	found := false
	for _, l := range p0.Logs {
		if strings.Contains(l.Text, "docker compose -p "+p0.Name+" up") {
			found = true
		}
	}
	if !found {
		t.Fatalf("start produced no up log; logs=%v", p0.Logs)
	}
	m.stop(p0)
	if p0.Running {
		t.Fatal("stop did not clear running")
	}
}

// TestComposeManageVariant covers the multi-command variant switch.
func TestComposeManageVariant(t *testing.T) {
	text := "services:\n  redis:\n    image: redis\n    command: redis-server --appendonly no\n    # command: redis-server --requirepass pw\n"
	active, vs := detectVariants(text, "redis")
	if len(vs) != 2 {
		t.Fatalf("want 2 variants, got %d", len(vs))
	}
	if active != 0 {
		t.Fatalf("want active 0, got %d", active)
	}
	out := switchVariant(text, "redis", 1)
	active2, _ := detectVariants(out, "redis")
	if active2 != 1 {
		t.Fatalf("after switch want active 1, got %d\ntext=%s", active2, out)
	}
}

// TestComposeManageRender ensures View draws a usable split layout: the
// sidebar header, project rows, and detail tab bar all render, and clicking a
// project row plus the Services tab actually changes what is shown.
func TestComposeManageRender(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	tester := buildTester(t, m)
	tester.Frame()

	for _, want := range []string{"Compose 管理", "Editor", "Services"} {
		if !tester.HasText(want) && !hasLabel(tester, want) {
			t.Fatalf("missing %q on first frame; texts=%v", want, tester.Texts())
		}
	}

	// Click the hnpm-mysql project row (name text contains 📦 hnpm-mysql).
	clicked := false
	for _, tx := range tester.Texts() {
		if strings.Contains(tx, "📦 hnpm-mysql") {
			if err := tester.Click(tx); err == nil {
				clicked = true
				break
			}
		}
	}
	if !clicked {
		t.Fatalf("could not click a project row; texts=%v", tester.Texts())
	}
	tester.Frame()
	if m.store.St.Selected == "" {
		t.Fatal("clicking project did not select it")
	}

	// Switch to the Services tab and confirm the table header shows.
	if err := tester.Click("Services"); err != nil {
		t.Fatalf("click services tab: %v", err)
	}
	tester.Frame()
	if !tester.HasText("Running Services") {
		t.Fatalf("services tab did not render; texts=%v", tester.Texts())
	}
	if m.tab != "services" {
		t.Fatalf("tab not switched, got %q", m.tab)
	}
}

func hasLabel(t *ui.Tester, s string) bool {
	// Buttons render their label as text as well; Texts covers it. This is a
	// fallback that also accepts a substring match.
	for _, tx := range t.Texts() {
		if strings.Contains(tx, s) {
			return true
		}
	}
	return false
}

// silence unused import when ui is only used via buildTester signature.
var _ = filepath.Base

// TestVTRenderGlue checks the seam between the vendored emulator and our
// painting code: rows become styled spans with the right colors, weights,
// underline and background, and trailing empty cells are cut.
func TestVTRenderGlue(t *testing.T) {
	tv := vt.New(30, 3, 100)
	if _, err := tv.Write([]byte("\x1b[31mred\x1b[0m \x1b[1;4;44mbold-underline")); err != nil {
		t.Fatalf("write: %v", err)
	}
	fgDef := [3]uint8{0xd0, 0xd0, 0xd6}
	bgDef := [3]uint8{0x14, 0x15, 0x1a}
	spans := vtRowSpans(tv.Row(0), 30, 12, fgDef, bgDef)
	if len(spans) == 0 {
		t.Fatal("no spans for a row with text")
	}
	var text strings.Builder
	for _, sp := range spans {
		text.WriteString(sp.Text)
	}
	if got := text.String(); got != "red bold-underline" {
		t.Fatalf("row text = %q", got)
	}
	if want := rgbColor(ansi16[1]); spans[0].Color != want {
		t.Fatalf("red span color = %v, want %v", spans[0].Color, want)
	}
	last := spans[len(spans)-1]
	if last.Weight != 700 || !last.Underline {
		t.Fatalf("last span weight=%d underline=%v", last.Weight, last.Underline)
	}
	if want := rgbColor(ansi16bg[4]); last.Background != want {
		t.Fatalf("last span background = %v, want %v", last.Background, want)
	}
	if cur := tv.Cursor(); !cur.Visible || cur.Y != 0 || cur.X != 18 {
		t.Fatalf("cursor = %+v", cur)
	}
}

// TestPTYTerminal drives the real PTY path end to end: a shell is spawned, a
// command is typed into it, and the vendored emulator must show its coloured
// output. It is skipped in -short mode because it starts a process.
func TestPTYTerminal(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a shell")
	}
	t.Setenv("SHELL", "/bin/sh")
	m := New(Options{DataDir: t.TempDir()})
	p := m.store.St.Projects[0]
	tm := m.ensureTerm(p, 80, 12)
	if tm == nil {
		t.Skip("PTY unavailable")
	}
	defer tm.close()
	tm.write("printf 'VT-\\033[31mred\\033[0m-OK\\n'\r")

	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		tm.mu.Lock()
		_, rows := tm.vt.Size()
		found := false
		for i := 0; i < rows; i++ {
			if strings.Contains(tm.vt.RowText(i), "VT-red-OK") {
				found = true
				break
			}
		}
		tm.mu.Unlock()
		if found {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("terminal never showed the command output")
}

// TestVTSelection covers the selection glue: a drag selects a range, a double
// click a word, and a triple click a whole line, all read back through the
// emulator so soft-wrapped rows join and trailing blanks drop.
func TestVTSelection(t *testing.T) {
	tv := vt.New(20, 3, 100)
	if _, err := tv.Write([]byte("hello world\r\nsecond line")); err != nil {
		t.Fatalf("write: %v", err)
	}
	tm := &term{vt: tv, cols: 20, rows: 3}

	tm.startSelection(vt.Position{Row: 0, Column: 0}, 1)
	if !tm.dragTo(vt.Position{Row: 0, Column: 4}) {
		t.Fatal("drag did not move the selection")
	}
	if got := tm.selectedText(); got != "hello" {
		t.Fatalf("drag selection = %q", got)
	}
	if !tm.endSelection() {
		t.Fatal("selection should survive the release")
	}

	tm.startSelection(vt.Position{Row: 0, Column: 8}, 2)
	if got := tm.selectedText(); got != "world" {
		t.Fatalf("word selection = %q", got)
	}

	tm.startSelection(vt.Position{Row: 1, Column: 3}, 3)
	if got := tm.selectedText(); got != "second line" {
		t.Fatalf("line selection = %q", got)
	}

	tm.startSelection(vt.Position{Row: 0, Column: 6}, 1)
	tm.dragTo(vt.Position{Row: 1, Column: 12})
	if got := tm.selectedText(); got != "world\nsecond line" {
		t.Fatalf("multi-row selection = %q", got)
	}

	tm.clearSelection()
	if tm.selectedText() != "" {
		t.Fatal("cleared selection still returns text")
	}
	if tm.endSelection() {
		t.Fatal("a cleared selection must not report one")
	}
}

// TestTerminalFitsBox checks that the emulator is sized from the box it is
// actually drawn in: the 命令 tab fills what the table leaves, so a size taken
// from elsewhere would push the newest line off the bottom.
func TestTerminalFitsBox(t *testing.T) {
	tm := &term{vt: vt.New(20, 4, 100), cols: 20, rows: 4}
	tester := ui.NewTester(func(c *ui.Context) {
		box := ui.Box(c).Width(600).Height(200)
		box.Draw(func(pt *ui.Painter, r ui.Rect) {
			(&ComposeManage{}).paintTerminal(pt, r, tm, nil,
				ui.RGB(0x14, 0x15, 0x1a), ui.RGB(0xd0, 0xd0, 0xd6),
				ui.RGB(0x80, 0x80, 0x88), ui.RGB(0xe8, 0xe8, 0xec))
		})
	}, 600, 200)
	tester.Frame()
	cols, rows := tm.vt.Size()
	h := float32(200)
	if want := int((h - termPadY*2) / termLineH); rows != want {
		t.Fatalf("rows = %d, want %d", rows, want)
	}
	if cols < 40 {
		t.Fatalf("cols = %d, want the width of the box", cols)
	}
}

// TestLogStreamTakeover checks that a running log follow is interrupted before
// a new command is typed: `docker logs -f` never reads its input, so anything
// typed after it would otherwise be swallowed for as long as it runs.
func TestLogStreamTakeover(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a shell")
	}
	t.Setenv("SHELL", "/bin/sh")
	m := New(Options{DataDir: t.TempDir()})
	p := m.store.St.Projects[0]
	tm := m.ensureTerm(p, 80, 12)
	if tm == nil {
		t.Skip("PTY unavailable")
	}
	defer tm.close()

	onScreen := func(want string) bool {
		tm.mu.Lock()
		defer tm.mu.Unlock()
		_, rows := tm.vt.Size()
		for i := 0; i < rows; i++ {
			if strings.Contains(tm.vt.RowText(i), want) {
				return true
			}
		}
		return false
	}
	waitFor := func(want string, limit time.Duration) bool {
		deadline := time.Now().Add(limit)
		for time.Now().Before(deadline) {
			if onScreen(want) {
				return true
			}
			time.Sleep(40 * time.Millisecond)
		}
		return false
	}

	// A stand-in for `docker logs -f`: it stays in the foreground and never
	// reads stdin, and its command line contains "logs" for the detection.
	tm.run("sh -c 'echo stream; sleep 60' logs")
	deadline := time.Now().Add(5 * time.Second)
	for !tm.busy() {
		if time.Now().After(deadline) {
			t.Fatal("a foreground log-like stream was never detected")
		}
		time.Sleep(40 * time.Millisecond)
	}

	tm.run("echo OUT-$((6*7))")
	if !waitFor("OUT-42", 8*time.Second) {
		t.Fatal("the command typed after the stream never ran")
	}

	// The same for a line the user types: enter must end the stream and then
	// run the line instead of sending it into the stream.
	tm.run("sh -c 'echo stream; sleep 60' logs")
	deadline = time.Now().Add(5 * time.Second)
	for !tm.busy() {
		if time.Now().After(deadline) {
			t.Fatal("second stream not detected")
		}
		time.Sleep(40 * time.Millisecond)
	}
	tm.typeLine("echo TYPED-$((2+3))")
	if !tm.submitLine() {
		t.Fatal("submitLine did not take over the enter")
	}
	if !waitFor("TYPED-5", 8*time.Second) {
		t.Fatal("the typed line never ran after the stream ended")
	}
}

// TestForegroundJobEnded checks the broader rule the button actions follow: any
// job holding the terminal is ended first, not only a log follow. A command
// typed into a running job is swallowed just the same.
func TestForegroundJobEnded(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a shell")
	}
	t.Setenv("SHELL", "/bin/sh")
	m := New(Options{DataDir: t.TempDir()})
	p := m.store.St.Projects[0]
	tm := m.ensureTerm(p, 80, 12)
	if tm == nil {
		t.Skip("PTY unavailable")
	}
	defer tm.close()

	onScreen := func(want string) bool {
		tm.mu.Lock()
		defer tm.mu.Unlock()
		_, rows := tm.vt.Size()
		for i := 0; i < rows; i++ {
			if strings.Contains(tm.vt.RowText(i), want) {
				return true
			}
		}
		return false
	}

	tm.run("sleep 60")
	deadline := time.Now().Add(5 * time.Second)
	for !tm.busy() {
		if time.Now().After(deadline) {
			t.Fatal("a plain foreground job was never detected")
		}
		time.Sleep(40 * time.Millisecond)
	}
	tm.run("echo JOB-$((8*8))")
	deadline = time.Now().Add(8 * time.Second)
	for !onScreen("JOB-64") {
		if time.Now().After(deadline) {
			t.Fatal("the command after a plain foreground job never ran")
		}
		time.Sleep(40 * time.Millisecond)
	}
}

// TestSidebarServices covers the second tree level and the service-name search:
// services stay hidden until a project is expanded, and a query shows only the
// matching projects with their matching services open.
func TestSidebarServices(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	m.tab = "services"
	dir := t.TempDir()
	path := filepath.Join(dir, "docker-compose.yml")
	text := "services:\n  alpha:\n    image: a\n  beta:\n    image: b\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	p := &Project{ID: projectID(path), Path: path, Name: "svc-demo", Text: text}
	m.store.St.Projects = append(m.store.St.Projects, p)

	// Collapsed: the project's services are not drawn (the table shows the
	// selected project, which is another one).
	if _, ok := buildTester(t, m).Find("alpha"); ok {
		t.Fatal("a collapsed project must not show its service rows")
	}

	// Expanded: one row per service, named as the service is.
	m.openProj[p.ID] = true
	tester := buildTester(t, m)
	tester.Frame()
	if _, ok := tester.Find("alpha"); !ok {
		t.Fatal("an expanded project should show its services")
	}

	// Search: only the matching project, opened automatically.
	m.svcSearch = "alpha"
	tester = buildTester(t, m)
	tester.Frame()
	if _, ok := tester.Find("alpha"); !ok {
		t.Fatal("a search should open the matching project")
	}
	if _, ok := tester.Find("📦 kingbase"); ok {
		t.Fatal("a non-matching project should be filtered out")
	}

	// Search with no match: a placeholder instead of an empty tree.
	m.svcSearch = "no-such-service"
	tester = buildTester(t, m)
	tester.Frame()
	if _, ok := tester.Find("没有匹配的服务"); !ok {
		t.Fatal("an empty search should say so")
	}
}

// TestComposeProjectName covers the name Docker Compose accepts: the file's
// top-level name, else the folder's, normalised. Passing the display name
// verbatim gave `-p tinyRDM`, which Docker rejects.
func TestComposeProjectName(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	mk := func(dir, text string) *Project {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return &Project{Path: filepath.Join(dir, "docker-compose.yml"), Text: text}
	}
	base := t.TempDir()
	cases := []struct {
		name string
		dir  string
		text string
		want string
	}{
		{"uppercase folder", filepath.Join(base, "tinyRDM"), "services:\n  tinyrdm:\n    image: x\n", "tinyrdm"},
		{"name field wins", filepath.Join(base, "Whatever"), "name: My_App.v2\nservices:\n  a:\n    image: x\n", "my_app-v2"},
		{"spaces and brackets", filepath.Join(base, "My App (v2)"), "", "my-app-v2"},
		{"nothing usable", filepath.Join(base, "..."), "", "compose"},
	}
	for _, tc := range cases {
		p := mk(tc.dir, tc.text)
		if got := p.ComposeName(); got != tc.want {
			t.Errorf("%s: ComposeName() = %q, want %q", tc.name, got, tc.want)
		}
	}

	// The 重建 command uses that name, not the display name.
	p := mk(filepath.Join(base, "tinyRDM2"), "services:\n  tinyrdm:\n    image: x\n")
	cmd := m.composeUpCommand(p, false)
	if !strings.Contains(cmd, " -p tinyrdm2 up -d") {
		t.Fatalf("rebuild command = %q", cmd)
	}
	if cmd := m.composeUpCommand(p, true); !strings.Contains(cmd, " -p tinyrdm2 up --force-recreate") {
		t.Fatalf("force command = %q", cmd)
	}
}

// TestServiceActionShowsCommand checks that every action in the 操作 column
// brings its command into view: the service's 命令 tab opens and its row is
// selected, even when the panel was closed or another tab was showing.
func TestServiceActionShowsCommand(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	p := m.store.St.Projects[0]
	rows := m.serviceRows(p)
	if len(rows) == 0 {
		t.Skip("no services")
	}
	svc := rows[0].Service

	for _, action := range []string{"stop", "start", "rebuild", "force"} {
		m.tab = "editor"
		m.expandedSvc = ""
		m.svcDetailTab = 0
		m.svcSel = -1
		m.cmdDraft = ""

		m.serviceAction(p, svc, action)

		if m.tab != "services" {
			t.Errorf("%s: tab = %q, want services", action, m.tab)
		}
		if m.expandedSvc != svc {
			t.Errorf("%s: expandedSvc = %q, want %q", action, m.expandedSvc, svc)
		}
		if m.svcDetailTab != 1 {
			t.Errorf("%s: detail tab = %d, want 命令", action, m.svcDetailTab)
		}
		if m.svcSel != 0 {
			t.Errorf("%s: selected row = %d, want 0", action, m.svcSel)
		}
		if !strings.HasPrefix(m.cmdDraft, "docker") && !strings.Contains(m.cmdDraft, "compose") {
			t.Errorf("%s: command = %q", action, m.cmdDraft)
		}
	}
}

// TestServiceActionCommandVisible checks the rendered result: after a stop the
// expanded 命令 tab shows the command that ran, without the user opening it.
func TestServiceActionCommandVisible(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	p := m.store.St.Projects[0]
	rows := m.serviceRows(p)
	if len(rows) == 0 {
		t.Skip("no services")
	}
	m.tab = "editor"
	m.expandedSvc = ""
	m.serviceAction(p, rows[0].Service, "stop")
	tester := buildTester(t, m)
	tester.Frame()
	if _, ok := tester.Find("$ " + m.cmdDraft); !ok {
		t.Fatalf("the command %q is not on screen", m.cmdDraft)
	}
}

// TestShortPathTail checks the sidebar path shortening: the compose file's own
// folder stays whole and whole parents are kept, oldest dropped first.
func TestShortPathTail(t *testing.T) {
	cases := []struct {
		path string
		max  int
		want string
	}{
		{"/Users/a1/Desktop/qy/soft/docker/hndt-mysql", 25, "…/soft/docker/hndt-mysql"},
		{"/Users/a1/Desktop/qy/soft/docker/hotreload-mysql", 25, "…/docker/hotreload-mysql"},
		{"/Users/a1/Desktop/qy/soft/docker/redis16379/", 25, "…/soft/docker/redis16379"},
		{"/tmp/x", 25, "/tmp/x"},
	}
	for _, c := range cases {
		if got := shortPathTail(c.path, c.max); got != c.want {
			t.Errorf("shortPathTail(%q, %d) = %q, want %q", c.path, c.max, got, c.want)
		}
	}
	// Whatever the budget, the folder name is not cut unless it alone is longer
	// than the budget, and then only that name is cut from its left.
	for _, name := range []string{"scraper_nginx", "hndt-mysql", "redis16379"} {
		got := shortPathTail("/Users/a1/Desktop/qy/soft/docker/"+name, 25)
		if !strings.HasSuffix(got, name) {
			t.Errorf("folder name cut: %q", got)
		}
		if n := len([]rune(got)); n > 25 {
			t.Errorf("%q is %d runes, over the budget", got, n)
		}
	}
	long := shortPathTail("/a/verylongsinglesegmentnamethatcannotfit", 20)
	if !strings.HasPrefix(long, "…") || len([]rune(long)) != 20 {
		t.Errorf("a single long segment = %q", long)
	}
}

// TestGroupsDecoupledFromFolders covers the category layer: projects begin in
// their folder's category, a custom category can hold projects from different
// folders, it survives a reload, and deleting it returns them to their folders'.
func TestGroupsDecoupledFromFolders(t *testing.T) {
	root := t.TempDir()
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	m.store.St.Projects = nil
	add := func(sub string) *Project {
		dir := filepath.Join(root, sub)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "docker-compose.yml")
		text := "services:\n  " + sub + ":\n    image: x\n"
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		p := &Project{ID: projectID(path), Path: path, Name: sub, Text: text}
		m.store.St.Projects = append(m.store.St.Projects, p)
		return p
	}
	api := add("api")
	worker := add("worker")

	// Default: each project is in its own folder's category, named after it.
	m.ensureGroups()
	if api.Group == "" || api.Group == worker.Group {
		t.Fatalf("different folders should start in different categories: %q %q", api.Group, worker.Group)
	}
	if g := m.groupByID(api.Group); g == nil || g.Name != "api" {
		t.Fatalf("default category of api = %+v", g)
	}
	if g := m.groupByID(worker.Group); g == nil || g.Name != "worker" {
		t.Fatalf("default category of worker = %+v", g)
	}

	apiDefault, workerDefault := api.Group, worker.Group

	// One custom category holds both, from different folders.
	prod := &Group{ID: newGroupID(), Name: "生产"}
	m.store.St.Groups = append(m.store.St.Groups, prod)
	m.moveProject(api, prod.ID)
	m.moveProject(worker, prod.ID)
	if got := m.groupProjects(prod.ID, ""); len(got) != 2 {
		t.Fatalf("custom category holds %d projects, want 2", len(got))
	}
	// The old folder categories are still there, now empty.
	if len(m.groupProjects(apiDefault, "")) != 0 || len(m.groupProjects(workerDefault, "")) != 0 {
		t.Fatal("the folder categories should be empty after moving both out")
	}

	// It survives a reload.
	m.store.save()
	m2 := New(Options{DataDir: m.opts.DataDir, NoDocker: true})
	if p := m2.store.find(api.ID); p == nil || p.Group != prod.ID {
		t.Fatalf("reloaded project group = %+v", p)
	}
	if g := m2.groupByID(prod.ID); g == nil || g.Name != "生产" {
		t.Fatalf("reloaded category = %+v", g)
	}

	// Deleting it returns the projects to their folders' categories.
	m2.deleteGroup(m2.groupByID(prod.ID))
	if api2 := m2.store.find(api.ID); api2.Group != defaultGroupID(api2.Dir()) {
		t.Fatalf("after delete, api is in %q", api2.Group)
	}
	if g := m2.groupByID(prod.ID); g != nil {
		t.Fatal("the deleted category is still there")
	}
}

// TestSidebarHeaderIcons checks the sidebar header uses icon-only actions, not
// the old text buttons.
func TestSidebarHeaderIcons(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	tester := buildTester(t, m)
	tester.Frame()
	for _, label := range []string{"＋ 添加", "⟳ 刷新"} {
		if _, ok := tester.Find(label); ok {
			t.Errorf("the header still shows a text button %q", label)
		}
	}
}

// TestAddMenuUsesIcons checks the add-project chooser is icon-only: the text
// buttons used to overflow the sidebar.
func TestAddMenuUsesIcons(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	m.addMenu = true
	tester := buildTester(t, m)
	tester.Frame()
	for _, label := range []string{"选择文件…", "选择文件夹…", "新建分类…", "取消"} {
		if _, ok := tester.Find(label); ok {
			t.Errorf("the chooser still shows the text button %q", label)
		}
	}
	if _, ok := tester.Find("添加 docker-compose.yml"); !ok {
		t.Error("the chooser lost its title")
	}
}

// TestTermHasSelection checks the flag Ctrl+C uses to decide between copying
// and interrupting: a collapsed selection is not one.
func TestTermHasSelection(t *testing.T) {
	tv := vt.New(20, 3, 100)
	_, _ = tv.Write([]byte("hello"))
	tm := &term{vt: tv, cols: 20, rows: 3}
	if tm.hasSelection() {
		t.Fatal("nothing selected yet")
	}
	tm.startSelection(vt.Position{Row: 0, Column: 0}, 1)
	if tm.hasSelection() {
		t.Fatal("a collapsed selection is no selection")
	}
	tm.dragTo(vt.Position{Row: 0, Column: 2})
	if !tm.hasSelection() {
		t.Fatal("a dragged range is a selection")
	}
	tm.clearSelection()
	if tm.hasSelection() {
		t.Fatal("cleared selection still reports one")
	}
}

// TestEditorCancelOnlyWhenDirty checks the editor's 取消 appears only while the
// buffer differs from the file, so a clean document shows just 保存.
func TestEditorCancelOnlyWhenDirty(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	p := m.selected()
	if p == nil {
		t.Skip("no project")
	}
	m.tab = "editor"

	// Clean: the buffer matches p.Text.
	tester := buildTester(t, m)
	tester.Frame()
	if _, ok := tester.Find("取消"); ok {
		t.Fatal("取消 should be hidden when nothing was modified")
	}
	if _, ok := tester.Find("保存"); !ok {
		t.Fatal("保存 should still be there")
	}

	// Dirty: make the buffer differ from the text it was loaded from.
	p.Text = p.Text + "\n# edited\n"
	tester = buildTester(t, m)
	tester.Frame()
	if _, ok := tester.Find("取消"); !ok {
		t.Fatal("取消 should show once there are unsaved changes")
	}
}

// TestTermPlatformKeys covers the two conventions copied from motty: Shift with
// the page keys scrolls the view back on the normal screen, and macOS Option
// with an arrow sends the word-movement escapes when Alt is the only modifier.
func TestTermPlatformKeys(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), NoDocker: true})
	tv := vt.New(20, 5, 100)
	for i := 0; i < 30; i++ {
		if _, err := fmt.Fprintf(tv, "line %d\r\n", i); err != nil {
			t.Fatal(err)
		}
	}
	tm := &term{vt: tv, cols: 20, rows: 5}

	if !m.handleTermPlatformKey(tm, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyPageUp, Mods: ui.Shift}) {
		t.Fatal("Shift+PageUp should be taken")
	}
	if tm.vt.ViewOffset() == 0 {
		t.Fatal("Shift+PageUp did not scroll back")
	}
	back := tm.vt.ViewOffset()
	if !m.handleTermPlatformKey(tm, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyPageDown, Mods: ui.Shift}) {
		t.Fatal("Shift+PageDown should be taken")
	}
	if tm.vt.ViewOffset() >= back {
		t.Fatalf("Shift+PageDown did not move toward the live screen: %d -> %d", back, tm.vt.ViewOffset())
	}

	// The alternate screen owns its paging.
	alt := vt.New(20, 5, 100)
	if _, err := alt.Write([]byte("\x1b[?1049h")); err != nil {
		t.Fatal(err)
	}
	altTerm := &term{vt: alt, cols: 20, rows: 5}
	if m.handleTermPlatformKey(altTerm, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyPageUp, Mods: ui.Shift}) {
		t.Fatal("PageUp on the alternate screen must go to the program")
	}

	// Option+← takes only Alt exactly, and only on macOS.
	optLeft := ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyLeft, Mods: ui.Alt}
	got := m.handleTermPlatformKey(tm, optLeft)
	if runtime.GOOS == "darwin" && !got {
		t.Fatal("Option+Left should be taken on macOS")
	}
	if runtime.GOOS != "darwin" && got {
		t.Fatal("Option+Left is a macOS convention")
	}
	if m.handleTermPlatformKey(tm, ui.InputEvent{Kind: ui.InputKeyDown, Key: ui.KeyLeft, Mods: ui.Alt | ui.Shift}) {
		t.Fatal("Shift+Option is select-a-word, not word movement")
	}
}
