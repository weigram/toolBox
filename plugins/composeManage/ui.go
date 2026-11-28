package composeManage

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"toolbox/plugin"
	"toolbox/vt"
)

// View draws the whole plugin: a sidebar of compose projects on the left, and
// the selected project's detail (Logs / Editor / Services) on the right —
// the split layout compose-launcher uses.
func (m *ComposeManage) View(c *ui.Context, h *plugin.Host) ui.Element {
	m.h = h
	t := c.Theme()
	root := ui.Row(c).Fill().AlignItems(ui.Stretch)
	root.Children(func() {
		m.sidebar(c, t)
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(t.Background).Children(func() {
			m.detail(c, t)
		})
	})
	return root
}

// ---- sidebar ----

func (m *ComposeManage) sidebar(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Width(280).FillHeight().Background(t.Surface).Children(func() {
		// Header: title + counts + add/scan.
		ui.Row(c).Height(42).Padding(6, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Compose 管理").FontSize(13).Bold().SingleLine()
			ui.Row(c).Grow(1)
			if iconAction(c, t, plusIcon, t.Text, "添加项目或分类") {
				m.addMenu = !m.addMenu
			}
			if iconAction(c, t, refreshIcon, t.Text, "刷新运行状态") {
				m.scan()
			}
		})
		// Search: filter the tree by service name.
		if m.svcSearch != m.lastSvcSearch {
			m.lastSvcSearch = m.svcSearch
			m.invalidate()
		}
		ui.Row(c).Padding(6, 10).Gap(6).AlignItems(ui.Center).Children(func() {
			field := ui.TextInput(c, &m.svcSearch).Placeholder("按服务名搜索…")
			field.FillWidth()
			if strings.TrimSpace(m.svcSearch) != "" {
				if ui.Button(c, "✕").Clicked() {
					m.svcSearch = ""
					m.invalidate()
				}
			}
		})
		// Add-project chooser: choose a file or a folder to scan.
		if m.addMenu {
			ui.Column(c).Padding(6, 10).Gap(6).Background(t.Accent.Alpha(0.08)).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "添加 docker-compose.yml").FontSize(11).Bold()
					ui.Row(c).Grow(1)
					if iconAction(c, t, closeIcon, t.TextMuted, "取消") {
						m.addMenu = false
					}
				})
				ui.Row(c).Gap(4).Children(func() {
					if iconAction(c, t, fileIcon, t.Text, "选择 compose 文件") {
						m.addMenu = false
						m.addFile()
					}
					if iconAction(c, t, folderOpenIcon, t.Text, "选择文件夹并扫描") {
						m.addMenu = false
						m.addFolder()
					}
					if iconAction(c, t, newFolderIcon, t.Text, "新建分类") {
						m.addMenu = false
						m.startNewGroup("")
					}
				})
			})
			ui.Divider(c)
		}
		ui.Divider(c)
		// Project tree.
		ui.Scroll(c).Grow(1).Children(func() {
			ui.Column(c).Gap(1).Padding(6, 6).AlignItems(ui.Stretch).Children(func() {
				m.tree(c, t)
			})
		})
	})
}

// tree draws projects grouped by folder.
func (m *ComposeManage) tree(c *ui.Context, t *ui.Theme) {
	m.ensureGroups()
	if m.creatingGroup {
		m.newGroupRow(c, t)
	}
	if len(m.store.St.Groups) == 0 {
		ui.Text(c, "还没有 compose 项目。点 ＋ 导入一个 docker-compose.yml。").FontSize(13).TextColor(t.TextMuted)
		return
	}
	q := strings.ToLower(strings.TrimSpace(m.svcSearch))
	shown := 0
	for _, g := range m.store.St.Groups {
		projects := m.groupProjects(g.ID, q)
		if len(projects) == 0 && (q != "" || g.Auto) {
			continue // an empty folder category is noise; keep the user's own
		}
		shown++
		m.groupRow(c, t, g, projects)
	}
	if shown == 0 {
		msg := "没有匹配的服务"
		if q == "" {
			msg = "还没有 compose 项目。点 ＋ 导入一个 docker-compose.yml。"
		}
		ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted).Padding(8, 10)
	}
}

// projectHasService reports whether any of the project's services matches the
// (lowercase) search query.
func (m *ComposeManage) projectHasService(p *Project, q string) bool {
	for _, r := range m.serviceRows(p) {
		if strings.Contains(strings.ToLower(r.Service), q) {
			return true
		}
	}
	return false
}

// projectOpen reports whether the sidebar shows this project's services. A
// search opens every match so the matching rows are visible.
func (m *ComposeManage) projectOpen(p *Project) bool {
	return m.openProj[p.ID] || strings.TrimSpace(m.svcSearch) != ""
}

// toggleProject opens or closes a project's service list in the sidebar.
func (m *ComposeManage) toggleProject(p *Project) {
	if m.openProj == nil {
		m.openProj = map[string]bool{}
	}
	m.openProj[p.ID] = !m.openProj[p.ID]
}

// ensureGroups files any project that came in without a category (added while
// running) under its folder's default one.
func (m *ComposeManage) ensureGroups() {
	for _, p := range m.store.St.Projects {
		if p.Group != "" && m.groupByID(p.Group) != nil {
			continue
		}
		p.Group = m.groupForDir(p.Dir()).ID
	}
}

// groupByID finds a category.
func (m *ComposeManage) groupByID(id string) *Group {
	for _, g := range m.store.St.Groups {
		if g.ID == id {
			return g
		}
	}
	return nil
}

// groupProjects lists a category's projects by name, narrowed by the search.
func (m *ComposeManage) groupProjects(groupID, q string) []*Project {
	var out []*Project
	for _, p := range m.store.St.Projects {
		if p.Group != groupID {
			continue
		}
		if q == "" || m.projectHasService(p, q) {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.ToLower(out[i].DisplayName()) < strings.ToLower(out[j].DisplayName())
	})
	return out
}

// groupForDir is the default category of a folder, made the first time it is
// needed.
func (m *ComposeManage) groupForDir(dir string) *Group {
	id := defaultGroupID(dir)
	for _, g := range m.store.St.Groups {
		if g.ID == id {
			return g
		}
	}
	g := &Group{ID: id, Name: folderNoteOf(&m.store.St, dir), Auto: true}
	m.store.St.Groups = append(m.store.St.Groups, g)
	return g
}

// groupRow draws one category: its (editable) name, then its projects. Right
// click renames it, or deletes it and lets its projects fall back to their
// folders' defaults.
func (m *ComposeManage) groupRow(c *ui.Context, t *ui.Theme, g *Group, projects []*Project) {
	row := ui.Row(c).Padding(4, 10, 2, 12).Gap(6).AlignItems(ui.Center)
	row.ContextMenu(func(menu *ui.Menu) {
		if menu.Item("重命名分类…").Chosen() {
			m.renamingDir = "group:" + g.ID
			m.renameDraft = g.Name
			m.invalidate()
		}
		menu.Separator()
		if menu.Item("删除分类（项目移到默认分类）").Chosen() {
			m.deleteGroup(g)
		}
	})
	row.Children(func() {
		ui.Icon(c, folderIcon).Size(14, 14).TextColor(t.TextMuted)
		if m.renamingDir == "group:"+g.ID {
			draft := m.renameDraft
			in := ui.TextInput(c, &draft).Grow(1)
			if draft != m.renameDraft {
				m.renameDraft = draft
			}
			if in.Submitted() || ui.Button(c, "确定").Clicked() {
				if name := strings.TrimSpace(m.renameDraft); name != "" {
					g.Name = name
					m.store.save()
				}
				m.renamingDir = ""
				m.invalidate()
			}
			return
		}
		ui.Text(c, g.Name).FontSize(13.5).Bold().TextColor(t.TextMuted).SingleLine()
		ui.Row(c).Grow(1)
		ui.Text(c, fmt.Sprintf("%d", len(projects))).FontSize(10).TextColor(t.TextMuted)
	})
	for _, p := range projects {
		m.projectRow(c, t, p)
	}
}

