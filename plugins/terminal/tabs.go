package terminal

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// tabRect is where a tab sat in the frame it was built, so a drop can tell
// which tab the pointer was let go over.
type tabRect struct {
	ID string
	ui.Rect
}

// TabBar draws the plugin's tabs in the window's top band: one entry per
// terminal, a + to open another, and the settings and find buttons at the
// right. It is the tab bar the platform shows for the active plugin.
func (m *Terminal) TabBar(c *ui.Context) {
	t := c.Theme()
	bar := c.TitleBar()
	height := bar.Height
	if height < 30 {
		height = 30
	}
	row := ui.Row(c).Height(height).
		Padding(0, bar.Right+6, 0, bar.Left+6).Gap(6).
		AlignItems(ui.Center).Background(t.Surface).Border(0, t.Border)
	row.DragWindow()
	row.Children(func() {
		ui.ScrollHorizontal(c).Grow(1).Children(func() {
			ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
				m.nextRects = m.nextRects[:0]
				for i, tb := range m.st.st.Tabs {
					m.tabItem(c, tb, i)
				}
				m.tabRects = append(m.tabRects[:0], m.nextRects...)
				m.plusButton(c)
			})
		})
		m.barButton(c, "查找", searchIcon, func() { m.openFind() })
		m.themeButton(c)
		m.barButton(c, "设置", gearIcon, func() {
			m.settingsOpen = true
			m.invalidate()
		})
	})
}

// tabItem draws one tab: its glyph (or its number), its name, and a close
// button.
func (m *Terminal) tabItem(c *ui.Context, tb *tab, index int) {
	t := c.Theme()
	active := tb.ID == m.st.st.Active
	name := m.tabName(tb)
	// Every tab keeps the same frame whatever its state: the width comes from
	// the name's own width (clamped to a band), not from being chosen, so the
	// strip does not reflow as the chosen tab changes. The close button's room
	// is always counted, whether or not it is drawn.
	labelText := shorten(name, 22)
	iconW := float32(13)
	if m.st.st.Settings.TabNumbers {
		iconW = 16
	}
	frame := tabPadX*2 + iconW + tabGap*2 + tabCloseW
	labelW, _ := c.MeasureText(0, ui.Span{Text: labelText, Font: t.Font, Size: 12})
	labelW = clampF(labelW, tabMinWidth-frame, tabMaxWidth-frame)
	item := ui.Row(c).Key("tab:"+tb.ID).Height(26).Radius(7).
		Padding(tabPadY, tabPadX).Gap(tabGap).
		AlignItems(ui.Center).
		Width(frame + labelW)
	switch {
	case active:
		item.Background(chip(t))
		item.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.10))
	case item.Hovered():
		item.Background(hoverWash(t))
	}
	item.Tooltip(name + "\n" + m.tabTitleHint(tb))
	item.ContextMenu(func(menu *ui.Menu) { m.tabMenu(menu, tb) })
	if item.Clicked() {
		m.activate(tb.ID)
	}
	if item.DoubleClicked() && m.st.st.Settings.TabRename {
		m.openRename(tb)
	}
	if r := item.Bounds(); r.W > 0 {
		m.nextRects = append(m.nextRects, tabRect{ID: tb.ID, Rect: r})
	}
	// A tab can be dragged along the strip: it fades while it moves and lands
	// where the pointer lets go.
	_, _, dragging := item.Dragged()
	_, _, ended := item.DragEnded()
	switch {
	case ended && m.dragTab == tb.ID:
		m.dropTab(c, item)
	case dragging:
		x, _, _ := item.PointerPosition()
		if m.dragTab != tb.ID {
			m.dragTab, m.dragTabFrom = tb.ID, x
		}
		if x-m.dragTabFrom != 0 {
			item.Opacity(0.55)
			item.Cursor(ui.CursorGrabbing)
		}
	case m.dragTab == tb.ID:
		m.dragTab = ""
	}
	item.Children(func() {
		if m.st.st.Settings.TabNumbers {
			badge := ui.Row(c).Size(16, 16).Radius(4).AlignItems(ui.Center).Justify(ui.Center)
			if active {
				badge.Background(t.SurfacePressed)
			}
			badge.Children(func() {
				ui.Text(c, itoa(index+1)).FontSize(10).TextColor(t.TextMuted)
			})
		} else {
			ui.Icon(c, terminalGlyph).Size(13, 13).TextColor(t.TextMuted)
		}
		// Not bold: a heavier face is wider, and the tab would change width as
		// it becomes the chosen one. The chosen tab reads as chosen by its
		// color and its chip instead.
		label := ui.Text(c, labelText).FontSize(12).SingleLine().
			Ellipsis("…").Shrink(1).MaxWidth(labelW)
		if active {
			label.TextColor(t.Text)
		} else {
			label.TextColor(t.TextMuted)
		}
		// The close button always takes its room, shown or not, so hiding it
		// does not reflow the strip.
		showing := m.st.st.Settings.TabCloseButton || active || item.Hovered()
		close := ui.Row(c).Size(17, 17).Radius(4).AlignItems(ui.Center).Justify(ui.Center)
		if showing {
			close.Label("关闭标签 " + name)
			close.Tooltip("关闭标签")
			if close.Hovered() {
				close.Background(t.SurfacePressed)
			}
			if close.Clicked() {
				m.askClose(tb)
			}
		} else {
			close.Opacity(0)
		}
		close.Children(func() {
			ui.Icon(c, closeIcon).Size(11, 11).TextColor(t.TextMuted)
		})
	})
}

