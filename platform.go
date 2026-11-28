package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
	"toolbox/plugins/chatBox"
	"toolbox/plugins/launcher"
)

// This file is the Platform shell (see docs/PLATFORM.md). It adds a left
// rail of plugin entries and shows the active plugin's own view in the
// content area, so that what the app is made of (the chat aggregator today)
// becomes a plugin among others.
//
// The old, single-purpose window is kept and used when the environment
// variable CHATBOX_PLATFORM is "0": that is the rollback switch while the
// migration lands, so a broken plugin cannot keep anyone out of their chats.

// platformOn reports whether the window is the plugin platform (the default)
// rather than the old single chat window (CHATBOX_PLATFORM=0).
func platformOn() bool {
	return strings.TrimSpace(os.Getenv("CHATBOX_PLATFORM")) != "0"
}

// platform is the shell: the plugins it holds, the one showing, and the rail
// of entries that switch them.
type platform struct {
	app    *app
	reg    *plugin.Registry
	active string
	// kvs caches each plugin's storage so a frame does not reopen it.
	kvs map[string]plugin.KV
	// enabled is which plugins are turned on. A plugin turned off keeps its
	// folder and data but shows no rail entry and cannot be the active one.
	enabled map[string]bool
	// railOrder is the order the rail lists plugins in, by id, which dragging
	// them up and down changes. Ids not in it follow in registry order.
	railOrder []string
	// dragRail is the plugin being dragged up or down the rail, dragRailDY how
	// far it has gone this drag.
	dragRail   string
	dragRailDY float32
}

// newPlatform builds the plugin registry: the built-in chatBox plugin first,
// then any JS plugins found in the data directory's plugins folder.
func newPlatform(a *app) *platform {
	p := &platform{app: a, reg: plugin.NewRegistry(), kvs: map[string]plugin.KV{},
		enabled: map[string]bool{}}
	p.loadEnabled()
	p.loadRailOrder()
	// Expose the platform to callbacks (the launcher registers per-app plugins
	// through a.platform while the platform is still being built).
	a.platform = p

	// The built-in chatBox plugin keeps the chats.json it always had, and
	// the dock and the web views it always drew. It is a real package of its
	// own now, not adapter code: it owns the chats, and the platform lends it
	// the window and the data directory.
	p.reg.Register(a.newChatbox())

	// The launcher: each configured app is a plugin of its own in the rail, so
	// adding an app adds a new way to launch a program inside toolBox.
	mgr := a.newLauncher()
	for _, ap := range mgr.AppPlugins() {
		p.reg.Register(ap)
	}

	// The built-in Compose Launcher plugin runs and manages Docker Compose
	// projects with a native split-view UI.
	p.reg.Register(a.newComposeManage())

	// The built-in Switch Host plugin manages local NSP/XCI backups (a port of
	// Ralim/switchhost): scan, classify, organise and serve.
	p.reg.Register(a.newSwitchHost())

	// The built-in Terminal plugin runs local shells in tabs, with Motty's
	// terminal settings for a local terminal.
	p.reg.Register(a.newTerminal())

	// JS plugins live in <dataDir>/plugins/<id>/plugin.json + index.js.
	pluginsDir := filepath.Join(a.dataDir, "plugins")
	if dirs, err := os.ReadDir(pluginsDir); err == nil {
		for _, d := range dirs {
			if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
				continue
			}
			id := d.Name()
			if id == "composeManage" || id == "switchHost" || id == "terminal" {
				continue // built in, not a JS plugin
			}
			js, err := plugin.LoadJS(filepath.Join(pluginsDir, id),
				filepath.Join(a.dataDir, "pluginsData", id))
			if err != nil {
				log.Printf("plugin: %s: %v", id, err)
				continue
			}
			p.reg.Register(js)
		}
	}

	// A plugin with no recorded state is enabled by default; only an explicit
	// "off" turns one off. loadEnabled recorded what was saved.
	for _, pl := range p.reg.All() {
		if _, ok := p.enabled[pl.Info().ID]; !ok {
			p.enabled[pl.Info().ID] = true
		}
	}
	p.saveEnabled()

	// The active plugin is the first enabled one; a check may pick another.
	for _, pl := range p.reg.All() {
		if p.enabled[pl.Info().ID] {
			p.active = pl.Info().ID
			break
		}
	}
	if want := strings.TrimSpace(os.Getenv("CHATBOX_PLUGIN")); want != "" && p.reg.Get(want) != nil {
		p.active = want
	}
	return p
}

// enabledFile is where the platform keeps which plugins are on.
func (p *platform) enabledPath() string {
	return filepath.Join(p.app.dataDir, "pluginsEnabled.json")
}