// newGroupRow is the inline editor for a category being made; a project may be
// waiting to move into it.
func (m *ComposeManage) newGroupRow(c *ui.Context, t *ui.Theme) {
	row := ui.Row(c).Padding(4, 10, 2, 12).Gap(6).AlignItems(ui.Center)
	row.Children(func() {
		ui.Icon(c, folderIcon).Size(14, 14).TextColor(t.TextMuted)
		in := ui.TextInput(c, &m.newGroupDraft).Placeholder("新分类名称")
		in.Grow(1)
		if ui.Button(c, "确定").Clicked() || in.Submitted() {
			m.finishNewGroup()
		}
		if ui.Button(c, "取消").Clicked() {
			m.creatingGroup = false
			m.newGroupDraft = ""
			m.pendingMoveProject = ""
			m.invalidate()
		}
	})
}

// startNewGroup begins a new category, to hold a project when one is waiting.
func (m *ComposeManage) startNewGroup(projectID string) {
	m.creatingGroup = true
	m.newGroupDraft = ""
	m.pendingMoveProject = projectID
	m.invalidate()
}

// finishNewGroup files the typed category and moves the waiting project in.
func (m *ComposeManage) finishNewGroup() {
	name := strings.TrimSpace(m.newGroupDraft)
	if name == "" {
		return
	}
	g := &Group{ID: newGroupID(), Name: name}
	m.store.St.Groups = append(m.store.St.Groups, g)
	if m.pendingMoveProject != "" {
		if p := m.store.find(m.pendingMoveProject); p != nil {
			p.Group = g.ID
		}
	}
	m.pendingMoveProject = ""
	m.creatingGroup = false
	m.newGroupDraft = ""
	m.store.save()
	m.invalidate()
}

// moveProject files a project under another category.
func (m *ComposeManage) moveProject(p *Project, groupID string) {
	if p == nil || p.Group == groupID {
		return
	}
	p.Group = groupID
	m.store.save()
	m.invalidate()
}

// deleteGroup drops a category; its projects fall back to the default category
// of their own folders.
func (m *ComposeManage) deleteGroup(g *Group) {
	out := m.store.St.Groups[:0]
	for _, x := range m.store.St.Groups {
		if x.ID != g.ID {
			out = append(out, x)
		}
	}
	m.store.St.Groups = out
	for _, p := range m.store.St.Projects {
		if p.Group == g.ID {
			p.Group = m.groupForDir(p.Dir()).ID
		}
	}
	m.store.save()
	m.invalidate()
}

func (m *ComposeManage) projectRow(c *ui.Context, t *ui.Theme, p *Project) {
	selected := p.ID == m.store.St.Selected
	// The services this project declares, narrowed by the sidebar search.
	services := m.serviceRows(p)
	if q := strings.ToLower(strings.TrimSpace(m.svcSearch)); q != "" {
		var matching []ServiceRow
		for _, r := range services {
			if strings.Contains(strings.ToLower(r.Service), q) {
				matching = append(matching, r)
			}
		}
		services = matching
	}
	open := m.projectOpen(p)
	row := ui.Row(c).Key("proj:"+p.ID).Padding(6, 10).Gap(8).Radius(7).AlignItems(ui.Center)
	switch {
	case selected:
		row.Background(t.Selection.Over(t.Surface))
	case row.Hovered():
		row.Background(t.SurfaceHover)
	}
	if row.Clicked() {
		m.selectProject(p.ID)
		if m.tab == "" || m.tab == "logs" {
			m.tab = "services"
		}
		m.invalidate()
	}
	row.ContextMenu(func(menu *ui.Menu) {
		if menu.Item("打开所在目录").Chosen() {
			m.revealDir(p)
		}
		if menu.Item("重命名…").Chosen() {
			m.renamingDir = "proj:" + p.ID
			m.renameDraft = p.DisplayName()
			m.invalidate()
		}
		menu.Submenu("移动到分类", func(sm *ui.Menu) {
			for _, g := range m.store.St.Groups {
				label := g.Name
				if p.Group == g.ID {
					label = "✓ " + label
				}
				gid := g.ID
				if sm.Item(label).Chosen() {
					m.moveProject(p, gid)
				}
			}
			sm.Separator()
			if sm.Item("新建分类并移入…").Chosen() {
				m.startNewGroup(p.ID)
			}
		})
		menu.Separator()
		if menu.Item("移除").Chosen() {
			m.remove(p)
		}
	})
	row.Children(func() {
		// Disclosure: the services of the compose file, one level down.
		chev := ui.Row(c).Size(14, 14).Center().Cursor(ui.CursorPointer)
		if chev.Clicked() {
			m.toggleProject(p)
			m.invalidate()
		}
		chev.Children(func() {
			arrow := "▸"
			if open {
				arrow = "▾"
			}
			ui.Text(c, arrow).FontSize(10).TextColor(t.TextMuted)
		})
		ui.Row(c).Size(8, 8).Radius(4).Background(m.projectDotColor(p))
		ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
			if m.renamingDir == "proj:"+p.ID {
				draft := m.renameDraft
				in := ui.TextInput(c, &draft)
				if draft != m.renameDraft {
					m.renameDraft = draft
				}
				if in.Submitted() || ui.Button(c, "确定").Clicked() {
					p.Custom = strings.TrimSpace(m.renameDraft)
					m.renamingDir = ""
					m.store.save()
					m.invalidate()
				}
				return
			}
			ui.Text(c, "📦 "+p.DisplayName()).FontSize(13.5).SingleLine()
			ui.Text(c, shortPathTail(p.Dir(), 25)).
				FontSize(11.5).TextColor(t.TextMuted).SingleLine().
				Tooltip(p.Path)
		})
	})
	if open {
		for _, r := range services {
			m.serviceTreeRow(c, t, p, r)
		}
	}
}

// serviceTreeRow is one service under its compose file in the sidebar: status
// dot, name and running state. Clicking it opens that service's detail.
func (m *ComposeManage) serviceTreeRow(c *ui.Context, t *ui.Theme, p *Project, r ServiceRow) {
	active := m.store.St.Selected == p.ID && m.tab == "services" && m.expandedSvc == r.Service
	row := ui.Row(c).Key("svc:"+p.ID+":"+r.Service).
		Padding(3, 10, 3, 32).Gap(7).Radius(6).AlignItems(ui.Center)
	switch {
	case active:
		row.Background(t.Selection.Over(t.Surface))
	case row.Hovered():
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		dot := ui.RGB(0x9a, 0x9a, 0xa0)
		if r.Running {
			dot = ui.RGB(0x2f, 0xa8, 0x7a)
		}
		ui.Row(c).Size(6, 6).Radius(3).Background(dot)
		ui.Text(c, r.Service).FontSize(12).TextColor(t.Text).SingleLine().Grow(1)
		ui.Text(c, r.Status).FontSize(10).TextColor(t.TextMuted)
	})
	if row.Clicked() {
		m.selectProject(p.ID)
		m.tab = "services"
		m.expandedSvc = r.Service
		for i, s := range m.serviceRows(p) {
			if s.Service == r.Service {
				m.svcSel = i
			}
		}
		m.store.save()
		m.invalidate()
	}
}

// projectDotColor colors the sidebar status dot by how many of the project's
// services are running: green if all, yellow if some, gray if none.
func (m *ComposeManage) projectDotColor(p *Project) ui.Color {
	svcs := parseServices(p.Text)
	total := len(svcs)
	if total == 0 {
		// No declared services: fall back to the project's own running flag.
		if p.Running {
			return ui.RGB(0x2f, 0xa8, 0x7a)
		}
		return ui.RGB(0x9a, 0x9a, 0xa0)
	}
	live := 0
	set := map[string]bool{}
	for _, s := range p.LiveSvcs {
		set[s] = true
	}
	for _, s := range svcs {
		if set[s.Name] {
			live++
		}
	}
	switch {
	case live == 0:
		return ui.RGB(0x9a, 0x9a, 0xa0) // gray: none running
	case live >= total:
		return ui.RGB(0x2f, 0xa8, 0x7a) // green: all running
	default:
		return ui.RGB(0xe0, 0xa8, 0x3e) // yellow: some running
	}
}

