package launcher

import (
	"strings"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
)

var (
	backIcon    = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M14.6 5.4 L8 12 L14.6 18.6" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	forwardIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M9.4 5.4 L16 12 L9.4 18.6" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
	reloadIcon  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24"><path d="M19.6 12a7.6 7.6 0 1 1-2.3-5.4" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"/><path d="M18.4 3.2 L18.6 7.4 L14.4 7.6" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"/></svg>`))
)

// pageButton is one of the address bar's page controls: an icon button, its
// icon greyed when the page can't do it, as chatBox's toolbar has it.
func pageButton(c *ui.Context, label string, icon *ui.SVG, enabled bool, clicked func()) {
	t := c.Theme()
	b := ui.Row(c).Width(34).Height(30).Radius(t.Radius + 4).
		AlignItems(ui.Center).Justify(ui.Center)
	b.Label(label)
	b.Tooltip(label)
	switch {
	case !enabled:
	case b.Pressed():
		b.Background(t.SurfaceHover)
	case b.Hovered():
		b.Background(t.Surface)
	}
	if enabled && b.Clicked() && clicked != nil {
		clicked()
	}
	b.Children(func() {
		pic := ui.Icon(c, icon).Size(18, 18)
		if enabled {
			pic.TextColor(t.Text)
		} else {
			pic.TextColor(t.TextMuted)
		}
	})
}

// AppPlugin is one configured app, seen as a plugin: an entry of its own in the
// left rail, whose View runs the program inside toolBox — a web app in a web
// view, a command in an embedded terminal. Adding an app adds a new way to
// launch a program, rather than an item in a list inside a single "Apps" plugin.
type AppPlugin struct {
	manager *Manager
	app     *App
}

// Info is the app's identity as a plugin: its own name and icon.
func (p AppPlugin) Info() plugin.Manifest {
	name := p.app.Name
	if name == "" {
		name = "App"
	}
	return plugin.Manifest{
		ID:          "app-" + p.app.ID,
		Name:        name,
		Version:     p.manager.opts.Version,
		Description: appDescription(p.app),
		Kind:        "builtin",
	}
}

// Dir is the app's own folder, where its icon file lives: the platform draws a
// plugin's icon from the folder its plugin.svg / plugin.png sits in.
func (p AppPlugin) Dir() string { return p.manager.AppDir(p.app.ID) }

// appDescription is a one-line summary for the plugin manager.
func appDescription(a *App) string {
	if a.Kind == "command" {
		line := a.Program
		for _, arg := range a.Args {
			line += " " + arg
		}
		return "命令：" + line
	}
	return "Web 应用：" + a.URL
}

// View runs the app inside toolBox: a web app in its web view, a command in an
// embedded terminal that starts it and shows its output.
func (p AppPlugin) View(c *ui.Context, h *plugin.Host) ui.Element {
	switch p.app.Kind {
	case "command":
		return p.commandView(c)
	default:
		return p.webView(c)
	}
}

// webView shows the app's page, or an opening state.
func (p AppPlugin) webView(c *ui.Context) ui.Element {
	m := p.manager
	v := m.activeView(p.app)
	if v == nil {
		t := c.Theme()
		return ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
			ui.Spinner(c)
			ui.Text(c, "正在打开 "+p.app.Name+"…").TextColor(t.TextMuted)
		})
	}
	col := ui.Column(c).Fill()
	col.Children(func() {
		if p.app.WantsAddressBar() {
			p.addressBar(c, v)
		}
		ui.WebView(c, v).Grow(1)
	})
	return col
}

// tabStrip draws the app's open pages as tabs, each clickable and closable,
// with a + to open a new one. It only appears when there is more than one page.
func (p AppPlugin) tabStrip(c *ui.Context, tabs []tabInfo) {
	m := p.manager
	t := c.Theme()
	// The strip is the gray band the pills sit on, like the chatBox tab bar.
	bar := c.TitleBar()
	ui.Row(c).Height(topRowHeight(c)).Padding(0, bar.Right+6, 0, bar.Left+6).Gap(3).AlignItems(ui.Center).
		Background(t.Surface).Border(0, t.Border).Children(func() {
		ui.ScrollHorizontal(c).Grow(1).Children(func() {
			ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
				for i, info := range tabs {
					p.tabItem(c, t, i, info)
				}
				// + : a new blank page in the app.
				add := ui.Row(c).Size(26, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
				add.Label("新标签页")
				add.Tooltip("新标签页")
				if add.Hovered() {
					add.Background(launcherHover(t))
				}
				if add.Clicked() {
					m.newBlankTab(p.app)
				}
				add.Children(func() {
					ui.Text(c, "＋").FontSize(15).TextColor(t.TextMuted)
				})
			})
		})
	})
}