// loadEnabled reads the saved on/off state.
func (p *platform) loadEnabled() {
	b, err := os.ReadFile(p.enabledPath())
	if err != nil {
		return
	}
	var m map[string]bool
	if json.Unmarshal(b, &m) == nil && m != nil {
		p.enabled = m
	}
}

// saveEnabled writes the on/off state, replacing the file in one step.
func (p *platform) saveEnabled() {
	b, err := json.MarshalIndent(p.enabled, "", "  ")
	if err != nil {
		return
	}
	path := p.enabledPath()
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}

// isEnabled reports whether a plugin is turned on.
func (p *platform) isEnabled(id string) bool { return p.enabled[id] }

// setEnabled turns a plugin on or off. Turning off the active one moves the
// window to the first plugin still on.
func (p *platform) setEnabled(id string, on bool) {
	p.enabled[id] = on
	p.saveEnabled()
	if !on && p.active == id {
		p.active = ""
		for _, pl := range p.reg.All() {
			if p.enabled[pl.Info().ID] {
				p.active = pl.Info().ID
				break
			}
		}
	}
	if on && p.active == "" {
		p.active = id
	}
	if p.app.win != nil {
		p.app.win.Invalidate()
	}
}

// emptyTabBand draws the window's top row for a plugin that has no tabs: a
// blank strip as tall as the title bar (and, like the title bar, it drags the
// window). It keeps the layout steady and shows nothing foreign.
func (p *platform) emptyTabBand(c *ui.Context, pl plugin.Plugin) {
	bar := c.TitleBar()
	// The traffic lights sit in the window's top-left, over this row's left
	// edge even where it is empty: keep the row at least as tall as they are
	// (the reported band is 28 under a hidden title bar, a little shorter than
	// the lights), so a plugin's first rail icon never hides under them.
	h := bar.Height
	if h < 30 {
		h = 30
	}
	// The same grey as the plugin rail, so the window's top reads as one
	// strip with the rail; a hairline marks where it ends.
	band := ui.Row(c).Height(h).Padding(0, bar.Right+6, 0, bar.Left+6).
		Background(c.Theme().Surface).Border(0, c.Theme().Border)
	band.DragWindow()
}

// railOrderPath is where the rail's order is kept.
func (p *platform) railOrderPath() string {
	return filepath.Join(p.app.dataDir, "railOrder.json")
}

// loadRailOrder reads the saved rail order.
func (p *platform) loadRailOrder() {
	b, err := os.ReadFile(p.railOrderPath())
	if err != nil {
		return
	}
	var ids []string
	if json.Unmarshal(b, &ids) == nil {
		p.railOrder = ids
	}
}

// saveRailOrder writes the rail order, replacing the file in one step.
func (p *platform) saveRailOrder() {
	b, err := json.Marshal(p.railOrder)
	if err != nil {
		return
	}
	path := p.railOrderPath()
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, path)
	}
}

// orderedEnabled returns the enabled plugins in rail order: those named in
// railOrder first (in that order), then any other enabled ones in registry
// order. It drops ids no longer present.
func (p *platform) orderedEnabled() []plugin.Plugin {
	seen := map[string]bool{}
	var out []plugin.Plugin
	for _, id := range p.railOrder {
		if seen[id] || !p.isEnabled(id) {
			continue
		}
		if pl := p.reg.Get(id); pl != nil {
			out = append(out, pl)
			seen[id] = true
		}
	}
	for _, pl := range p.reg.All() {
		id := pl.Info().ID
		if seen[id] || !p.isEnabled(id) {
			continue
		}
		out = append(out, pl)
	}
	return out
}

// moveRailItem moves a plugin by steps places up (negative) or down the rail,
// and keeps the order.
func (p *platform) moveRailItem(id string, steps int) bool {
	// Take the current displayed order as the basis.
	cur := p.orderedEnabled()
	ids := make([]string, len(cur))
	from := -1
	for i, pl := range cur {
		ids[i] = pl.Info().ID
		if ids[i] == id {
			from = i
		}
	}
	if from < 0 {
		return false
	}
	to := from + steps
	if to < 0 {
		to = 0
	}
	if to > len(ids)-1 {
		to = len(ids) - 1
	}
	if to == from {
		return false
	}
	moved := ids[from]
	ids = append(ids[:from], ids[from+1:]...)
	ids = append(ids[:to], append([]string{moved}, ids[to:]...)...)
	p.railOrder = ids
	p.saveRailOrder()
	return true
}

// hasSettings reports whether a plugin has a settings page: the built-in
// chatBox one always does (the app's original settings dialog), and a JS
// plugin when it declares settings in its manifest.
func (p *platform) hasSettings(id string) bool {
	if id == "chatbox" || id == "launcher" {
		return true
	}
	if pl := p.reg.Get(id); pl != nil {
		return len(pl.Info().Settings) > 0
	}
	return false
}