// ---- detail ----

func (m *ComposeManage) detail(c *ui.Context, t *ui.Theme) {
	p := m.selected()
	if p == nil {
		ui.Column(c).Grow(1).Center().Gap(10).Children(func() {
			ui.Text(c, "没有选中项目").FontSize(16).Bold()
			ui.Text(c, "从左侧选择一个 compose 项目，或点 ＋ 导入。").FontSize(12).TextColor(t.TextMuted)
		})
		return
	}
	// Tab bar: the platform's default Tabs widget (Editor / Services).
	idx := 0
	if m.tab == "services" {
		idx = 1
	}
	ui.Row(c).Padding(8, 14).Background(t.Surface).Border(0, t.Border).Children(func() {
		tabs := ui.Tabs(c, &idx, "Editor", "Services")
		if tabs.Changed() {
			m.tab = []string{"editor", "services"}[idx]
			m.store.St.Tab = m.tab
			m.store.save()
			m.invalidate()
		}
	})
	// Body.
	ui.Column(c).Grow(1).MinWidth(0).Children(func() {
		if m.tab == "editor" {
			m.editorTab(c, t, p)
		} else {
			m.servicesTab(c, t, p)
		}
	})
}

// ---- Logs tab ----

// iconAction draws an icon-only button in a given color, with a tooltip, and
// reports a click.
func iconAction(c *ui.Context, t *ui.Theme, svg *ui.SVG, col ui.Color, tip string) bool {
	return iconActionSize(c, t, svg, col, tip, 16)
}

// iconActionSize is iconAction with an explicit icon size (some glyphs fill
// their viewBox and read larger at the same size).
func iconActionSize(c *ui.Context, t *ui.Theme, svg *ui.SVG, col ui.Color, tip string, size float32) bool {
	// A fixed square button with the glyph centered, so icons of different
	// drawing sizes (triangle vs square vs arrows) share one center line.
	btn := ui.Row(c).Size(26, 26).Radius(t.Radius).
		Justify(ui.Center).AlignItems(ui.Center).
		Tooltip(tip).Cursor(ui.CursorPointer)
	if btn.Hovered() {
		btn.Background(t.SurfaceHover)
	}
	btn.Children(func() {
		ui.Icon(c, svg).Size(size, size).TextColor(col)
	})
	return btn.Clicked()
}

// iconBtn draws a small icon-only button (hover face, pointer, tooltip) and
// reports a click.
func iconBtn(c *ui.Context, t *ui.Theme, svg *ui.SVG, tip string) bool {
	btn := ui.Row(c).Padding(4, 6).Radius(t.Radius).AlignItems(ui.Center).
		Tooltip(tip).Cursor(ui.CursorPointer)
	if btn.Hovered() {
		btn.Background(t.SurfaceHover)
	}
	btn.Children(func() {
		ui.Icon(c, svg).Size(15, 15).TextColor(t.TextMuted)
	})
	return btn.Clicked()
}

func (m *ComposeManage) logsTab(c *ui.Context, t *ui.Theme, p *Project) {
	ui.Column(c).Grow(1).Children(func() {
		ui.Row(c).Height(38).Padding(6, 14).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("Logs（%d 行）", len(p.Logs))).FontSize(12).Bold()
			ui.Row(c).Grow(1)
			if iconBtn(c, t, trashIcon, "清空日志") {
				p.Logs = nil
				m.store.save()
				m.invalidate()
			}
		})
		ui.Divider(c)
		pane := ui.Scroll(c).Grow(1).Padding(10, 14).Background(ui.RGB(0x1b, 0x1c, 0x22))
		pane.Children(func() {
			if len(p.Logs) == 0 {
				ui.Text(c, "还没有日志。点 Start 或 Save 产生输出。").FontSize(12).TextColor(ui.RGB(0x9a, 0x9a, 0xa0))
				return
			}
			var b strings.Builder
			for _, l := range p.Logs {
				b.WriteString(l.At)
				b.WriteString("  ")
				b.WriteString(l.Text)
				b.WriteString("\n")
			}
			ui.Text(c, b.String()).FontSize(12).Font("monospace").TextColor(ui.RGB(0xdc, 0xdc, 0xe2))
		})
	})
}

// ---- Editor tab ----

func (m *ComposeManage) editorTab(c *ui.Context, t *ui.Theme, p *Project) {
	st := m.editorFor(p)
	// Live dirty state: the buffer differs from the text last saved/loaded.
	cur := st.Buffer.String()
	p.textDirty = cur != p.Text
	ui.Column(c).Grow(1).Children(func() {
		// Toolbar: title + actions (default Buttons).
		ui.Row(c).Padding(8, 14).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "✏ "+p.Name).FontSize(13).Bold()
			ui.Text(c, p.Path).FontSize(10.5).TextColor(t.TextMuted).SingleLine().Grow(1)
			// 取消 discards in-editor changes by reloading from disk. It shows
			// only while there is something to discard.
			if p.textDirty {
				if ui.Button(c, "取消").Background(t.Danger).TextColor(t.AccentText).Clicked() {
					if txt := readText(p.Path); txt != "" {
						p.Text = txt
						m.editors[p.ID] = nil // force rebuild from disk next frame
					} else {
						// no file on disk yet: revert the buffer to the base text
						m.editors[p.ID] = nil
					}
					p.textDirty = false
					m.invalidate()
				}
			}
			// 保存: accent (blue) while there are unsaved changes.
			saved := false
			if p.textDirty {
				saved = ui.PrimaryButton(c, "保存").Clicked()
			} else {
				saved = ui.Button(c, "保存").Clicked()
			}
			if saved {
				// Take the editor's text FIRST, then write it: writing before the
				// sync wrote the stale text and still said "saved".
				if st2, ok := m.editors[p.ID]; ok && st2 != nil && st2.Buffer != nil {
					p.Text = st2.Buffer.String()
				}
				if m.saveProjectText(p) {
					p.textDirty = false
					m.store.save()
				} else {
					m.toast("保存失败")
				}
				m.invalidate()
			}
		})
		// The code editor: line numbers + YAML syntax highlighting (mygo ui/editor).
		editor.View(c, st).Grow(1).FillWidth()
		if p.textDirty {
			ui.Row(c).Padding(4, 14).Background(t.Warning.Alpha(0.10)).Children(func() {
				ui.Text(c, "● 已修改（点保存写回磁盘）").FontSize(10.5).TextColor(t.Warning)
			})
		}
	})
}

// editorFor returns the code-editor state for p, creating it from the file on
// first use (or after a reload).
func (m *ComposeManage) editorFor(p *Project) *editor.State {
	if st, ok := m.editors[p.ID]; ok && st != nil {
		return st
	}
	buf := editor.NewBuffer(p.Text)
	buf.SetLanguage(editor.LanguageNamed("yaml"))
	st := &editor.State{
		Buffer:      buf,
		LineNumbers: editor.LineNumbersOn,
		TabSize:     2,
		Indent:      editor.IndentSpaces,
		Placeholder: "在此编辑 docker-compose.yml",
	}
	m.editors[p.ID] = st
	return st
}

// syncEditor copies the editor buffer back into p.Text and marks it dirty if
// it differs from what is on disk.
func (m *ComposeManage) syncEditor(p *Project) {
	if st, ok := m.editors[p.ID]; ok && st != nil && st.Buffer != nil {
		txt := st.Buffer.String()
		if txt != p.Text {
			p.Text = txt
			p.textDirty = true
		}
	}
}

// ---- Services tab ----