// tabMinWidth and tabMaxWidth bound a tab's frame: names shorter than the band
// pad out to it and longer ones are cut with an ellipsis, so neighbouring tabs
// keep their places while the chosen tab changes.
const (
	tabMinWidth = float32(120)
	tabMaxWidth = float32(196)
	tabPadX     = float32(7)
	tabPadY     = float32(3)
	tabGap      = float32(6)
	tabCloseW   = float32(17)
)

// plusButton opens a new terminal beside the chosen one.
func (m *Terminal) plusButton(c *ui.Context) {
	t := c.Theme()
	plus := ui.Row(c).Size(26, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
	plus.Label("新建终端")
	plus.Tooltip("新建终端（⌘T）")
	if plus.Hovered() {
		plus.Background(t.SurfaceHover)
	}
	if plus.Clicked() {
		m.newTab("")
	}
	plus.Children(func() {
		ui.Icon(c, plusIcon).Size(15, 15).TextColor(t.TextMuted)
	})
}

// barButton is one of the icon buttons at the right of the tab strip.
func (m *Terminal) barButton(c *ui.Context, label string, icon *ui.SVG, fn func()) {
	t := c.Theme()
	b := ui.Row(c).Size(26, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
	b.Label(label)
	b.Tooltip(label)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	if b.Clicked() {
		fn()
	}
	b.Children(func() { ui.Icon(c, icon).Size(15, 15).TextColor(t.TextMuted) })
}

// themeButton cycles the terminal's own appearance: 跟随系统 → 浅色 → 深色 →
// 跟随系统. It changes only this plugin's colors, never the app platform's.
func (m *Terminal) themeButton(c *ui.Context) {
	t := c.Theme()
	choice := m.st.st.Settings.Theme
	icon, tip := autoThemeIcon, "终端外观：跟随系统"
	switch choice {
	case "light":
		icon, tip = sunIcon, "终端外观：浅色"
	case "dark":
		icon, tip = moonIcon, "终端外观：深色"
	}
	b := ui.Row(c).Size(26, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
	b.Label(tip)
	b.Tooltip(tip + "（点击在 跟随系统 / 浅色 / 深色 之间切换）")
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	if b.Clicked() {
		m.setTerminalTheme(nextTheme(choice), t.Dark)
	}
	b.ContextMenu(func(menu *ui.Menu) {
		if menu.Item("跟随系统").Chosen() {
			m.setTerminalTheme("", t.Dark)
		}
		if menu.Item("浅色").Chosen() {
			m.setTerminalTheme("light", t.Dark)
		}
		if menu.Item("深色").Chosen() {
			m.setTerminalTheme("dark", t.Dark)
		}
	})
	b.Children(func() { ui.Icon(c, icon).Size(15, 15).TextColor(t.TextMuted) })
}

// nextTheme is the appearance a click on the theme button moves to.
func nextTheme(choice string) string {
	switch choice {
	case "":
		return "light"
	case "light":
		return "dark"
	}
	return ""
}

// setTerminalTheme chooses the terminal's own appearance. systemDark is the
// app's current appearance, which "跟随系统" follows; the emulator's default
// colors are updated at once, so the change shows without a restart.
func (m *Terminal) setTerminalTheme(choice string, systemDark bool) {
	m.st.st.Settings.Theme = choice
	m.dark = choice == "dark" || (choice == "" && systemDark)
	m.applySettings()
	m.save()
	m.invalidate()
}

// tabMenu is a tab's context menu.
func (m *Terminal) tabMenu(menu *ui.Menu, tb *tab) {
	if menu.Item("新建终端").Chosen() {
		m.newTab("")
	}
	if menu.Item("在此目录新建终端").Chosen() {
		m.newTab(m.tabDir(tb))
	}
	if menu.Item("复制标签").Chosen() {
		m.newTab(m.tabDir(tb))
	}
	menu.Separator()
	if menu.Item("重命名…").Chosen() {
		m.openRename(tb)
	}
	if menu.Item("重开 Shell").Chosen() {
		m.restartTab(tb)
	}
	if menu.Item("清屏").Chosen() {
		if s := m.sessionFor(tb); s != nil {
			s.clearScreen()
		}
		m.invalidate()
	}
	if menu.Item("在访达中打开目录").Chosen() {
		m.revealDir(m.tabDir(tb))
	}
	menu.Separator()
	if menu.Item("关闭标签").Chosen() {
		m.askClose(tb)
	}
	if menu.Item("关闭其他标签").Chosen() {
		m.closeOthers(tb)
	}
}

// tabTitleHint is the second line of a tab's tooltip: where its shell runs.
func (m *Terminal) tabTitleHint(tb *tab) string {
	dir := m.tabDir(tb)
	if dir == "" {
		return "（未启动）"
	}
	return dir
}

// tabDir is the directory a tab's shell runs in: what it reported, else what
// it started in.
func (m *Terminal) tabDir(tb *tab) string {
	if tb == nil {
		return ""
	}
	if tb.s != nil {
		if d := tb.s.workingDirectory(); d != "" {
			return d
		}
	}
	if tb.Cwd != "" {
		return tb.Cwd
	}
	return ""
}

// activate makes a tab the chosen one.
func (m *Terminal) activate(id string) {
	if m.st.find(id) == nil || m.st.st.Active == id {
		if tb := m.st.find(id); tb != nil {
			m.sessionFor(tb)
			m.focusReq = true
			m.focusTab = id
		}
		return
	}
	m.st.st.Active = id
	m.focusReq = true
	m.focusTab = id
	if tb := m.st.find(id); tb != nil {
		m.sessionFor(tb)
	}
	// The find bar follows the chosen tab: its counts belong to the screen
	// that is showing.
	if m.find.open {
		m.find.tabID = id
		m.refreshFind()
	}
	m.save()
	m.invalidate()
}

// newTab opens a terminal in dir (the active tab's directory when empty) and
// chooses it.
func (m *Terminal) newTab(dir string) {
	if dir == "" {
		dir = m.tabDir(m.activeTab())
	}
	if dir == "" {
		dir = m.defaultStartDir()
	}
	tb := m.st.add(dir)
	m.sessionFor(tb)
	m.focusReq = true
	m.focusTab = tb.ID
	if m.find.open {
		m.find.tabID = tb.ID
		m.refreshFind()
	}
	m.save()
	m.invalidate()
}

// askClose closes a tab, asking first when its shell still runs and the
// setting wants a confirmation.
func (m *Terminal) askClose(tb *tab) {
	if tb == nil {
		return
	}
	if m.st.st.Settings.TabConfirm && tb.s != nil && tb.s.alive() {
		m.confirmClose = tb.ID
		m.invalidate()
		return
	}
	m.closeTab(tb.ID)
}

// closeTab ends a tab's shell and takes it out of the strip.
func (m *Terminal) closeTab(id string) {
	if len(m.st.st.Tabs) == 1 {
		m.toast("最后一个标签不能关闭")
		return
	}
	if !m.st.remove(id) {
		return
	}
	if tb := m.st.find(id); tb != nil && tb.s != nil {
		tb.s.close()
		tb.s = nil
	}
	m.save()
	m.invalidate()
}

// closeOthers closes every other tab of the strip.
func (m *Terminal) closeOthers(keep *tab) {
	if keep == nil {
		return
	}
	for _, tb := range append([]*tab(nil), m.st.st.Tabs...) {
		if tb.ID == keep.ID {
			continue
		}
		if tb.s != nil {
			tb.s.close()
			tb.s = nil
		}
		m.st.remove(tb.ID)
	}
	m.st.st.Active = keep.ID
	m.save()
	m.invalidate()
}

// nextTab chooses the tab step places away, wrapping.
func (m *Terminal) nextTab(step int) {
	if tb := m.st.neighbor(m.st.st.Active, step); tb != nil {
		m.activate(tb.ID)
	}
}

// selectTab chooses the nth tab (1-based), as ⌘1..⌘9 do.
func (m *Terminal) selectTab(n int) {
	if n < 1 || n > len(m.st.st.Tabs) {
		return
	}
	m.activate(m.st.st.Tabs[n-1].ID)
}

// moveTab moves a tab to position to, for a drop on the strip.
func (m *Terminal) moveTab(id string, to int) bool {
	from := m.st.indexOf(id)
	if from < 0 || to < 0 || to >= len(m.st.st.Tabs) || from == to {
		return false
	}
	tb := m.st.st.Tabs[from]
	tabs := append(m.st.st.Tabs[:from:from], m.st.st.Tabs[from+1:]...)
	if to > from {
		to--
	}
	if to > len(tabs) {
		to = len(tabs)
	}
	out := make([]*tab, 0, len(tabs)+1)
	out = append(out, tabs[:to]...)
	out = append(out, tb)
	out = append(out, tabs[to:]...)
	m.st.st.Tabs = out
	return true
}

// dropTab lands the dragged tab where the pointer let go.
func (m *Terminal) dropTab(c *ui.Context, item ui.Element) {
	moved := m.dragTab
	m.dragTab = ""
	if moved == "" {
		return
	}
	localX, _, _ := item.PointerPosition()
	at := item.Bounds().X + localX
	to := -1
	for i, r := range m.tabRects {
		if at >= r.X && at <= r.X+r.W {
			to = i
			break
		}
	}
	if to < 0 {
		return
	}
	if m.moveTab(moved, to) {
		m.save()
		m.invalidate()
	}
}

// openRename asks for a tab's name.
func (m *Terminal) openRename(tb *tab) {
	if tb == nil {
		return
	}
	m.renameOpen = true
	m.renameTab = tb.ID
	m.renameDraft = tb.Title
	if m.renameDraft == "" {
		m.renameDraft = m.tabName(tb)
	}
	m.invalidate()
}

// applyRename keeps the typed name on the tab it was opened for.
func (m *Terminal) applyRename() {
	tb := m.st.find(m.renameTab)
	if tb != nil {
		name := strings.TrimSpace(m.renameDraft)
		if name == m.tabName(tb) && tb.Title == "" {
			name = "" // the derived name was left as it was
		}
		tb.Title = name
		m.save()
	}
	m.renameOpen = false
	m.renameTab = ""
	m.invalidate()
}

// shorten cuts a name to at most n runes, with an ellipsis.
func shorten(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n-1]) + "…"
}

// chip is the pill of the chosen tab, which lifts off the strip it sits on.
func chip(t *ui.Theme) ui.Color {
	if t.Dark {
		return t.SurfaceHover
	}
	return t.Background
}

// hoverWash is the faint fill a hovered tab or button takes.
func hoverWash(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(0xFF, 0xFF, 0xFF, 0.08)
	}
	return ui.RGBA(0xFF, 0xFF, 0xFF, 0.65)
}