// launcher answers the registered Apps (launcher) plugin, or nil.
func (p *platform) launcher() *launcher.Manager { return p.app.launcherMgr }

// chatbox answers the registered chatBox plugin, or nil if it is off or
// was removed: the platform draws its tab bar on top of every plugin.
func (p *platform) chatbox() *chatbox.Chatbox {
	if pl, ok := p.reg.Get("chatbox").(*chatbox.Chatbox); ok && p.isEnabled("chatbox") {
		return pl
	}
	return nil
}

// view builds the platform window: the plugin rail at the left, and the
// active plugin's own view filling the rest.
func (p *platform) view(c *ui.Context) {
	t := c.Theme()
	col := ui.Column(c).Fill().AlignItems(ui.Stretch)
	col.Children(func() {
		// The top row is the **active** plugin's own tab bar, if it has one
		// (chatBox draws the open chats). A plugin without tabs gets an empty
		// band of the same height — never another plugin's tabs.
		if pl := p.reg.Get(p.active); pl != nil {
			if tb, ok := pl.(plugin.TabbedPlugin); ok {
				tb.TabBar(c)
			} else {
				p.emptyTabBand(c, pl)
			}
		}
		root := ui.Row(c).Grow(1).AlignItems(ui.Stretch).MinHeight(0)
		root.Children(func() {
			p.rail(c, t)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				if pl := p.reg.Get(p.active); pl != nil {
					h := p.host(pl)
					pl.View(c, h)
				} else {
					ui.Column(c).Grow(1).Center().Children(func() {
						ui.Text(c, "没有可用的插件").TextColor(t.TextMuted)
					})
				}
			})
		})
	})
	p.app.settingsView(c)
	p.app.chatboxSettingsView(c)
	p.app.confirmShortcutView(c)
	p.pluginsManagerView(c)
	p.pluginSettingsView(c)
	p.installRepoView(c)
	p.app.launcherManagerView(c)
	p.app.logsView(c)
}

// host builds the services a plugin gets. The platform owns the window and
// the data directory; the plugin owns everything else.
func (p *platform) host(pl plugin.Plugin) *plugin.Host {
	m := pl.Info()
	kv := p.app.pluginKV(m.ID)
	// The settings a plugin reads are the same values its settings page
	// saved: strings kept in its own storage under each setting's key.
	settings := map[string]string{}
	for _, s := range m.Settings {
		if v, ok := kv.Get(s.Key); ok {
			if str, ok := v.(string); ok {
				settings[s.Key] = str
			}
		}
	}
	return &plugin.Host{
		Win:      p.app.win,
		DataDir:  filepath.Join(p.app.dataDir, "pluginsData", m.ID),
		Storage:  kv,
		Settings: settings,
		Lang:     func() string { return "zh-CN" },
		T:        func(s string) string { return s },
		Log:      func(args ...any) { log.Printf("plugin %s: %s", m.ID, fmt.Sprint(args...)) },
		Invalidate: func() {
			if p.app.win != nil {
				p.app.win.Invalidate()
			}
		},
		Navigate: func(page string, params map[string]any) {
			// Data-driven pages call this to open a sub-page. For a JS plugin we
			// store the page/params on the plugin and repaint: its View will call
			// browse({page, params}). Other plugins keep the old log-only behavior.
			if js, ok := pl.(*plugin.JSPlugin); ok {
				js.Navigate(page, params)
				if p.app.win != nil {
					p.app.win.Invalidate()
				}
				return
			}
			log.Printf("platform: plugin %s navigate %q %v", m.ID, page, params)
		},
	}
}

// rail builds the left column of plugin entries: one icon per plugin, the
// active one lit. It is the platform's own, always there.
func (p *platform) rail(c *ui.Context, t *ui.Theme) {
	// The tab bar is the window's top row now, above the rail, so the rail
	// starts below it and its first plugin icon never hides under the
	// traffic lights (which the tab bar keeps clear of).
	ui.Column(c).Width(railWidth).FillHeight().Padding(8, 4, 6, 4).Gap(6).
		AlignItems(ui.Center).Background(t.Surface).Children(func() {
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(6).AlignItems(ui.Center).Children(func() {
				for _, pl := range p.orderedEnabled() {
					p.railItem(c, t, pl)
				}
			})
		})
		// The platform's own buttons: the plugin manager, the log and the
		// settings. Adding an app lives in the plugin manager now.
		p.railPluginsButton(c, t)
		p.app.railLogButton(c, t)
		p.app.railGear(c, t)
	})
}

