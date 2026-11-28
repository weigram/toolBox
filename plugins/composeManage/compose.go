package composeManage

import (
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui/editor"

	"toolbox/plugin"
)

// ComposeManage is the built-in Docker Compose launcher plugin: a sidebar of
// compose projects, and a detail area with Logs / Editor / Services tabs. It
// draws native toolBox UI (not the data-driven Page model), so the layout
// matches compose-launcher: a tree at the left, a tab bar and a table at the
// right.
type ComposeManage struct {
	opts               Options
	store              *store
	tab                string                    // current tab: logs | editor | services
	h                  *plugin.Host              // host of the last View, for settings/storage
	realDocker         *bool                     // cached docker probe
	svcSel             int                       // selected row in the services table, -1 none
	editors            map[string]*editor.State  // code editor state per project id
	addMenu            bool                      // the add-project chooser is open
	expandedSvc        string                    // service name whose detail is expanded
	svcDetailTab       int                       // 0 = 配置, 1 = 日志 (expanded service panel)
	renamingDir        string                    // folder/project whose name is being edited
	renameDraft        string                    // draft text of that name
	cmdDraft           string                    // editable command in the 命令 tab
	creatingGroup      bool                      // the sidebar's new-category editor is open
	newGroupDraft      string                    // text of the category being made
	pendingMoveProject string                    // project it will receive, when moving one in
	svcSearch          string                    // sidebar search, by service name
	lastSvcSearch      string                    // last search the tree was drawn for
	openProj           map[string]bool           // sidebar projects showing their services
	shells             map[string]*shellProc     // interactive shell per project id (fallback)
	terms              map[string]*term          // PTY terminal per project id
	termSink           map[string]*termSinkState // key-sink text per project id
	cmdMu              sync.Mutex                // guards CmdLog appends from shell pumps
	lastInvalidate     time.Time                 // redraw throttle for shell output
}

// Options are what the platform lends the plugin.
type Options struct {
	Win        *mygo.Window
	DataDir    string
	Version    string
	Toast      func(string)
	Invalidate func()
	// NoDocker forces simulated docker (tests, or a machine without docker).
	NoDocker bool
}

// New builds the plugin over its data directory.
func New(opts Options) *ComposeManage {
	if opts.DataDir == "" {
		opts.DataDir = "."
	}
	_ = os.MkdirAll(opts.DataDir, 0o755)
	s := loadStore(opts.DataDir)
	m := &ComposeManage{opts: opts, store: s, tab: s.St.Tab, svcSel: -1, editors: map[string]*editor.State{}, shells: map[string]*shellProc{}, terms: map[string]*term{}, termSink: map[string]*termSinkState{}, openProj: map[string]bool{}}
	// Reflect real container state in the background so startup never blocks
	// on `docker ps`.
	if !opts.NoDocker {
		go m.refreshAllLive()
	}
	return m
}

func (m *ComposeManage) Info() plugin.Manifest {
	return plugin.Manifest{
		ID:          "composeManage",
		Name:        "Compose 管理",
		Version:     m.opts.Version,
		Description: "在一个工作区里运行与管理多个 Docker Compose 项目：侧栏目录树、Logs / Editor / Services 三个标签、启停、日志、端口冲突检测。",
		Icon:        "compose",
		Kind:        "builtin",
	}
}

// SetWin hands the plugin the window its dialogs attach to, once the platform
// has made it (the plugin is built before the window exists).
func (m *ComposeManage) SetWin(w *mygo.Window) { m.opts.Win = w }

func (m *ComposeManage) Dispose() {
	for _, sp := range m.shells {
		if sp != nil && sp.cmd != nil && sp.cmd.Process != nil {
			_ = sp.cmd.Process.Kill()
		}
	}
	for _, t := range m.terms {
		if t != nil {
			t.close()
		}
	}
}

func (m *ComposeManage) Dir() string { return "plugins/composeManage" }

func (m *ComposeManage) invalidate() {
	if m.opts.Invalidate != nil {
		m.opts.Invalidate()
	}
	if m.opts.Win != nil {
		m.opts.Win.Invalidate()
	}
}

func (m *ComposeManage) toast(s string) {
	if m.opts.Toast != nil {
		m.opts.Toast(s)
	}
}

// selected returns the current project, or nil.
func (m *ComposeManage) selected() *Project {
	if p := m.store.find(m.store.St.Selected); p != nil {
		return p
	}
	if len(m.store.St.Projects) > 0 {
		p := m.store.St.Projects[0]
		m.store.St.Selected = p.ID
		return p
	}
	return nil
}

func (m *ComposeManage) selectProject(id string) {
	if p := m.store.find(id); p != nil {
		m.store.St.Selected = id
		m.store.save()
	}
}

