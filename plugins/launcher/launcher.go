package launcher

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"
)

// Manager holds the launcher's apps and the runtime behind them: the web views
// a web app shows in and the processes a command app runs. Each app is a
// plugin of its own (AppPlugin), so it has an entry in the left rail like any
// other plugin, and picking it runs the program inside toolBox — no separate
// window.
type Manager struct {
	opts  Options
	store *Store

	mu sync.Mutex
	// tabs are a web app's open pages, by app id; active is which one shows.
	// The first is the app's own URL; a target=_blank/window.open adds another,
	// so pages that "open a new tab" open inside toolBox.
	tabs   map[string][]*webTab
	active map[string]int
	// pending marks a view being made between frames, so a frame that finds
	// none does not ask for another.
	pending map[string]bool
	procs   map[string]*proc   // command apps running, by app id
	output  map[string]*buffer // last output per command app
	started map[string]bool    // command apps auto-started once already
}

// webTab is one open page of a web app: its view, and the URL and title the
// tab strip shows.
type webTab struct {
	url   string
	title string
	view  *mygo.WebView
}

// Options are what the platform lends the launcher.
type Options struct {
	Win        *mygo.Window
	DataDir    string
	Version    string
	Toast      func(string)
	Invalidate func()
	// Register, Unregister and RemoveOnClose are how the manager adds and takes
	// away the per-app plugins as the user adds and removes apps.
	Register   func(AppPlugin)
	Unregister func(id string)
	// AppDir is where an app's own files live: its plugin folder, which holds
	// the icon file when it has one. Empty falls back to a sibling of DataDir.
	AppDir func(id string) string
}

// New builds the manager over its data directory.
func New(opts Options) *Manager {
	store, err := loadStore(opts.DataDir)
	if err != nil {
		store = &Store{}
	}
	return &Manager{
		opts:     opts,
		store:    store,
		tabs:     map[string][]*webTab{},
		active:   map[string]int{},
		pending:  map[string]bool{},
		procs:    map[string]*proc{},
		output:   map[string]*buffer{},
		started:  map[string]bool{},
	}
}

// AppPlugins builds one plugin per app, for the platform to register.
func (m *Manager) AppPlugins() []AppPlugin {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]AppPlugin, 0, len(m.store.Apps))
	for _, a := range m.store.Apps {
		out = append(out, AppPlugin{manager: m, app: a})
	}
	return out
}

// Find returns the app of id, nil for none.
func (m *Manager) Find(id string) *App { return m.store.Find(id) }

// AppDir is the folder of an app's own files: its plugin folder, whose
// plugin.svg / plugin.png is the icon the rail draws for it.
func (m *Manager) AppDir(id string) string {
	if m.opts.AppDir != nil {
		return m.opts.AppDir(id)
	}
	return filepath.Join(filepath.Dir(m.opts.DataDir), "app-"+id)
}