// tabItem draws one tab as a pill, like a chatBox chat tab: an icon chip, the
// page's short name, and a close × (shown on the active or hovered tab). The
// active one lifts off the gray strip as a white pill with a soft shadow.
func (p AppPlugin) tabItem(c *ui.Context, t *ui.Theme, i int, info tabInfo) {
	m := p.manager
	tab := ui.Row(c).Key("tab:" + p.app.ID + ":" + itoa(i)).Height(26).Radius(7).
		Padding(3, 7).Gap(6).AlignItems(ui.Center)
	switch {
	case info.active:
		tab.Background(launcherChip(t))
		tab.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.10))
	case tab.Hovered():
		tab.Background(launcherHover(t))
	}
	tab.Tooltip(info.title)
	if tab.Clicked() {
		m.switchTab(p.app.ID, i)
	}
	tab.Children(func() {
		// A small coloured circle with the site's first letter, as the chat
		// tabs show each chat's icon.
		label := tabLabel(info.title)
		letter := "?"
		if label != "" {
			letter = strings.ToUpper(string([]rune(label)[0]))
		}
		ui.Row(c).Size(16, 16).Radius(8).AlignItems(ui.Center).Justify(ui.Center).
			Background(tabColor(label)).Children(func() {
			ui.Text(c, letter).FontSize(10).Bold().TextColor(ui.RGB(0xFF, 0xFF, 0xFF))
		})
		name := ui.Text(c, shorten(label, 16)).FontSize(12).TextColor(t.Text)
		if info.active {
			name.Bold()
		}
		{
			close := ui.Row(c).Size(17, 17).Radius(4).AlignItems(ui.Center).Justify(ui.Center)
			close.Label("关闭标签页")
			close.Tooltip("关闭标签页")
			if close.Hovered() {
				close.Background(t.SurfacePressed)
			}
			if close.Clicked() {
				m.closeTab(p.app.ID, i)
			}
			close.Children(func() {
				ui.Text(c, "×").FontSize(13).TextColor(t.TextMuted)
			})
		}
	})
}

// launcherChip is the pill of a chosen tab: white on the light theme's gray,
// a lighter surface on the dark.
func launcherChip(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.SurfaceHover
	}
	return t.Background
}

// launcherHover is the wash under a hovered tab.
func launcherHover(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(0xFF, 0xFF, 0xFF, 0.08)
	}
	return ui.RGBA(0xFF, 0xFF, 0xFF, 0.65)
}