// railPluginsButton opens the plugin manager: install, remove, switch. It
// sits at the foot of the rail, above the gear, as a puzzle piece.
func (p *platform) railPluginsButton(c *ui.Context, t *ui.Theme) {
	b := ui.Row(c).Size(railItem, railItem).Radius(12).
		AlignItems(ui.Center).Justify(ui.Center)
	b.Label("插件")
	b.Tooltip("插件：安装、移除")
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	if b.Clicked() {
		p.app.pluginsOpen = true
	}
	b.Children(func() {
		ui.Icon(c, pluginsIcon).Size(20, 20).TextColor(t.TextMuted)
	})
}

// railLogButton opens the log dialog: the last lines the app and its plugins
// logged. It sits between the plugin manager and settings.
func (a *app) railLogButton(c *ui.Context, t *ui.Theme) {
	b := ui.Row(c).Size(railItem, railItem).Radius(12).
		AlignItems(ui.Center).Justify(ui.Center)
	b.Label("日志")
	b.Tooltip("查看插件运行日志")
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	if b.Clicked() {
		a.logsOpen = true
	}
	b.Children(func() {
		ui.Icon(c, logIcon).Size(20, 20).TextColor(t.TextMuted)
	})
}

// railItem is one plugin's entry: a rounded square with its icon or initial,
// lit while it is the plugin showing.
func (p *platform) railItem(c *ui.Context, t *ui.Theme, pl plugin.Plugin) {
	m := pl.Info()
	active := m.ID == p.active
	// The row is the click target (as tall as the old dock's); the icon sits
	// on a small chip, 28 across with a 22 icon, so it stays the size it was,
	// not a big block of colour.
	row := ui.Row(c).Key("rail:" + m.ID).Width(railItem).Height(railItem).
		AlignItems(ui.Center).Justify(ui.Center)
	row.Label("打开 " + m.Name)
	row.Tooltip(m.Name)
	// Drag up or down to reorder the rail; the order is kept. While dragging,
	// the row follows the pointer and dims, and on release it drops back into
	// place by the number of rows it moved.
	_, dy, dragging := row.Dragged()
	_, _, ended := row.DragEnded()
	switch {
	case dragging:
		if p.dragRail != m.ID {
			p.dragRail, p.dragRailDY = m.ID, 0
		}
		p.dragRailDY += dy
		row.Translate(0, p.dragRailDY)
		row.Cursor(ui.CursorGrabbing)
	case ended && p.dragRail == m.ID:
		steps := int(p.dragRailDY/(railItem+6) + sign(p.dragRailDY)*0.5)
		p.dragRail, p.dragRailDY = "", 0
		if p.moveRailItem(m.ID, steps) && p.app.win != nil {
			p.app.win.Invalidate()
		}
	case !row.Pressed() && p.dragRail == m.ID:
		p.dragRail, p.dragRailDY = "", 0
		row.Cursor(ui.CursorGrab)
	default:
		row.Cursor(ui.CursorGrab)
	}
	if row.Clicked() && p.dragRail == "" {
		p.switchTo(m.ID)
	}
	row.Children(func() {
		// A small, mostly bare icon, as the old dock had: the chip's wash
		// shows only under the pointer or for the plugin showing, so no
		// block of colour makes the icon look bigger than it is.
		chip := ui.Row(c).Size(railChip, railChip).Radius(railChip / 2).
			AlignItems(ui.Center).Justify(ui.Center)
		switch {
		case active:
			chip.Background(railWash(t, true))
		case row.Hovered():
			chip.Background(railWash(t, false))
		}
		chip.Children(func() {
			p.railIcon(c, t, pl, active)
		})
	})
}

// railWash is the faint circle behind a plugin icon: a bright white for the
// one showing (as the old dock drew its chosen chat), a lighter wash under the
// pointer. It never covers the icon in a solid block.
func railWash(t *ui.Theme, active bool) ui.Color {
	if t.Dark {
		if active {
			return ui.RGBA(0xFF, 0xFF, 0xFF, 0.14)
		}
		return ui.RGBA(0xFF, 0xFF, 0xFF, 0.08)
	}
	if active {
		return ui.RGBA(0xFF, 0xFF, 0xFF, 1)
	}
	return ui.RGBA(0xFF, 0xFF, 0xFF, 0.6)
}

// railIcon draws a plugin's mark at the small rail size: its icon file in the
// plugin folder (SVG first, else a picture), the built-in mark, an embedded
// SVG, or a letter.
func (p *platform) railIcon(c *ui.Context, t *ui.Theme, pl plugin.Plugin, active bool) {
	m := pl.Info()
	svg, img, own := p.pluginIconSource(pl)
	if img != nil {
		ui.Image(c, img).Size(railIcon, railIcon).Fit(ui.Contain).Radius(6)
		return
	}
	if svg != nil {
		if own {
			ui.Image(c, svg).Size(railIcon, railIcon).Fit(ui.Contain).Radius(6)
		} else {
			ui.Icon(c, svg).Size(railIcon, railIcon).TextColor(t.Text)
		}
		return
	}
	ui.Text(c, initialOf(m.Name)).FontSize(15).Bold().TextColor(t.Text)
}