// SetIcon copies an image into the app's folder as its icon, replacing whatever
// icon it had. The file keeps the platform's names (plugin.svg, plugin.png, …)
// so the rail picks it up without any code naming it.
func (m *Manager) SetIcon(id, src string) error {
	ext := strings.ToLower(filepath.Ext(src))
	switch ext {
	case ".svg", ".png", ".jpeg", ".jpg", ".webp", ".gif", ".ico":
	default:
		return errors.New("图标要用 SVG、PNG、JPEG、WebP、GIF 或 ICO")
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	dir := m.AppDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// One icon per app: the loader takes the first name in its order, so an
	// older file of another format would keep winning.
	for _, name := range []string{
		"plugin.svg", "plugin.png", "plugin.jpeg", "plugin.jpg",
		"plugin.webp", "plugin.gif", "plugin.ico",
	} {
		_ = os.Remove(filepath.Join(dir, name))
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin"+ext), data, 0o644); err != nil {
		return err
	}
	m.invalidate()
	return nil
}

// UpdateApp saves an app that is already known. Its plugin holds the app
// itself, so a new name or address shows without registering it again.
func (m *Manager) UpdateApp(*App) error {
	m.mu.Lock()
	err := m.store.Save()
	m.mu.Unlock()
	m.invalidate()
	return err
}

// SetWin lends the manager the window once it exists. The platform builds the
// launcher before the window is made, so Options.Win is nil at first: without
// this the web view could never be created and an app would show its opening
// state for ever.
func (m *Manager) SetWin(w *mygo.Window) {
	m.mu.Lock()
	m.opts.Win = w
	m.mu.Unlock()
}

// Apps returns the manager's entries.
func (m *Manager) Apps() []*App { return m.store.Apps }

// AddApp files a new app, saves it, and registers its plugin.
func (m *Manager) AddApp(a *App) error {
	m.mu.Lock()
	m.store.Add(a)
	err := m.store.Save()
	m.mu.Unlock()
	if err == nil && m.opts.Register != nil {
		m.opts.Register(AppPlugin{manager: m, app: a})
	}
	m.invalidate()
	return err
}

// RemoveApp stops an app, forgets it, and takes its plugin out of the rail.
func (m *Manager) RemoveApp(id string) {
	m.mu.Lock()
	m.stopLocked(id)
	for _, tb := range m.tabs[id] {
		if tb.view != nil && !tb.view.IsDestroyed() {
			tb.view.Destroy()
		}
	}
	delete(m.tabs, id)
	delete(m.active, id)
	m.store.Remove(id)
	_ = m.store.Save()
	m.mu.Unlock()
	if m.opts.Unregister != nil {
		m.opts.Unregister("app-" + id)
	}
	m.invalidate()
}

// invalidate asks the window for a redraw.
func (m *Manager) invalidate() {
	if m.opts.Invalidate != nil {
		m.opts.Invalidate()
	}
	if m.opts.Win != nil {
		m.opts.Win.Invalidate()
	}
}

// toastMsg shows a message over the window.
func (m *Manager) toastMsg(msg string) {
	if m.opts.Toast != nil {
		m.opts.Toast(msg)
	}
}

// disposeAll stops every command and drops the web views (used at shutdown).
func (m *Manager) Dispose() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id := range m.procs {
		m.stopLocked(id)
	}
	for id, tbs := range m.tabs {
		for _, tb := range tbs {
			if tb.view != nil && !tb.view.IsDestroyed() {
				tb.view.Destroy()
			}
		}
		delete(m.tabs, id)
		delete(m.active, id)
	}
}

// --- web apps ------------------------------------------------------------

// activeView returns a web app's active tab view if it is already there, and
// otherwise asks for the first tab between frames: a web view must not be made
// while the window builds one (mygo builds the frame first and attaches views
// after it).
func (m *Manager) activeView(a *App) *mygo.WebView {
	m.mu.Lock()
	tbs := m.tabs[a.ID]
	idx := m.active[a.ID]
	pending := m.pending[a.ID]
	m.mu.Unlock()
	if len(tbs) > 0 {
		if idx < 0 || idx >= len(tbs) {
			idx = 0
		}
		if v := tbs[idx].view; v != nil && !v.IsDestroyed() {
			return v
		}
	}
	if m.opts.Win == nil || pending {
		return nil
	}
	m.mu.Lock()
	m.pending[a.ID] = true
	m.mu.Unlock()
	win := m.opts.Win
	win.Update(func() { m.makeFirstTab(a) })
	win.Invalidate()
	return nil
}

// makeFirstTab creates a web app's first tab (its own URL) between frames.
func (m *Manager) makeFirstTab(a *App) {
	m.mu.Lock()
	delete(m.pending, a.ID)
	_, exists := m.tabs[a.ID]
	m.mu.Unlock()
	if exists {
		return
	}
	m.mu.Lock()
	m.tabs[a.ID] = nil
	m.active[a.ID] = 0
	m.mu.Unlock()
	m.newTab(a, normalizeURL(a.URL))
}