func (m *ComposeManage) servicesTab(c *ui.Context, t *ui.Theme, p *Project) {
	rows := m.serviceRows(p)
	conflicts := conflictKeys(rows)
	running := 0
	for _, r := range rows {
		if r.Running {
			running++
		}
	}
	ui.Column(c).Grow(1).Children(func() {
		ui.Row(c).Padding(8, 14).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, fmt.Sprintf("Running Services（%d）", running)).FontSize(13).Bold()
			ui.Row(c).Grow(1)
			if ui.Button(c, "刷新").Clicked() {
				m.refreshServices(p)
				m.invalidate()
			}
		})
		if len(conflicts) > 0 {
			ui.Row(c).Padding(6, 14).Gap(8).AlignItems(ui.Center).
				Background(t.Warning.Alpha(0.14)).Children(func() {
				ui.Text(c, fmt.Sprintf("⚠ %d 个端口冲突", len(conflicts))).FontSize(11).TextColor(t.Warning)
			})
		}
		ui.Divider(c)
		// The platform table widget with real columns.
		cols := []ui.TableColumn{
			{Title: "Service", Width: 150, Fixed: true},
			{Title: "Status", Width: 100, Fixed: true},
			{Title: "Host", Width: 100, Fixed: true},
			{Title: "Port", Width: 74, Fixed: true},
			{Title: "Container", Width: 90, Fixed: true},
			{Title: "Proto", Width: 62, Fixed: true},
			{Title: "Project", Width: 120, Fixed: true},
			{Title: "操作", Width: 130, Fixed: true},
		}
		// Row click selects a service; the detail (配置/日志) shows below.
		if m.svcSel >= len(rows) {
			m.svcSel = -1
		}
		state := &ui.ListState{Selected: &m.svcSel}
		tbl := ui.Table(c, state, cols, len(rows), func(row, col int) {
			if row < 0 || row >= len(rows) {
				return
			}
			r := rows[row]
			switch col {
			case 0:
				cell := ui.Row(c).Key("svctoggle:" + r.Service).Gap(6).AlignItems(ui.Center)
				cell.Cursor(ui.CursorPointer)
				if cell.Clicked() {
					if m.expandedSvc == r.Service {
						m.expandedSvc = ""
					} else {
						m.expandedSvc = r.Service
					}
					m.invalidate()
				}
				cell.ContextMenu(func(menu *ui.Menu) {
					if menu.Item("打开所在目录").Chosen() {
						m.revealDir(p)
					}
					menu.Separator()
					if r.Running {
						if menu.Item("停止").Chosen() {
							m.serviceAction(p, r.Service, "stop")
						}
					} else {
						if menu.Item("启动").Chosen() {
							m.serviceAction(p, r.Service, "start")
						}
					}
					if menu.Item("重建").Chosen() {
						m.serviceAction(p, r.Service, "rebuild")
					}
					if menu.Item("强制重建").Chosen() {
						m.serviceAction(p, r.Service, "force")
					}
				})
				cell.Children(func() {
					marker := "▸"
					if m.expandedSvc == r.Service {
						marker = "▾"
					}
					ui.Text(c, marker).FontSize(18).TextColor(t.TextMuted)
					ui.Text(c, r.Service).FontSize(12).TextColor(t.Text).SingleLine()
				})
			case 1:
				ui.Text(c, r.Status).FontSize(12).TextColor(t.TextMuted).SingleLine()
			case 2:
				ui.Text(c, r.Host).FontSize(12).TextColor(t.TextMuted).SingleLine()
			case 3:
				col := t.Text
				if r.HostPort() != "" {
					if _, ok := conflicts[r.HostPort()]; ok {
						col = t.Warning
					}
				}
				ui.Text(c, r.Port).FontSize(12).TextColor(col).SingleLine()
			case 4:
				ui.Text(c, r.Target).FontSize(12).TextColor(t.Text).SingleLine()
			case 5:
				ui.Text(c, r.Proto).FontSize(12).TextColor(t.TextMuted).SingleLine()
			case 6:
				ui.Text(c, r.Project).FontSize(12).TextColor(t.TextMuted).SingleLine()
			case 7:
				ui.Row(c).Gap(2).AlignItems(ui.Center).Children(func() {
					if r.Running {
						if iconActionSize(c, t, stopIcon, t.Danger, "停止", 18) {
							m.serviceAction(p, r.Service, "stop")
						}
					} else {
						if iconActionSize(c, t, playIcon, ui.RGB(0x2f, 0xa8, 0x7a), "启动", 12) {
							m.serviceAction(p, r.Service, "start")
						}
					}
					base := t.Text
					if iconAction(c, t, rebuildIcon, base, "重建") {
						m.serviceAction(p, r.Service, "rebuild")
					}
					if iconAction(c, t, forceIcon, base, "强制重建") {
						m.serviceAction(p, r.Service, "force")
					}
					if iconAction(c, t, logIcon, base, "查看日志") {
						m.showServiceLogs(p, r.Service, row)
					}
				})
			}
		})
		// A row click chose a service: expand its detail below.
		if tbl.Changed() && m.svcSel >= 0 && m.svcSel < len(rows) {
			name := rows[m.svcSel].Service
			if m.expandedSvc == name {
				m.expandedSvc = ""
			} else {
				m.expandedSvc = name
			}
			m.invalidate()
		}
		// Table grows when nothing is expanded; when a service panel shows, the
		// table keeps a modest fixed height (scrolling) and the panel fills the
		// rest of the area.
		if m.expandedSvc != "" {
			tbl.Height(180).MinHeight(80)
		} else {
			tbl.Grow(1).MinHeight(80)
		}
		if len(rows) == 0 {
			ui.Text(c, "该项目没有服务。").FontSize(12).TextColor(t.TextMuted).Padding(12, 14)
		}
		// Expanded service panel: fills all the space the table leaves, so the
		// 配置 / 日志 / 命令 tabs each occupy the whole area.
		if m.expandedSvc != "" {
			ui.Divider(c)
			ui.Column(c).Grow(1).FillWidth().Children(func() {
				m.serviceDetail(c, t, p, m.expandedSvc)
			})
		}
	})
}

// serviceDetail draws the expanded config of one service and its actions:
// stop / start / rebuild / force-recreate.
// panelHeightDefault is the starting height of the expanded service panel.
const panelHeightDefault = 230

// panelHeight is the current panel height, defaulted and clamped.
func (m *ComposeManage) panelHeight() float32 {
	h := m.store.St.SvcPanelHeight
	if h <= 0 {
		h = panelHeightDefault
	}
	return clampPanel(h)
}

func clampPanel(h float32) float32 {
	if h < 120 {
		return 120
	}
	if h > 700 {
		return 700
	}
	return h
}

// setPanelHeight stores a new panel height (clamped) and persists it.
func (m *ComposeManage) setPanelHeight(h float32) {
	m.store.St.SvcPanelHeight = clampPanel(h)
	m.store.save()
}

func (m *ComposeManage) serviceDetail(c *ui.Context, t *ui.Theme, p *Project, svcName string) {
	svc := findService(p, svcName)
	ui.Column(c).Fill().Background(t.Surface).Border(1, t.Border).Children(func() {
		// Header: name + tabs (配置 / 命令) + 收起. The header keeps its own
		// inset because the terminal below it is flush with the panel.
		ui.Row(c).Padding(10, 14).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, svcName).FontSize(13).Bold()
			idx := m.svcDetailTab
			tabs := ui.Tabs(c, &idx, "配置", "命令")
			if tabs.Changed() {
				m.svcDetailTab = idx
				m.invalidate()
			}
			ui.Row(c).Grow(1)
			if m.svcDetailTab == 1 {
				if iconAction(c, t, stopIcon, t.Danger, "终止当前命令（Ctrl+C）") {
					m.terminateTerm(p)
				}
			}
			if ui.Button(c, "收起").Clicked() {
				m.expandedSvc = ""
				m.invalidate()
			}
		})
		if m.svcDetailTab == 1 {
			// The 命令 tab is a terminal: it fills the panel edge to edge, so
			// only the panel's own border frames it.
			m.commandTab(c, t, p, svcName)
			return
		}
		ui.Divider(c)
		if svc == nil {
			ui.Text(c, "（服务解析失败）").FontSize(11).TextColor(t.TextMuted)
			return
		}
		ui.Scroll(c).Grow(1).FillWidth().Padding(10, 14).Children(func() {
			ui.Column(c).Gap(4).Children(func() {
				m.serviceConfigKV(c, t, svc)
			})
		})
	})
}