// tabLabel turns a page URL into a short name: the host, or the file's base,
// or the raw string.
func tabLabel(u string) string {
	s := u
	for _, pre := range []string{"https://", "http://", "file://"} {
		if strings.HasPrefix(s, pre) {
			s = strings.TrimPrefix(s, pre)
			break
		}
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if s == "" {
		return u
	}
	return s
}

// tabColor picks a stable colour for a tab's circle from its label.
func tabColor(seed string) ui.Color {
	palette := []ui.Color{
		ui.RGB(0x5b, 0x8d, 0xef), ui.RGB(0x8a, 0x63, 0xe8), ui.RGB(0xd9, 0x6b, 0x9a),
		ui.RGB(0xe0, 0x8a, 0x3e), ui.RGB(0x2f, 0xa8, 0x7a), ui.RGB(0x35, 0x9c, 0xc4),
	}
	var h uint32 = 2166136261
	for _, r := range seed {
		h ^= uint32(r)
		h *= 16777619
	}
	return palette[h%uint32(len(palette))]
}

// shorten trims a label to n runes with an ellipsis.
func shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// commandView draws the command app's terminal: a toolbar with its state and
// Stop / Restart over its output. Picking the plugin starts it once.
func (p AppPlugin) commandView(c *ui.Context) ui.Element {
	m := p.manager
	t := c.Theme()
	// Start on first view if not running and not yet tried.
	m.ensureRunning(p.app)
	out := m.outputOf(p.app.ID)
	running := m.running(p.app.ID)

	col := ui.Column(c).Fill()
	col.Children(func() {
		ui.Row(c).Height(40).Padding(4, 10).Gap(8).AlignItems(ui.Center).
			Background(t.Surface).Border(0, t.Border).Children(func() {
			ui.Text(c, p.app.Name).FontSize(13).Bold()
			state := "已停止"
			if running {
				state = "运行中"
			}
			ui.Text(c, state).FontSize(11).TextColor(t.TextMuted)
			ui.Row(c).Grow(1)
			if running {
				if ui.Button(c, "停止").Clicked() {
					m.stop(p.app.ID)
				}
			}
			if ui.Button(c, "重启").Clicked() {
				m.restart(p.app)
			}
		})
		pane := ui.Scroll(c).Grow(1).Padding(10, 12).Background(ui.RGB(0x1e, 0x1e, 0x20))
		pane.Children(func() {
			if out == "" {
				ui.Text(c, "（还没有输出）").FontSize(12).TextColor(ui.RGB(0x9a, 0x9a, 0xa0))
				return
			}
			ui.Text(c, out).FontSize(12).Font("monospace").TextColor(ui.RGB(0xdd, 0xdd, 0xe2))
		})
	})
	return col
}

// Dispose stops the app when its plugin goes.
func (p AppPlugin) Dispose() {
	if p.app.Kind == "command" {
		p.manager.stop(p.app.ID)
	}
}

// addrText remembers what each web app's address field holds; addrFocused
// whether it has the focus, so the page's own address does not overwrite typing.
var (
	addrText    = map[string]string{}
	addrFocused = map[string]bool{}
)

// addressBar draws back / forward / reload and an editable address for the web
// app, using the given page.
func (p AppPlugin) addressBar(c *ui.Context, v *mygo.WebView) {
	t := c.Theme()
	pg := v.Page()
	id := p.app.ID
	// The address shown is the page's own; while the field is focused, typing
	// is not overwritten by navigation.
	cur, ok := addrText[id]
	if cur == "" && !addrFocused[id] {
		cur = pg.URL()
	}
	_ = ok
	ui.Row(c).Height(40).Padding(4, 10).Gap(4).AlignItems(ui.Center).
		Background(t.Background).Border(0, t.Border).Children(func() {
		pageButton(c, "后退", backIcon, pg.CanGoBack(), pg.GoBack)
		pageButton(c, "前进", forwardIcon, pg.CanGoForward(), pg.GoForward)
		pageButton(c, "重新载入", reloadIcon, true, pg.Reload)
		// The address: a bordered field with no fill; focus turns it accent,
		// Enter goes there (like a browser).
		field := ui.TextInputBase(c, &cur).Grow(1).MinWidth(0).Height(28).
			Radius(t.Radius+2).Border(1, t.Border).Padding(2, 10)
		field.Label("地址")
		field.Tooltip("输入网址后回车前往")
		switch {
		case field.Focused():
			field.Background(t.Background)
			field.Border(2, t.Accent)
		case field.Hovered():
			field.Background(t.Surface)
		default:
			field.Background(t.Background)
		}
		if field.Submitted() {
			if u := strings.TrimSpace(cur); u != "" {
				_ = pg.LoadURL(u)
			}
		}
		addrText[id] = cur
		addrFocused[id] = field.Focused()
	})
}

// topRowHeight is the window top row's height, matched to the platform's empty
// band (max(titleBar, 30)) so the rail never shifts when switching plugins.
func topRowHeight(c *ui.Context) float32 {
	h := c.TitleBar().Height
	if h < 30 {
		h = 30
	}
	return h
}

// TabBar draws the web app's top row — its tabs (when there is more than one
// page) and, if the app asks for it, the address bar — as the window's top row,
// like the chatBox chat tabs. The platform calls it for the active plugin.
// A command app, or a web app still opening, draws an empty band of the same
// height so the rail never jumps.
func (p AppPlugin) TabBar(c *ui.Context) {
	t := c.Theme()
	if p.app.Kind != "web" {
		p.emptyBand(c, t)
		return
	}
	// The window's top row is the tabs only, like the chatBox chat tabs. The
	// address bar belongs to the plugin's own content area (webView), below.
	tabs := p.manager.tabsOf(p.app.ID)
	if len(tabs) > 1 {
		p.tabStrip(c, tabs)
	} else {
		p.stripPlaceholder(c, t)
	}
}

// stripPlaceholder reserves the tab strip's height for a single page, so the
// layout does not jump when a second tab appears.
func (p AppPlugin) stripPlaceholder(c *ui.Context, t *ui.Theme) {
	bar := c.TitleBar()
	ui.Row(c).Height(topRowHeight(c)).Padding(0, bar.Right+6, 0, bar.Left+6).
		Background(t.Surface).Border(0, t.Border)
}

// emptyBand is a blank top row for a command app or a web app not yet open.
func (p AppPlugin) emptyBand(c *ui.Context, t *ui.Theme) {
	bar := c.TitleBar()
	ui.Row(c).Height(topRowHeight(c)).Padding(0, bar.Right+6, 0, bar.Left+6).
		Background(t.Surface).Border(0, t.Border).DragWindow()
}