// pluginIcon answers the SVG a plugin names in its manifest, or nil for a
// plugin that gives none (its rail entry shows a letter instead).
func pluginIcon(name string) *ui.SVG {
	switch name {
	case "chatbox":
		return chatboxIcon
	case "apps":
		return appsIcon
	case "box", "compose", "composemanage":
		return composeIcon
	case "switch", "switchhost":
		return switchIcon
	case "terminal":
		return terminalIcon
	}
	return nil
}

// switchTo makes a plugin the one showing, disposing nothing (the plugins
// keep their state; a WebView is expensive to rebuild).
func (p *platform) switchTo(id string) {
	if p.reg.Get(id) == nil || id == p.active {
		return
	}
	p.active = id
	// A JS plugin remembers which sub-page was open; entering it fresh from the
	// rail should land on its home page. Other plugins don't use this state.
	if js, ok := p.reg.Get(id).(*plugin.JSPlugin); ok {
		js.GoHome()
	}
	// A plugin that wants the keyboard when it comes forward asks for it here
	// (the terminal gives it to its canvas).
	if sp, ok := p.reg.Get(id).(plugin.ShownPlugin); ok {
		sp.OnShown()
	}
	if p.app.win != nil {
		p.app.win.Invalidate()
	}
}

// Rail sizes: a 56 DIP column, entries 40 with a 12 radius, 6 apart.
const (
	railWidth = float32(48)
	railItem  = float32(40)
	// railChip is the small square the plugin's icon sits on, and railIcon
	// the icon's own size — kept at the old dock's 22 so the icon is no bigger
	// than it was.
	railChip = float32(32)
	railIcon = float32(20)
)

// pluginKV opens (once) and returns a plugin's file-backed storage. The
// platform keeps them so a frame does not reopen the JSON file.
func (a *app) pluginKV(id string) plugin.KV {
	if a.platform != nil {
		if kv, ok := a.platform.kvs[id]; ok {
			return kv
		}
	}
	kv, err := plugin.NewFileKV(filepath.Join(a.dataDir, "pluginsData", id))
	if err != nil {
		log.Printf("platform: 插件 %s 的存储打不开：%v", id, err)
	}
	if a.platform != nil && kv != nil {
		a.platform.kvs[id] = kv
	}
	return kv
}

// railGear is the plugin rail's bottom button: settings, which stays the
// platform's own rather than a plugin's.
func (a *app) railGear(c *ui.Context, t *ui.Theme) {
	b := ui.Row(c).Size(railItem, railItem).Radius(12).
		AlignItems(ui.Center).Justify(ui.Center)
	b.Label("设置")
	b.Tooltip("设置")
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	if b.Clicked() {
		a.openSettings()
	}
	b.Children(func() {
		ui.Icon(c, gearIcon).Size(20, 20).TextColor(t.TextMuted)
	})
}

// loadPluginsDir loads every JS plugin in dir into the registry, skipping one
// that does not load. It is what newPlatform and a re-scan both use.
func (p *platform) loadPluginsDir(dir string) {
	dirs, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, d := range dirs {
		if !d.IsDir() || strings.HasPrefix(d.Name(), ".") {
			continue
		}
		id := d.Name()
		if p.reg.Get(id) != nil {
			continue
		}
		js, err := plugin.LoadJS(filepath.Join(dir, id),
			filepath.Join(p.app.dataDir, "pluginsData", id))
		if err != nil {
			log.Printf("plugin: %s: %v", id, err)
			continue
		}
		p.reg.Register(js)
	}
}

// installFromFolder asks the user for a plugin folder, copies it into the
// plugins directory, and loads it. This is how a plugin is dropped in without
// the command line: pick its folder, and it joins the rail.
func (p *platform) installFromFolder() {
	if p.app.win == nil {
		return
	}
	p.app.win.Update(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      p.app.win,
			Title:       "选择插件文件夹",
			ButtonLabel: "安装",
			Directory:   true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		src := paths[0]
		if _, err := os.Stat(filepath.Join(src, "plugin.json")); err != nil {
			p.app.toast("这个文件夹里没有 plugin.json")
			return
		}
		dst := filepath.Join(p.app.dataDir, "plugins", filepath.Base(src))
		if err := copyTree(os.DirFS(filepath.Dir(src)), filepath.Base(src), dst); err != nil {
			p.app.toast("安装失败：" + err.Error())
			return
		}
		p.loadPluginsDir(filepath.Join(p.app.dataDir, "plugins"))
		p.app.win.Invalidate()
		p.app.toast("已安装插件：" + filepath.Base(src))
	})
}