// serviceConfigKV draws the config rows of a service.
func (m *ComposeManage) serviceConfigKV(c *ui.Context, t *ui.Theme, svc *Svc) {
	kv := func(k, v string) {
		if v == "" {
			return
		}
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, k).FontSize(11).TextColor(t.TextMuted).Width(110)
			ui.Text(c, v).FontSize(11.5).Font("monospace").SingleLine().Grow(1).Tooltip(v)
		})
	}
	kv("镜像", svc.Image)
	kv("容器名", svc.Container)
	kv("重启策略", svc.Restart)
	if len(svc.Ports) > 0 {
		kv("端口", strings.Join(svc.Ports, ", "))
	}
	if len(svc.Volumes) > 0 {
		kv("卷", strings.Join(svc.Volumes, ", "))
	}
	if len(svc.Commands) > 0 {
		var cmds []string
		for _, cl := range svc.Commands {
			mark := ""
			if cl.Commented {
				mark = "# "
			}
			cmds = append(cmds, mark+cl.Text)
		}
		kv("command", strings.Join(cmds, "  |  "))
	}
	if len(svc.Env) > 0 {
		var envs []string
		for _, e := range svc.Env {
			envs = append(envs, e.Key+"="+e.Value)
		}
		kv("environment", strings.Join(envs, ", "))
	}
}

// serviceLogs shows this project's log lines that mention svcName.
// commandTab shows the 命令 terminal for a service: an editable command that
// runs in the compose file's folder, plus its transcript. 重建/强制重建 fill it
// in and run it automatically.
func (m *ComposeManage) commandTab(c *ui.Context, t *ui.Theme, p *Project, svcName string) {
	if termAvailable() && !m.opts.NoDocker {
		m.ptyTerminal(c, t, p)
		return
	}
	m.commandTabPlain(c, t, p, svcName)
}

// ptyTerminal draws the interactive PTY terminal and routes keys to it.
func (m *ComposeManage) ptyTerminal(c *ui.Context, t *ui.Theme, p *Project) {
	// The panel's real height is whatever the table leaves, not the stored
	// drag height, so the emulator is fitted to the drawn box in paintTerminal.
	tm := m.ensureTerm(p, 100, 24)
	bg := ui.RGB(0x14, 0x15, 0x1a)
	fg := ui.RGB(0xd0, 0xd0, 0xd6)
	dim := ui.RGB(0x80, 0x80, 0x88)
	cursorColor := ui.RGB(0xe8, 0xe8, 0xec)

	// Key sink: a real (invisible) text field that holds keyboard focus and
	// forwards keys to the PTY; special keys come through HandleInput.
	sink, ok := m.termSink[p.ID]
	if !ok {
		sink = &termSinkState{}
		m.termSink[p.ID] = sink
	}
	if tm != nil && sink.buf != "" {
		tm.typeLine(sink.buf)
		tm.write(sink.buf)
		sink.buf = ""
		m.invalidate()
	}

	ui.Column(c).Grow(1).FillWidth().Children(func() {
		box := ui.Box(c).Grow(1).FillWidth().Background(bg).Cursor(ui.CursorText)
		box.Draw(func(pt *ui.Painter, r ui.Rect) {
			m.paintTerminal(pt, r, tm, t, bg, fg, dim, cursorColor)
		})
		if box.Clicked() {
			if sk, ok := m.termSink[p.ID]; ok {
				sk.focusReq = true
			}
		}
		box.ContextMenu(func(menu *ui.Menu) {
			if tm == nil {
				return
			}
			if menu.Item("复制").Chosen() {
				m.copyTermSelection(tm)
			}
			if menu.Item("全选").Chosen() {
				tm.selectAll()
				m.invalidate()
			}
			if menu.Item("粘贴").Chosen() {
				tm.paste(mygo.Clipboard.ReadText())
				m.invalidate()
			}
			menu.Separator()
			if menu.Item("清屏").Chosen() {
				tm.clearScreen()
				m.invalidate()
			}
		})
		box.HandleInput(func(ev ui.InputEvent) bool {
			if tm == nil {
				return false
			}
			switch ev.Kind {
			case ui.InputScroll:
				if ev.DY == 0 {
					return false
				}
				step := int(ev.DY / 20)
				if step == 0 {
					if ev.DY > 0 {
						step = 1
					} else {
						step = -1
					}
				}
				// Wheel down (positive DY) moves toward the live screen.
				if tm.scroll(-step) {
					m.invalidate()
				}
				return true
			case ui.InputPointerDown:
				if ev.Button != 0 {
					return false
				}
				if sk, ok := m.termSink[p.ID]; ok {
					sk.focusReq = true
				}
				tm.startSelection(tm.cellAt(ev.X, ev.Y), ev.Clicks)
				m.invalidate()
				return true
			case ui.InputPointerMove:
				// Only a held primary button drags; hover moves must not grow
				// the selection.
				if ev.Button != 0 {
					return true
				}
				if tm.dragTo(tm.cellAt(ev.X, ev.Y)) {
					m.invalidate()
				}
				return true
			case ui.InputPointerUp:
				if ev.Button != 0 {
					return false
				}
				tm.endSelection()
				m.invalidate()
				return true
			}
			return false
		})
		box.Children(func() {

			in := ui.TextInput(c, &sink.buf).Font("monospace").FillWidth().Opacity(0)
			in.Height(1)
			if sink.focusReq || !sink.focusedOnce {
				in.Focus()
				sink.focusReq = false
				sink.focusedOnce = true
			}
			if in.Focused() {
				sink.hasFocus = true
			}
			in.HandleInput(func(ev ui.InputEvent) bool {
				if tm == nil {
					return false
				}
				// Edit-menu commands and the copy/paste shortcuts. Ctrl+C stays the
				// interrupt byte below; only Super+C (or Ctrl+Shift+C off macOS) copies.
				if ev.Kind == ui.InputCommand {
					switch ev.Text {
					case "copy":
						m.copyTermSelection(tm)
						return true
					case "paste":
						tm.paste(mygo.Clipboard.ReadText())
						m.invalidate()
						return true
					case "selectAll":
						tm.selectAll()
						m.invalidate()
						return true
					}
					return false
				}
				if ev.Kind != ui.InputKeyDown {
					return false
				}
				if (ev.Mods&ui.Super != 0 || (ev.Mods&ui.Ctrl != 0 && ev.Mods&ui.Shift != 0)) && ev.Key == ui.KeyC {
					m.copyTermSelection(tm)
					return true
				}
				// Ctrl+C copies when something is selected, and stays the
				// interrupt (SIGINT) when nothing is: the way a terminal with
				// "copy on selection" behaves.
				if ev.Mods&ui.Ctrl != 0 && ev.Mods&ui.Shift == 0 && ev.Key == ui.KeyC && tm.hasSelection() {
					m.copyTermSelection(tm)
					return true
				}
				// Platform conventions (Shift+PageUp/Down, macOS Option+arrows).
				if m.handleTermPlatformKey(tm, ev) {
					return true
				}
				if (ev.Mods&ui.Super != 0 || (ev.Mods&ui.Ctrl != 0 && ev.Mods&ui.Shift != 0)) && ev.Key == ui.KeyV {
					tm.paste(mygo.Clipboard.ReadText())
					m.invalidate()
					return true
				}
				// Ctrl+letter -> control byte (Ctrl+C = SIGINT, Ctrl+D = EOF, …).
				// The text field would otherwise take Ctrl+C as copy.
				if ev.Mods&ui.Ctrl != 0 {
					if b := ctrlByte(ev.Key); b != 0 {
						tm.write(string([]byte{b}))
						tm.clearLine()
						tm.setStreaming(false)
						tm.bottom()
						m.invalidate()
						return true
					}
				}
				tm.bottom() // any key returns to the live screen
				ss3 := tm.appCursorKeys()
				arrow := func(final rune) string {
					if ss3 {
						return "\x1bO" + string(final)
					}
					return "\x1b[" + string(final)
				}
				var seq string
				switch ev.Key {
				case ui.KeyEnter:
					// A log follow swallows the line typed into it; end it first and
					// then run what the user wrote instead of sending a bare newline.
					if tm.submitLine() {
						m.invalidate()
						return true
					}
					seq = "\r"
				case ui.KeyBackspace:
					tm.backspaceLine()
					seq = "\x7f"
				case ui.KeyTab:
					seq = "\t"
				case ui.KeyEscape:
					seq = "\x1b"
				case ui.KeyUp:
					seq = arrow('A')
				case ui.KeyDown:
					seq = arrow('B')
				case ui.KeyRight:
					seq = arrow('C')
				case ui.KeyLeft:
					seq = arrow('D')
				case ui.KeyHome:
					seq = arrow('H')
				case ui.KeyEnd:
					seq = arrow('F')
				case ui.KeyPageUp:
					seq = "\x1b[5~"
				case ui.KeyPageDown:
					seq = "\x1b[6~"
				case ui.KeyDelete:
					seq = "\x1b[3~"
				case ui.KeyInsert:
					seq = "\x1b[2~"
				default:
					return false
				}
				tm.write(seq)
				m.invalidate()
				return true
			})
		})
	})
}