// stamp is HH:mm:ss.SSS for a log line.
func stamp() string { return time.Now().Format("15:04:05.000") }

// ---- docker ----

func (m *ComposeManage) dockerBin() string {
	if b := strings.TrimSpace(m.setting("dockerPath", "")); b != "" {
		return b
	}
	for _, c := range []string{"/usr/local/bin/docker", "/opt/homebrew/bin/docker"} {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "docker"
}

func (m *ComposeManage) setting(key, def string) string {
	if m.h != nil && m.h.Settings != nil {
		if v := strings.TrimSpace(m.h.Settings[key]); v != "" {
			return v
		}
	}
	return def
}

// useRealDocker probes docker once.
func (m *ComposeManage) useRealDocker() bool {
	if m.opts.NoDocker {
		return false
	}
	if m.realDocker != nil {
		return *m.realDocker
	}
	bin := m.dockerBin()
	cmd := exec.Command(bin, "--version")
	cmd.Env = os.Environ()
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		f := false
		m.realDocker = &f
		return false
	}
	go func() { done <- cmd.Wait() }()
	ok := false
	select {
	case err := <-done:
		ok = err == nil
	case <-time.After(5 * time.Second):
		_ = cmd.Process.Kill()
		ok = false
	}
	m.realDocker = &ok
	return ok
}

// composeBin answers the legacy `docker-compose` binary, falling back to
// `docker compose` semantics is not possible with one exec, so prefer the
// standalone binary; the configured dockerPath (a `docker` binary) is not it.
func (m *ComposeManage) composeBin() string {
	for _, c := range []string{"/usr/local/bin/docker-compose", "/opt/homebrew/bin/docker-compose"} {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "docker-compose"
}

// runCmd runs an external command in dir (when non-empty) and collects output.
func (m *ComposeManage) runCmd(bin, dir string, args ...string) (stdout, stderr string, ok bool) {
	cmd := exec.Command(bin, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = os.Environ()
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return "", err.Error(), false
	}
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
		return out.String(), errb.String(), true
	case <-time.After(180 * time.Second):
		_ = cmd.Process.Kill()
		return out.String(), "timeout", false
	}
}

func (m *ComposeManage) runCompose(p *Project, args ...string) (stdout, stderr string, ok bool) {
	full := append([]string{"compose", "-f", p.Path}, args...)
	cmd := exec.Command(m.dockerBin(), full...)
	cmd.Dir = p.Dir()
	cmd.Env = os.Environ()
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	done := make(chan error, 1)
	if err := cmd.Start(); err != nil {
		return "", err.Error(), false
	}
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
		return out.String(), errb.String(), true
	case <-time.After(120 * time.Second):
		_ = cmd.Process.Kill()
		return out.String(), "timeout", false
	}
}

func (m *ComposeManage) appendLog(p *Project, text string, isErr bool) {
	p.Logs = append(p.Logs, LogLine{At: stamp(), Text: text, Error: isErr})
	if len(p.Logs) > 100000 {
		p.Logs = p.Logs[len(p.Logs)-100000:]
	}
}

func (m *ComposeManage) start(p *Project) {
	m.appendLog(p, "$ docker compose -p "+p.ComposeName()+" up -d", false)
	if m.useRealDocker() {
		out, errs, _ := m.runCompose(p, "up", "-d")
		for _, l := range strings.Split(out, "\n") {
			if trim(l) != "" {
				m.appendLog(p, l, false)
			}
		}
		for _, l := range strings.Split(errs, "\n") {
			if trim(l) != "" {
				m.appendLog(p, l, true)
			}
		}
	} else {
		for _, s := range p.Services {
			m.appendLog(p, "✔ Container "+s+"  Started", false)
		}
	}
	p.Running = true
	p.LiveSvcs = append([]string{}, p.Services...)
	m.store.save()
}

func (m *ComposeManage) stop(p *Project) {
	m.appendLog(p, "$ docker compose -p "+p.ComposeName()+" down", false)
	if m.useRealDocker() {
		out, errs, _ := m.runCompose(p, "down")
		for _, l := range strings.Split(out, "\n") {
			if trim(l) != "" {
				m.appendLog(p, l, false)
			}
		}
		for _, l := range strings.Split(errs, "\n") {
			if trim(l) != "" {
				m.appendLog(p, l, true)
			}
		}
	} else {
		m.appendLog(p, "✔ Removed containers for "+p.DisplayName(), false)
	}
	p.Running = false
	p.LiveSvcs = nil
	m.store.save()
}

func (m *ComposeManage) saveProjectText(p *Project) bool {
	if err := os.WriteFile(p.Path, []byte(p.Text), 0o600); err != nil {
		return false
	}
	return true
}