// removePlugin takes a plugin out of the rail. A builtin one (chatBox) is
// only hidden from this session — the app re-adds it next launch — while a JS
// plugin's folder is deleted, so it is truly uninstalled.
func (p *platform) removePlugin(id string) {
	pl := p.reg.Get(id)
	if pl == nil {
		return
	}
	// An app (launcher) plugin is not a plugin folder: it is an entry in the
	// launcher's apps.json. Removing it there (which also unregisters it) is
	// what makes the removal stick, instead of the app coming back on the next
	// start when the launcher reloads its apps.
	if strings.HasPrefix(id, "app-") {
		if mgr := p.app.launcherMgr; mgr != nil {
			mgr.RemoveApp(strings.TrimPrefix(id, "app-"))
		} else {
			pl.Dispose()
			p.reg.Remove(id)
		}
		if p.active == id {
			p.active = ""
			if ps := p.reg.All(); len(ps) > 0 {
				p.active = ps[0].Info().ID
			}
		}
		if p.app.win != nil {
			p.app.win.Invalidate()
		}
		return
	}
	builtin := pl.Info().Kind == "builtin"
	pl.Dispose()
	p.reg.Remove(id)
	if !builtin {
		_ = os.RemoveAll(filepath.Join(p.app.dataDir, "plugins", id))
	}
	// The plugin that was showing gives way to the first that is left.
	if p.active == id {
		p.active = ""
		if ps := p.reg.All(); len(ps) > 0 {
			p.active = ps[0].Info().ID
		}
	}
	if p.app.win != nil {
		p.app.win.Invalidate()
	}
}

// pluginsManagerView is the platform's dialog for managing plugins: the ones
// there are, each with a Remove, and an Install which takes a folder.
func (p *platform) pluginsManagerView(c *ui.Context) {
	if !p.app.pluginsOpen {
		return
	}
	t := c.Theme()
	ui.Modal(c, &p.app.pluginsOpen, func() {
		ui.Column(c).Width(600).Gap(10).Children(func() {
			// Title, and the actions that fit the tab shown.
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, "插件").FontSize(18).Bold()
				ui.Row(c).Gap(8).Children(func() {
					switch p.app.pluginsTab {
					case 1: // 应用
						if ui.PrimaryButton(c, "＋ 添加应用").Clicked() {
							p.app.openLauncherAddForm()
						}
					default: // 插件
						install := ui.PrimaryButton(c, "＋ 安装插件")
						install.Menu(func(m *ui.Menu) {
							if m.Item("从 GitHub…").Chosen() {
								p.app.installRepoOpen = true
							}
							if m.Item("从文件夹…").Chosen() {
								p.installFromFolder()
							}
							if m.Item("从 Zip 文件…").Chosen() {
								p.installFromZip()
							}
							m.Separator()
							if m.Item("显示插件文件夹").Chosen() {
								p.showPluginsFolder()
							}
						})
					}
				})
			})

			// Two tabs: the plugins, and the apps (which are app- plugins).
			ui.Segmented(c, &p.app.pluginsTab, "插件", "应用")

			ui.Scroll(c).Height(420).Children(func() {
				ui.Column(c).Gap(2).AlignItems(ui.Stretch).Children(func() {
					n := 0
					for _, pl := range p.reg.All() {
						isApp := strings.HasPrefix(pl.Info().ID, "app-")
						if (p.app.pluginsTab == 1) != isApp {
							continue // wrong tab
						}
						n++
						p.pluginRow(c, t, pl)
					}
					if n == 0 {
						if p.app.pluginsTab == 1 {
							ui.Text(c, "还没有应用，点上面「＋ 添加应用」添加一个。").
								FontSize(12).TextColor(t.TextMuted)
						} else {
							ui.Text(c, "还没有插件。").
								FontSize(12).TextColor(t.TextMuted)
						}
					}
				})
			})
			ui.Row(c).Justify(ui.End).Children(func() {
				if ui.Button(c, "关闭").Clicked() {
					p.app.pluginsOpen = false
				}
			})
		})
	})
}