// Terminal metrics: one monospace cell is termFontSize tall by termCellH, so the
// painter and the pointer hit-testing agree on where a column is.
const (
	termFontSize float32 = 12
	termPadX     float32 = 8
	termPadY     float32 = 6
	termLineH    float32 = termFontSize * 1.4
)

var (
	termSelColor  = ui.RGBA(0x35, 0x5a, 0x8c, 255)
	termHintColor = ui.RGBA(0x2a, 0x2c, 0x36, 255)
)

// paintTerminal draws the emulator's visible rows, the selection, a blinking
// bar cursor and a short notice. Painting runs in the element's Draw, so
// p.After requests the next frame without rebuilding the view.
func (m *ComposeManage) paintTerminal(pt *ui.Painter, r ui.Rect, tm *term, t *ui.Theme, bg, fg, dim, cursorColor ui.Color) {
	size := termFontSize
	padX, padY, lineH := termPadX, termPadY, termLineH
	pt.Fill(r, bg, 0)
	if tm == nil {
		pt.Text(r.X+padX, r.Y+padY, "PTY 不可用", size, dim)
		return
	}
	fgDef := [3]uint8{0xd0, 0xd0, 0xd6}
	bgDef := [3]uint8{0x14, 0x15, 0x1a}
	maxLines := int((r.H - padY*2) / lineH)
	if maxLines < 1 {
		maxLines = 1
	}
	// Width of one glyph, which the pointer's column comes from too.
	cw, _ := pt.MeasureText(1e6, ui.Span{Text: "M", Font: "monospace", Size: size})
	measure := func(row vt.Row, n int) float32 {
		if n <= 0 {
			return 0
		}
		w, _ := pt.MeasureText(1e6, ui.Span{Text: vtRowPrefix(row, n), Font: "monospace", Size: size})
		return w
	}
	// Fit the emulator to the box that is actually drawn: the 命令 tab fills
	// whatever the table leaves, a height the stored panel size does not know.
	// Sizing it from that stored height used to push the newest line past the
	// bottom edge, so the line being typed was the one that vanished.
	if cw > 0 {
		fitCols := int((r.W - padX*2) / cw)
		fitRows := int((r.H - padY*2) / lineH)
		if fitCols >= 20 && fitRows >= 4 {
			tm.resize(fitCols, fitRows)
		}
	}
	tm.mu.Lock()
	tm.cellW = cw
	cols, rows := tm.vt.Size()
	cur := tm.vt.Cursor()
	off := tm.vt.ViewOffset()
	selOn := tm.selOn
	sa, sf := tm.selAnchor, tm.selFocus
	if selOn && (sf.Row < sa.Row || (sf.Row == sa.Row && sf.Column < sa.Column)) {
		sa, sf = sf, sa
	}
	y := r.Y + padY
	for i := 0; i < rows && i < maxLines; i++ {
		row := tm.vt.Row(i)
		if selOn && i >= sa.Row && i <= sf.Row {
			from, to := 0, cols-1
			if i == sa.Row {
				from = sa.Column
			}
			if i == sf.Row {
				to = sf.Column
			}
			if to >= from {
				x0 := padX + measure(row, from)
				x1 := padX + measure(row, to+1)
				if x1 > x0 {
					pt.Fill(ui.Rect{X: r.X + x0, Y: y, W: x1 - x0, H: lineH}, termSelColor, 0)
				}
			}
		}
		if spans := vtRowSpans(row, cols, size, fgDef, bgDef); len(spans) > 0 {
			pt.RichText(r.X+padX, y, r.W-padX*2, spans...)
		}
		y += lineH
	}
	// Blinking bar cursor, only when not scrolled back. Its x is measured from
	// the glyphs the row actually drew, so it never drifts by a character.
	if cur.Visible && off == 0 && cur.Y < maxLines {
		cy := r.Y + padY + float32(cur.Y)*lineH
		cx := r.X + padX + measure(tm.vt.Row(cur.Y), cur.X)
		if cur.Steady || (pt.Now().UnixMilli()/530)%2 == 0 {
			pt.Fill(ui.Rect{X: cx, Y: cy + 1.5, W: 1.6, H: lineH - 3}, cursorColor, 0)
		}
	}
	hint := ""
	if tm.hint != "" && time.Now().Before(tm.hintUntil) {
		hint = tm.hint
	}
	tm.mu.Unlock()
	if hint != "" {
		w, _ := pt.MeasureText(1e6, ui.Span{Text: hint, Font: "monospace", Size: size - 1})
		bx := r.X + r.W - w - 24
		pt.Fill(ui.Rect{X: bx, Y: r.Y + 6, W: w + 16, H: lineH + 4}, termHintColor, 6)
		pt.Text(bx+8, r.Y+9, hint, size-1, cursorColor)
		pt.After(140 * time.Millisecond)
	}
	if off > 0 {
		pt.Text(r.X+r.W-60, r.Y+4, "↑ 回看中（滚轮回底）", size-2, dim)
	} else if hint == "" {
		pt.After(260 * time.Millisecond) // keep the caret blinking
	}
}

// showServiceLogs opens the 命令 tab for a service and runs `docker logs -f
// --tail 10 <container>` in the PTY, so the log streams in the terminal.
func (m *ComposeManage) showServiceLogs(p *Project, svc string, row int) {
	m.expandedSvc = svc
	m.svcSel = row
	m.svcDetailTab = 1 // 命令
	container := svc
	if s := findService(p, svc); s != nil && trim(s.Container) != "" {
		container = s.Container
	}
	cmd := "docker logs -f --tail 10 " + container
	m.cmdDraft = cmd
	if tm := m.ensureTerm(p, 100, 24); tm != nil {
		tm.run(cmd)
	} else if m.opts.NoDocker {
		m.appendCmd(p, "$ "+cmd, false)
		m.appendCmd(p, "✔ （模拟）日志", false)
	}
	m.invalidate()
}

// handleTermPlatformKey applies the two conventions motty's workbench layers
// on top of the protocol, and reports whether it took the key:
//   - Shift+PageUp/PageDown scrolls the view back a page, unless the alternate
//     screen is showing (a full-screen program owns its own paging).
//   - On macOS Option+←/→ sends the word-movement escapes, when the shell
//     negotiated no keyboard mode and is not full screen. Alt must be the only
//     modifier: Shift+Option is "select a word", a different intent.
func (m *ComposeManage) handleTermPlatformKey(tm *term, ev ui.InputEvent) bool {
	if tm == nil || ev.Kind != ui.InputKeyDown {
		return false
	}
	modes := tm.modes()
	if ev.Mods&ui.Shift != 0 && ev.Mods&ui.Super == 0 && !modes.AltScreen {
		_, rows := tm.size()
		switch ev.Key {
		case ui.KeyPageUp:
			tm.scroll(rows - 1)
			m.invalidate()
			return true
		case ui.KeyPageDown:
			tm.scroll(-(rows - 1))
			m.invalidate()
			return true
		}
	}
	if runtime.GOOS == "darwin" && ev.Mods == ui.Alt && tm.keyboardFlags() == 0 && !modes.AltScreen {
		switch ev.Key {
		case ui.KeyLeft:
			tm.write("\x1bb")
			m.invalidate()
			return true
		case ui.KeyRight:
			tm.write("\x1bf")
			m.invalidate()
			return true
		}
	}
	return false
}