// newTab opens url as a new page of the app and makes it the active one. It
// must run between frames (a web view is not made while the window builds).
func (m *Manager) newTab(a *App, url string) {
	if m.opts.Win == nil {
		return
	}
	win := m.opts.Win
	win.Update(func() { m.makeTab(a, url) })
	win.Invalidate()
}

// makeTab creates one tab of the app for url, appends it, and shows it.
func (m *Manager) makeTab(a *App, url string) {
	v, err := m.opts.Win.NewWebView(mygo.WebViewOptions{
		URL:             url,
		Page:            mygo.PageOptions{DevTools: mygo.DevToolsEnabled},
		BackgroundColor: "light-dark(#ffffff, #1e1e1e)",
	})
	if err != nil {
		m.toastMsg("打开 " + url + " 失败：" + err.Error())
		m.invalidate()
		return
	}
	tb := &webTab{url: url, title: url, view: v}
	// A link that would open a new window/tab opens as a new tab here instead
	// of the external browser.
	v.Page().SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		if req.URL != "" {
			m.newTab(a, req.URL)
		}
		return nil
	})
	v.Page().OnDidFinishLoad(func() {
		// mygo exposes no page title; the tab shows the page's URL.
		if u := v.Page().URL(); u != "" {
			m.setTabTitle(a.ID, tb, u)
		}
		m.invalidate()
	})
	v.Page().OnDidFailLoad(func(e *mygo.LoadError) {
		if e != nil && e.Description != "" {
			m.toastMsg("加载 " + url + " 失败：" + e.Description)
		}
		m.invalidate()
	})
	m.mu.Lock()
	m.tabs[a.ID] = append(m.tabs[a.ID], tb)
	m.active[a.ID] = len(m.tabs[a.ID]) - 1
	m.mu.Unlock()
	m.invalidate()
}

// setTabTitle records a tab's page title for the tab strip.
func (m *Manager) setTabTitle(appID string, tb *webTab, title string) {
	m.mu.Lock()
	tb.title = title
	m.mu.Unlock()
}

// tabInfo is what the tab strip draws: each tab's title and whether it shows.
type tabInfo struct {
	title  string
	active bool
}

// tabsOf returns an app's tabs for the tab strip.
func (m *Manager) tabsOf(appID string) []tabInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]tabInfo, len(m.tabs[appID]))
	for i, tb := range m.tabs[appID] {
		title := tb.title
		if title == "" {
			title = tb.url
		}
		out[i] = tabInfo{title: title, active: i == m.active[appID]}
	}
	return out
}

// switchTab makes tab i of the app the active one.
func (m *Manager) switchTab(appID string, i int) {
	m.mu.Lock()
	n := len(m.tabs[appID])
	if i >= 0 && i < n {
		m.active[appID] = i
	}
	m.mu.Unlock()
	m.invalidate()
}

// closeTab closes tab i of the app; the last tab cannot be closed.
func (m *Manager) closeTab(appID string, i int) {
	m.mu.Lock()
	tbs := m.tabs[appID]
	if i < 0 || i >= len(tbs) || len(tbs) <= 1 {
		m.mu.Unlock()
		return
	}
	tb := tbs[i]
	if tb.view != nil && !tb.view.IsDestroyed() {
		tb.view.Destroy()
	}
	m.tabs[appID] = append(tbs[:i], tbs[i+1:]...)
	if m.active[appID] >= len(m.tabs[appID]) {
		m.active[appID] = len(m.tabs[appID]) - 1
	}
	if m.active[appID] > i {
		m.active[appID]--
	}
	m.mu.Unlock()
	m.invalidate()
}

// newWebTab opens a fresh page for the app (the "+" on the tab strip): a blank
// tab the user can navigate, or an about:blank.
func (m *Manager) newBlankTab(a *App) { m.newTab(a, "about:blank") }