// pluginRow is one plugin in the manager: its name, what it is, and a Remove.
func (p *platform) pluginRow(c *ui.Context, t *ui.Theme, pl plugin.Plugin) {
	m := pl.Info()
	row := ui.Row(c).Padding(8, 3).Radius(8).Gap(10).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		// The plugin's own icon file (SVG first), a built-in mark, or a letter
		// on the accent square.
		svg, img, own := p.pluginIconSource(pl)
		switch {
		case img != nil:
			ui.Image(c, img).Size(32, 32).Fit(ui.Contain).Radius(9)
		case svg != nil && own:
			ui.Image(c, svg).Size(32, 32).Fit(ui.Contain).Radius(9)
		case svg != nil:
			ui.Row(c).Size(32, 32).Radius(9).AlignItems(ui.Center).Justify(ui.Center).
				Background(t.Accent).Children(func() {
				ui.Icon(c, svg).Size(20, 20).TextColor(t.AccentText)
			})
		default:
			ui.Text(c, initialOf(m.Name)).FontSize(16).Bold().TextColor(t.Text)
		}
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, m.Name)
			kind := "JS 插件"
			if m.Kind == "builtin" {
				kind = "内置插件"
			}
			sub := kind + " · v" + m.Version
			if m.Description != "" {
				sub = sub + " · " + m.Description
			}
			ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted)
		})
		// A plugin turned on with settings gets a gear that opens its own
		// settings page. chatBox's settings are the app's original dialog
		// (shortcut, address bar, search), so its gear opens that.
		on := p.isEnabled(m.ID)
		if on && p.hasSettings(m.ID) {
			gear := ui.Row(c).Size(26, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
			gear.Label("设置 " + m.Name)
			gear.Tooltip("设置 " + m.Name)
			if gear.Hovered() {
				gear.Background(t.Surface)
			}
			if gear.Clicked() {
				switch m.ID {
				case "chatbox":
					p.app.openChatboxSettings()
				default:
					p.openPluginSettings(m.ID)
				}
			}
			gear.Children(func() {
				ui.Icon(c, gearIcon).Size(15, 15).TextColor(t.TextMuted)
			})
		}
		// An app (added to the launcher) is edited where it was added: its gear
		// opens the app manager with that app in the form.
		if strings.HasPrefix(m.ID, "app-") {
			gear := ui.Row(c).Size(26, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
			gear.Label("修改 " + m.Name)
			gear.Tooltip("修改应用")
			if gear.Hovered() {
				gear.Background(t.Surface)
			}
			if gear.Clicked() {
				p.app.openLauncherEditor(strings.TrimPrefix(m.ID, "app-"))
			}
			gear.Children(func() {
				ui.Icon(c, gearIcon).Size(15, 15).TextColor(t.TextMuted)
			})
		}
		sw := ui.Switch(c, &on).Label("启用 " + m.Name)
		if sw.Changed() {
			p.setEnabled(m.ID, on)
		}
		// Built-in plugins cannot be removed — only turned off. The remove
		// button shows for what can leave: apps (app-…), and JS plugins.
		if isRemovable(m) && removeButton(c, t).Clicked() {
			p.removePlugin(m.ID)
		}
	})
}

// isRemovable reports whether a plugin can be removed from the manager: apps
// (added to the launcher) and JS plugins can; the built-in Go plugins cannot,
// they can only be turned off.
func isRemovable(m plugin.Manifest) bool {
	if strings.HasPrefix(m.ID, "app-") {
		return true
	}
	return m.Kind != "builtin"
}

// removeButton is the red "移除" button in the plugin manager: a bordered
// button whose text and outline are the theme's danger colour.
func removeButton(c *ui.Context, t *ui.Theme) ui.Element {
	b := ui.Button(c, "移除").TextColor(t.Danger)
	return b
}

// openPluginSettings opens a plugin's own settings page: the fields it
// declared in its manifest, filled with what it had saved.
func (p *platform) openPluginSettings(id string) {
	pl := p.reg.Get(id)
	if pl == nil {
		return
	}
	a := p.app
	a.pluginSettings = id
	a.pluginSettingsDraft = map[string]string{}
	kv := a.pluginKV(id)
	for _, s := range pl.Info().Settings {
		if v, ok := kv.Get(s.Key); ok {
			if str, ok := v.(string); ok {
				a.pluginSettingsDraft[s.Key] = str
			}
		}
	}
	a.pluginsOpen = false
}

// pluginSettingsView builds a plugin's settings page over the window, and
// saves the values into the plugin's storage when it is closed with Save.
func (p *platform) pluginSettingsView(c *ui.Context) {
	if p.app.pluginSettings == "" {
		return
	}
	pl := p.reg.Get(p.app.pluginSettings)
	if pl == nil {
		p.app.pluginSettings = ""
		return
	}
	t := c.Theme()
	m := pl.Info()
	d := &p.app.pluginSettingsDraft
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(520).Gap(12).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Size(32, 32).Radius(9).AlignItems(ui.Center).Justify(ui.Center).
					Background(t.Accent).Children(func() {
					if svg := pluginIcon(m.Icon); svg != nil {
						ui.Icon(c, svg).Size(20, 20).TextColor(t.AccentText)
						return
					}
					ui.Text(c, initialOf(m.Name)).FontSize(16).Bold().TextColor(t.AccentText)
				})
				ui.Text(c, m.Name+" 设置").FontSize(18).Bold()
			})
			ui.Divider(c)
			if len(m.Settings) == 0 {
				ui.Text(c, "这个插件没有设置项").FontSize(12).TextColor(t.TextMuted)
			}
			for _, s := range m.Settings {
				p.settingField(c, t, s, d)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					p.app.pluginSettings = ""
				}
				if ui.PrimaryButton(c, "保存").Clicked() {
					p.savePluginSettings(pl)
					p.app.pluginSettings = ""
					p.app.toast("已保存 " + m.Name + " 的设置")
				}
			})
		})
	})
	if !open && p.app.pluginSettings != "" {
		p.app.pluginSettings = ""
	}
}