// composeUpCommand is the command the 重建 buttons type into the terminal.
func (m *ComposeManage) composeUpCommand(p *Project, force bool) string {
	bin := filepath.Base(m.composeBin())
	if force {
		return bin + " -p " + p.ComposeName() + " up --force-recreate"
	}
	return bin + " -p " + p.ComposeName() + " up -d"
}

// focusServiceCommand opens a service's 命令 tab and selects its row, so a
// command run from the 操作 column is visible even when the panel was closed or
// showed another service.
func (m *ComposeManage) focusServiceCommand(p *Project, svc string) {
	m.tab = "services"
	m.expandedSvc = svc
	m.svcDetailTab = 1
	m.svcSel = -1
	for i, r := range m.serviceRows(p) {
		if r.Service == svc {
			m.svcSel = i
			break
		}
	}
}

// serviceAction runs a single-service docker compose action, or simulates it
// when docker is unavailable.
func (m *ComposeManage) serviceAction(p *Project, svc, action string) {
	real := m.useRealDocker()
	container := svc
	if s := findService(p, svc); s != nil && strings.TrimSpace(s.Container) != "" {
		container = s.Container
	}

	// 重建 / 强制重建 run through the 命令 tab: build the command, activate the
	// tab, and execute it in the compose folder.
	if action == "rebuild" || action == "force" {
		cmdStr := m.composeUpCommand(p, action == "force")
		m.cmdDraft = cmdStr
		m.focusServiceCommand(p, svc)
		if termAvailable() && !m.opts.NoDocker {
			// Type it into the live PTY shell (real, colored output).
			if tm := m.ensureTerm(p, 100, 24); tm != nil {
				tm.run(cmdStr)
			}
		} else if real {
			m.runShell(p, cmdStr)
		} else {
			m.runShellSim(p, cmdStr, "重建")
		}
		p.LiveSvcs = addStringUnique(p.LiveSvcs, svc)
		p.Running = true
		m.store.save()
		m.invalidate()
		return
	}

	// 启动 / 停止 are commands too: they run in the 命令 tab's shell, so a click
	// opens that panel and the user sees what ran, exactly like 重建.
	bin := m.dockerBin()
	label, sub := "停止", "stop"
	if action == "start" {
		label, sub = "启动", "start"
	}
	cmdStr := filepath.Base(bin) + " " + sub + " " + container
	m.focusServiceCommand(p, svc)
	m.cmdDraft = cmdStr
	if termAvailable() && !m.opts.NoDocker {
		if tm := m.ensureTerm(p, 100, 24); tm != nil {
			tm.run(cmdStr)
		}
	} else if real {
		m.runShell(p, cmdStr)
	} else {
		m.runShellSim(p, cmdStr, label)
	}
	switch action {
	case "stop":
		p.LiveSvcs = removeString(p.LiveSvcs, svc)
		if len(p.LiveSvcs) == 0 {
			p.Running = false
		}
	default:
		p.LiveSvcs = addStringUnique(p.LiveSvcs, svc)
		p.Running = true
	}
	m.store.save()
	m.invalidate()
}

// runShellSim records a simulated command + its pretend output in the 命令 tab.
func (m *ComposeManage) runShellSim(p *Project, cmdStr, label string) {
	now := stamp()
	p.CmdLog = append(p.CmdLog,
		LogLine{At: now, Text: "$ " + cmdStr},
		LogLine{At: now, Text: "✔ " + label + "（模拟，未检测到 docker）"},
	)
	m.store.save()
	m.invalidate()
}

func removeString(ss []string, s string) []string {
	out := ss[:0]
	for _, x := range ss {
		if x != s {
			out = append(out, x)
		}
	}
	return out
}

func addStringUnique(ss []string, s string) []string {
	for _, x := range ss {
		if x == s {
			return ss
		}
	}
	return append(ss, s)
}

// HostPort is the host:port key of a row for conflict detection.
func (r ServiceRow) HostPort() string {
	if r.Port == "" {
		return ""
	}
	return r.Host + ":" + r.Port + "/" + r.Proto
}

// serviceRows builds the service table for one project.
func (m *ComposeManage) serviceRows(p *Project) []ServiceRow {
	svcs := parseServices(p.Text)
	live := map[string]bool{}
	for _, s := range p.LiveSvcs {
		live[s] = true
	}
	var rows []ServiceRow
	for _, s := range svcs {
		host, port, target, proto := "", "", "", "tcp"
		if len(s.Ports) > 0 {
			h, hp, tg, pr := parseBinding(s.Ports[0])
			host, port, target, proto = h, hp, tg, pr
			if host == "" {
				host = "0.0.0.0"
			}
		}
		status := "Stopped"
		if live[s.Name] || (p.Running && len(p.LiveSvcs) == 0) {
			status = "Running"
		}
		rows = append(rows, ServiceRow{
			Service: s.Name, Status: status, Host: host, Port: port, Target: target,
			Proto: proto, Project: p.DisplayName(), FileID: p.ID,
			Running: status == "Running",
		})
	}
	return rows
}

// queryLiveServices asks docker which of the project's service containers are
// actually running (by container name or service name). Returns the matching
// service names.
func (m *ComposeManage) queryLiveServices(p *Project) []string {
	if m.opts.NoDocker || !m.useRealDocker() {
		return nil
	}
	out, _, ok := m.runCmd(m.dockerBin(), "", "ps", "--format", "{{.Names}}")
	if !ok {
		return nil
	}
	running := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		if n := trim(line); n != "" {
			running[n] = true
		}
	}
	var live []string
	for _, sv := range parseServices(p.Text) {
		name := sv.Name
		if trim(sv.Container) != "" {
			name = sv.Container
		}
		if running[name] || running[sv.Name] {
			live = append(live, sv.Name)
		}
	}
	return live
}

// refreshAllLive re-queries docker for every project's live services.
func (m *ComposeManage) refreshAllLive() {
	for _, p := range m.store.St.Projects {
		p.LiveSvcs = m.queryLiveServices(p)
		p.Running = len(p.LiveSvcs) > 0
	}
	m.store.save()
}

func (m *ComposeManage) refreshServices(p *Project) {
	p.Services = declaredServices(p.Text)
	p.LiveSvcs = m.queryLiveServices(p)
	p.Running = len(p.LiveSvcs) > 0
	m.store.save()
}

// conflictKeys returns the host:port/proto keys used by more than one distinct
// service across all projects.
func conflictKeys(rows []ServiceRow) map[string]int {
	owners := map[string]map[string]bool{}
	for _, r := range rows {
		k := r.HostPort()
		if k == "" {
			continue
		}
		if owners[k] == nil {
			owners[k] = map[string]bool{}
		}
		owners[k][r.Service] = true
	}
	out := map[string]int{}
	for k, svcs := range owners {
		if len(svcs) > 1 {
			out[k] = len(svcs)
		}
	}
	return out
}

// ---- actions ----