// normalizeURL turns a bare path into a file URL and leaves http(s) alone.
func normalizeURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return "about:blank"
	}
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") ||
		strings.HasPrefix(u, "file://") || strings.HasPrefix(u, "about:") {
		return u
	}
	if p, err := filepath.Abs(u); err == nil {
		return "file://" + p
	}
	return u
}

// initial returns the first letter of a name, upper-cased.
func initial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		if r >= 'a' && r <= 'z' {
			return string(r - 'a' + 'A')
		}
		return string(r)
	}
	return "?"
}

// --- command processes ---------------------------------------------------

// proc is a running command app.
type proc struct {
	cmd *exec.Cmd
	out *buffer
}

// buffer keeps the tail of a command's output, thread-safe.
type buffer struct {
	mu   sync.Mutex
	data []byte
}

const maxOutput = 256 << 10

func (b *buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.data = append(b.data, p...)
	if len(b.data) > maxOutput {
		b.data = append(b.data[:0], b.data[len(b.data)-maxOutput:]...)
	}
	b.mu.Unlock()
	return len(p), nil
}

func (b *buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.data)
}

// ensureRunning starts a command app the first time its plugin is shown. It
// does not retry every frame: a program that failed to start stays stopped
// until the user presses Restart, so the terminal does not fill with the same
// error on each redraw.
func (m *Manager) ensureRunning(a *App) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started[a.ID] {
		return
	}
	m.started[a.ID] = true
	if _, ok := m.procs[a.ID]; ok {
		return
	}
	m.startLocked(a)
}

// startLocked starts a command app as an embedded child process: its output
// goes to the terminal pane, not to a window of its own. The caller holds m.mu.
func (m *Manager) startLocked(a *App) {
	program := strings.TrimSpace(a.Program)
	if program == "" {
		return
	}
	cmd := exec.Command(program, a.Args...)
	if a.Dir != "" {
		cmd.Dir = a.Dir
	}
	buf := &buffer{}
	if old, ok := m.output[a.ID]; ok {
		buf.data = []byte(old.String() + "\n") // keep history across restarts
	}
	cmd.Stdout = buf
	cmd.Stderr = buf
	if err := cmd.Start(); err != nil {
		buf.Write([]byte("启动失败：" + err.Error()))
		m.output[a.ID] = buf
		return
	}
	m.output[a.ID] = buf
	p := &proc{cmd: cmd, out: buf}
	m.procs[a.ID] = p
	go func() {
		_ = cmd.Wait()
		buf.Write([]byte("\n[进程已退出]\n"))
		m.mu.Lock()
		if m.procs[a.ID] == p {
			delete(m.procs, a.ID)
		}
		m.mu.Unlock()
		m.invalidate()
	}()
	m.invalidate()
}

// stopLocked stops a command app. The caller holds m.mu.
func (m *Manager) stopLocked(id string) {
	p := m.procs[id]
	if p == nil {
		return
	}
	if p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	delete(m.procs, id)
}

// stop stops a command app.
func (m *Manager) stop(id string) {
	m.mu.Lock()
	m.stopLocked(id)
	m.mu.Unlock()
	m.invalidate()
}

// restart kills a command app and starts it again.
func (m *Manager) restart(a *App) {
	m.mu.Lock()
	m.stopLocked(a.ID)
	m.started[a.ID] = true
	m.startLocked(a)
	m.mu.Unlock()
	m.invalidate()
}

// running reports whether a command app is running.
func (m *Manager) running(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.procs[id]
	return ok
}

// outputOf returns a command app's captured output.
func (m *Manager) outputOf(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b := m.output[id]; b != nil {
		return b.String()
	}
	return ""
}

// itoa formats a small nonnegative int, for tab keys/labels.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

// SeedTabsForTest sets an app's tabs (nil views) for a layout test.
func SeedTabsForTest(m *Manager, appID string, urls []string) {
	m.mu.Lock()
	m.tabs[appID] = nil
	for _, u := range urls {
		m.tabs[appID] = append(m.tabs[appID], &webTab{url: u, title: u})
	}
	m.active[appID] = 0
	m.mu.Unlock()
}