// settingField builds one settings control from its declared type.
func (p *platform) settingField(c *ui.Context, t *ui.Theme, s plugin.Setting, d *map[string]string) {
	switch s.Type {
	case "password":
		v := (*d)[s.Key]
		ui.Field(c, s.Label, func() {
			ui.TextInput(c, &v).Password().Grow(1)
			p.settingHelp(c, t, s)
		})
		(*d)[s.Key] = v
	case "boolean":
		on := (*d)[s.Key] == "true"
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			sw := ui.Switch(c, &on).Label(s.Label)
			if sw.Changed() {
				if on {
					(*d)[s.Key] = "true"
				} else {
					(*d)[s.Key] = "false"
				}
			}
			ui.Text(c, s.Label).FontSize(12)
		})
		p.settingHelp(c, t, s)
	case "select":
		labels := make([]string, len(s.Options))
		cur := (*d)[s.Key]
		sel := cur
		for i, o := range s.Options {
			labels[i] = o.Label
			if o.Value == cur {
				sel = o.Label // show the label of the saved value
			}
		}
		ui.Field(c, s.Label, func() {
			ui.Select(c, &sel, labels).Width(200)
			p.settingHelp(c, t, s)
		})
		// Map the shown label back to its value.
		for i, o := range s.Options {
			if sel == labels[i] {
				(*d)[s.Key] = o.Value
			}
		}
	default:
		v := (*d)[s.Key]
		ui.Field(c, s.Label, func() {
			ui.TextInput(c, &v).Grow(1)
			p.settingHelp(c, t, s)
		})
		(*d)[s.Key] = v
	}
}

// settingHelp shows a setting's help line and, if it has one, a link.
func (p *platform) settingHelp(c *ui.Context, t *ui.Theme, s plugin.Setting) {
	if s.Help != "" {
		ui.Text(c, s.Help).FontSize(11).TextColor(t.TextMuted)
	}
}

// savePluginSettings writes the page's values into the plugin's storage, and
// tells a JS plugin through setSetting when it exports one.
func (p *platform) savePluginSettings(pl plugin.Plugin) {
	kv := p.app.pluginKV(pl.Info().ID)
	for k, v := range p.app.pluginSettingsDraft {
		_ = kv.Set(k, v)
	}
	// The host builds Settings from the same KV, so a JS plugin reads them
	// through host.setting on its next render; a setSetting export hears now.
	if setter, ok := pl.(interface{ SetSetting(string, string) error }); ok {
		for k, v := range p.app.pluginSettingsDraft {
			_ = setter.SetSetting(k, v)
		}
	}
}

// installRepoView is the prompt "从 GitHub…" opens: owner/repo of a plugin,
// downloaded and installed on Install.
func (p *platform) installRepoView(c *ui.Context) {
	if !p.app.installRepoOpen {
		return
	}
	t := c.Theme()
	a := p.app
	ui.Modal(c, &a.installRepoOpen, func() {
		ui.Column(c).Width(460).Gap(10).Children(func() {
			ui.Text(c, "从 GitHub 安装插件").FontSize(17).Bold()
			ui.Text(c, "填插件仓库的 owner/repo，例如 someone/my-plugin。").FontSize(12).TextColor(t.TextMuted)
			ui.TextInput(c, &a.installRepo).Label("仓库").Placeholder("owner/repo").AutoFocus()
			if a.installRepoErr != "" {
				ui.Text(c, a.installRepoErr).FontSize(12).TextColor(t.Danger)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.installRepoOpen = false
				}
				if ui.PrimaryButton(c, "安装").Clicked() {
					if err := p.installFromGitHub(strings.TrimSpace(a.installRepo)); err != nil {
						a.installRepoErr = err.Error()
						return
					}
					p.loadPluginsDir(p.pluginsDir())
					a.installRepoOpen = false
					a.installRepoErr = ""
					if a.win != nil {
						a.win.Invalidate()
					}
					a.toast("已安装插件：" + strings.TrimSpace(a.installRepo))
				}
			})
		})
	})
}

// sign is 1 for positive, -1 for negative, 0 for zero: the half of a step a
// drag rounds by.
func sign(v float32) float32 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}