// addFile opens a file chooser for one docker-compose.yml.
func (m *ComposeManage) addFile() {
	paths, err := dialogOpen(m.opts.Win, "选择 docker-compose 文件", m.selectedDir())
	if err != nil {
		m.toast("打开文件对话框失败：" + err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	m.addProjectPath(paths[0])
	m.invalidate()
}

// addFolder opens a folder chooser and scans it for compose projects.
func (m *ComposeManage) addFolder() {
	dirs, err := dialogOpenDir(m.opts.Win, "选择 Compose 文件夹", m.selectedDir())
	if err != nil {
		m.toast("打开文件夹对话框失败：" + err.Error())
		return
	}
	if len(dirs) == 0 {
		return
	}
	m.importFolder(dirs[0])
	m.invalidate()
}

func (m *ComposeManage) addProjectPath(path string) {
	for _, p := range m.store.St.Projects {
		if p.Path == path {
			m.store.St.Selected = p.ID
			m.store.save()
			return
		}
	}
	name := strings.TrimSuffix(lastComponent(path), extOf(path))
	if name == "docker-compose" || name == "compose" {
		name = lastComponent(dirOf(path))
	}
	p := &Project{
		ID: projectID(path), Path: path, Name: name,
		Text: readText(path),
	}
	if p.Text == "" {
		p.Text = "services:\n  " + name + ":\n    image: busybox\n"
	}
	p.Services = declaredServices(p.Text)
	m.store.St.Projects = append(m.store.St.Projects, p)
	m.store.St.Selected = p.ID
	m.store.save()
}

func (m *ComposeManage) scan() {
	root := m.setting("rootDirs", "/Users/a1/Desktop/qy/soft/docker")
	m.importFolder(root)
	m.refreshAllLive()
	m.reloadChanged()
	m.invalidate()
}

// reloadChanged re-reads every project's compose file from disk and reloads the
// ones that changed (services re-parsed, editor rebuilt). Unsaved edits in the
// editor are kept: a project whose buffer is dirty on disk-vs-buffer is treated
// as changed only when the file itself differs from what the editor holds.
func (m *ComposeManage) reloadChanged() int {
	n := 0
	for _, p := range m.store.St.Projects {
		disk := readText(p.Path)
		if disk == "" {
			continue
		}
		// What the project currently holds: pending edits win over the cached text.
		current := p.Text
		if st, ok := m.editors[p.ID]; ok && st != nil && st.Buffer != nil {
			current = st.Buffer.String()
		}
		if disk == current {
			continue
		}
		// File changed on disk: adopt it, re-parse, and drop the editor cache so
		// the code editor rebuilds from the new text next frame.
		p.Text = disk
		p.Services = declaredServices(disk)
		p.textDirty = false
		delete(m.editors, p.ID)
		n++
	}
	if n > 0 {
		m.store.save()
	}
	return n
}

// importFolder imports every compose file directly under dir, and one level of
// sub-directories (the common "one folder per project" layout). It returns how
// many new projects were added. A compose file right in dir is imported too.
func (m *ComposeManage) importFolder(dir string) int {
	added := 0
	before := func() int { return len(m.store.St.Projects) }
	tryFile := func(d string) bool {
		for _, fn := range []string{"docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml"} {
			if fileExists(d + "/" + fn) {
				b := before()
				m.addProjectPath(d + "/" + fn)
				if len(m.store.St.Projects) > b {
					added++
				}
				return true
			}
		}
		return false
	}
	// A compose file in the chosen folder itself.
	tryFile(dir)
	// Sub-folders, one level.
	if entries, err := osReadDir(dir); err == nil {
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			tryFile(dir + "/" + e.Name())
		}
	}
	return added
}

func (m *ComposeManage) rename(p *Project) {
	if p.Custom == "" {
		p.Custom = p.DisplayName() + " *"
	} else {
		p.Custom = ""
	}
	m.store.save()
	m.invalidate()
}

func (m *ComposeManage) remove(p *Project) {
	out := m.store.St.Projects[:0]
	for _, q := range m.store.St.Projects {
		if q.ID != p.ID {
			out = append(out, q)
		}
	}
	m.store.St.Projects = out
	if m.store.St.Selected == p.ID {
		m.store.St.Selected = ""
		if len(out) > 0 {
			m.store.St.Selected = out[0].ID
		}
	}
	m.store.save()
	m.invalidate()
}

func (m *ComposeManage) selectedDir() string {
	if p := m.selected(); p != nil {
		return p.Dir()
	}
	return ""
}

// commandTabPlain is the fallback terminal (Windows/browser or NoDocker): a
// simple line runner with a prompt input.
func (m *ComposeManage) commandTabPlain(c *ui.Context, t *ui.Theme, p *Project, svcName string) {
	bg := ui.RGB(0x1b, 0x1c, 0x22)
	dim := ui.RGB(0x9a, 0x9a, 0xa0)
	fg := ui.RGB(0xdc, 0xdc, 0xe2)
	ui.Column(c).Grow(1).FillWidth().Background(bg).Children(func() {
		ui.Scroll(c).Grow(1).Padding(8, 12).Children(func() {
			ui.Column(c).Gap(1).AlignItems(ui.Stretch).Children(func() {
				if len(p.CmdLog) == 0 {
					ui.Text(c, "在 "+p.Dir()+" 下执行命令。").FontSize(11.5).Font("monospace").TextColor(dim)
					return
				}
				for _, l := range p.CmdLog {
					col := fg
					if l.Error {
						col = ui.RGB(0xe0, 0x6c, 0x6c)
					}
					ui.Text(c, l.Text).FontSize(11.5).Font("monospace").TextColor(col)
				}
			})
		})
		ui.Row(c).Padding(6, 10).Gap(6).AlignItems(ui.Center).
			Background(ui.RGB(0x24, 0x25, 0x2c)).Children(func() {
			ui.Text(c, "$").FontSize(12).Font("monospace").TextColor(ui.RGB(0x7d, 0xc5, 0xeb))
			draft := m.cmdDraft
			in := ui.TextInput(c, &draft).Font("monospace").Grow(1)
			if draft != m.cmdDraft {
				m.cmdDraft = draft
			}
			if in.Submitted() || ui.Button(c, "执行").Clicked() {
				if cmd := strings.TrimSpace(m.cmdDraft); cmd != "" {
					m.runShell(p, cmd)
				}
			}
		})
	})
}

// runShell runs a shell command in the project directory (non-PTY fallback).
func (m *ComposeManage) runShell(p *Project, cmdStr string) {
	if m.opts.NoDocker {
		m.appendCmd(p, "$ "+cmdStr, false)
		m.appendCmd(p, "✔ （模拟）", false)
		m.invalidate()
		return
	}
	m.appendCmd(p, "$ "+cmdStr, false)
	out, errs, _ := m.runCmd("/bin/sh", p.Dir(), "-c", cmdStr)
	for _, l := range strings.Split(out, "\n") {
		if trim(l) != "" {
			m.appendCmd(p, l, false)
		}
	}
	for _, l := range strings.Split(errs, "\n") {
		if trim(l) != "" {
			m.appendCmd(p, l, true)
		}
	}
	m.store.save()
	m.invalidate()
}

// terminateTerm sends Ctrl+C (SIGINT) to the project's shell, ending a running
// command such as `docker logs -f`.
func (m *ComposeManage) terminateTerm(p *Project) {
	if m.opts.NoDocker {
		m.appendCmd(p, "^C（模拟）", false)
		m.invalidate()
		return
	}
	if tm := m.ensureTerm(p, 100, 24); tm != nil {
		tm.clearLine()
		tm.setStreaming(false)
		tm.write("\x03")
	}
	m.invalidate()
}

// copyTermSelection puts the terminal's selection on the clipboard and shows a
// short notice saying what happened.
func (m *ComposeManage) copyTermSelection(tm *term) {
	txt := tm.selectedText()
	if txt == "" {
		tm.setHint("没有选中内容")
	} else {
		mygo.Clipboard.WriteText(txt)
		tm.setHint(fmt.Sprintf("已复制 %d 个字符", utf8.RuneCountInString(txt)))
	}
	m.invalidate()
}

// ctrlByte maps a Ctrl+letter key to its ASCII control byte, 0 for none.
func ctrlByte(k ui.Key) byte {
	switch k {
	case ui.KeyA:
		return 0x01
	case ui.KeyB:
		return 0x02
	case ui.KeyC:
		return 0x03
	case ui.KeyD:
		return 0x04
	case ui.KeyE:
		return 0x05
	case ui.KeyF:
		return 0x06
	case ui.KeyG:
		return 0x07
	case ui.KeyK:
		return 0x0b
	case ui.KeyL:
		return 0x0c
	case ui.KeyN:
		return 0x0e
	case ui.KeyP:
		return 0x10
	case ui.KeyR:
		return 0x12
	case ui.KeyU:
		return 0x15
	case ui.KeyV:
		return 0x16
	case ui.KeyW:
		return 0x17
	case ui.KeyX:
		return 0x18
	case ui.KeyY:
		return 0x19
	case ui.KeyZ:
		return 0x1a
	}
	return 0
}
