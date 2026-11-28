package switchHost

// The native UI — adapted from SwitchHosts-mygo internal/uiapp. Every widget is
// a MyGo element built in Go each frame; the hosts editor is ui/editor.

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"

	"toolbox/plugin"
)

// View builds one frame of the whole plugin.
func (m *SwitchHost) View(c *ui.Context, h *plugin.Host) ui.Element {
	app := m.app()
	app.host = h
	// The appearance is applied to the whole app by SetTheme when the
	// preferences are saved (see applyTheme), not patched here per frame: a
	// theme set mid-build left the rail and the traffic lights behind.
	t := c.Theme()

	// ⌘S / Ctrl+S saves the current entry and automatically applies it.
	c.OnShortcut(ui.Cmd, ui.KeyS, app.Save)

	if app.notice != "" {
		msg := app.notice
		app.notice = ""
		c.Toast(msg)
	}

	// An external edit to the system hosts file (since our last apply) is
	// surfaced once as a toast, replacing the old bottom status bar.
	if !app.svc.IsApplied() {
		if !app.externalWarned {
			app.externalWarned = true
			c.Toast("检测到外部修改：系统 hosts 已被其他程序改动")
		}
	} else {
		app.externalWarned = false
	}

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		app.toolbar(c, t)
		ui.Split(c, &app.sidebarWidth, func() {
			app.sidebar(c, t)
		}, func() {
			app.mainPane(c, t)
		}).Grow(1).FillWidth()
	})
	app.overlays(c, t)
	return ui.Element{}
}

// ---------------------------------------------------------------------------
// App state
// ---------------------------------------------------------------------------

type App struct {
	plugin *SwitchHost
	svc    *Service
	host   *plugin.Host
	win    *mygo.Window

	tree        []*Node
	cfg         Config
	selected    string
	status      statusLine
	notice      string
	busy        int
	appearance  string
	themeBefore string // the saved appearance, to go back on 取消

	sidebarWidth float32
	treeSearch   string
	// entryTexts caches the lowercased content of every entry so the sidebar
	// search can match IPs and domains, not just titles. It is rebuilt when
	// the query changes and dropped whenever the tree or an entry changes.
	entryTexts    map[string]string
	entryTextsFor string

	editor    *editor.State
	editorID  string
	editorErr string

	showPrefs bool
	showAbout bool
	nodeForm  *nodeForm
	prefs     prefsForm

	confirmOpen    bool
	confirmTitle   string
	confirmMessage string
	confirmOK      string
	confirmAction  func()
	externalWarned bool // the external-edit toast has been shown for this state
	// silentOn caches whether the password-free apply helper is installed, so
	// the preferences page does not shell out to sudo every frame.
	silentOn *bool
}

type statusLine struct {
	text string
	raw  bool
}

type nodeForm struct {
	editing    bool
	id         string
	parentID   string
	title      string
	kind       int // 0 local, 1 remote, 2 folder, 3 group
	sourceKind int // 0 URL, 1 domains
	url        string
	domains    string
	interval   string
	folderMode string
	include    string
	err        string
}

type prefsForm struct {
	writeMode         string
	theme             string
	choiceMode        string
	dnsProvider       string
	cmd               string
	removeDuplicates  bool
	refreshOnStartup  bool
	switchAllChildren bool
	err               string
}

// app returns the per-plugin UI state, creating it on first use.
func (m *SwitchHost) app() *App {
	if m.uiState == nil {
		m.uiState = &App{
			plugin:       m,
			svc:          m.svc,
			win:          m.opts.Win,
			sidebarWidth: 264,
			status:       statusLine{text: "就绪"},
		}
		m.uiState.reload()
	}
	if m.uiState.win == nil && m.opts.Win != nil {
		m.uiState.win = m.opts.Win
	}
	return m.uiState
}

func (a *App) reload() {
	a.entryTexts = nil
	a.tree = a.svc.Tree()
	a.cfg = a.svc.Config()
	a.appearance = a.cfg.Theme
	if a.selected == "" || FindNode(a.tree, a.selected) == nil {
		a.selected = ""
		if len(a.tree) > 0 {
			a.selected = a.tree[0].ID
		}
	}
	if a.editorID != a.selected {
		a.loadEditor(a.selected)
	}
}

func (a *App) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
	if a.plugin.opts.Invalidate != nil {
		a.plugin.opts.Invalidate()
	}
}

func (a *App) setStatus(s string) { a.status = statusLine{text: s} }

func (a *App) mutate(label string, fn func() error) {
	a.mutateThen(label, fn, nil)
}

func (a *App) mutateThen(label string, fn func() error, done func(err error)) {
	a.busy++
	a.setStatus(label + "…")
	if a.win == nil {
		err := fn()
		a.busy--
		a.finish(label, err)
		if done != nil {
			done(err)
		}
		a.invalidate()
		return
	}
	go func() {
		err := fn()
		a.win.Update(func() {
			a.busy--
			a.finish(label, err)
			if done != nil {
				done(err)
			}
			a.invalidate()
		})
	}()
}

func (a *App) finish(label string, err error) {
	if err != nil {
		msg := a.localizeError(err)
		a.setStatus(label + "失败：" + msg)
		a.notice = label + "失败：" + msg
	} else {
		a.setStatus(label + "完成")
		a.notice = label + "完成"
	}
	a.reload()
}

func (a *App) localizeError(err error) string {
	if err == nil {
		return ""
	}
	var re *refreshError
	if errors.As(err, &re) {
		switch re.code {
		case "invalid_id":
			return "条目不存在"
		case "not_remote":
			return "该条目不是远程条目"
		case "no_url":
			return "远程条目没有填写 URL"
		case "invalid_url":
			return "只支持 http(s) URL"
		case "source_changed":
			return "刷新期间来源发生变化，结果已丢弃"
		case "storage_failed":
			return "无法保存刷新后的内容"
		}
	}
	return safeMsg(err)
}

func (a *App) loadEditor(id string) {
	a.editorID = id
	a.editor = nil
	a.editorErr = ""
	if id == "" {
		return
	}
	text, err := a.svc.Content(id)
	if err != nil {
		a.editorErr = safeMsg(err)
		text = ""
	}
	buf := editor.NewBuffer(NormalizeToLF(text))
	buf.SetLanguage(HostsLanguage())
	buf.MarkSaved()
	a.editor = &editor.State{Buffer: buf, LineNumbers: editor.LineNumbersOn}
	n := FindNode(a.tree, id)
	if n != nil && (n.Type == TypeFolder || n.Type == TypeGroup) {
		a.editor.ReadOnly = true
	}
}

func (a *App) current() *Node { return FindNode(a.tree, a.selected) }

func (a *App) selectNode(id string) {
	if id == a.selected {
		return
	}
	if a.editor != nil && a.editor.Buffer.Modified() {
		pending := id
		a.askConfirm("放弃未保存的修改？",
			"当前条目有尚未保存的修改，切换条目会丢弃它们。", "放弃", func() {
				a.selected = pending
				a.loadEditor(pending)
			})
		return
	}
	a.selected = id
	a.loadEditor(id)
	a.invalidate()
}

// ---------------------------------------------------------------------------
// Toolbar / status bar
// ---------------------------------------------------------------------------

func (a *App) toolbar(c *ui.Context, t *ui.Theme) {
	ui.Row(c).Gap(8).Padding(9, 12).AlignItems(ui.Center).
		Background(t.Surface).BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Text(c, "Switch Hosts").FontSize(16).Bold()
		ui.Box(c).Grow(1)
		a.iconButton(c, t, settingsIcon, "偏好设置", "偏好设置", a.OpenPreferences)
	})
}

func (a *App) openDataDir() {
	if a.win != nil {
		_ = mygo.Shell.OpenPath(a.svc.DataDir())
	}
}

// ---------------------------------------------------------------------------
// Sidebar tree
// ---------------------------------------------------------------------------

func (a *App) sidebar(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Fill().Background(t.Surface).Children(func() {
		ui.Row(c).Gap(6).Padding(10, 10, 6, 10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "HOSTS").FontSize(11).Bold().TextColor(t.TextMuted).Grow(1)
			a.iconButton(c, t, newFolderIcon, "新建文件夹", "在根目录创建文件夹", a.NewFolder)
			a.iconButton(c, t, newEntryIcon, "新建条目", "创建本地 hosts 条目", a.NewLocal)
		})
		ui.Box(c).PaddingX(10).PaddingY(4).Children(func() {
			ui.SearchField(c, &a.treeSearch).Placeholder("筛选条目 / IP / 域名…").FillWidth()
		})
		ui.Scroll(c).Grow(1).FillWidth().Gap(2).Padding(4, 6).Children(func() {
			query := strings.ToLower(strings.TrimSpace(a.treeSearch))
			a.ensureEntryTexts(query)
			a.treeRows(c, t, a.tree, 0, query)
		})
	})
}

// ensureEntryTexts builds the content index for query, reusing the previous
// one while the query and the tree are unchanged.
func (a *App) ensureEntryTexts(query string) {
	if query == "" {
		a.entryTexts, a.entryTextsFor = nil, ""
		return
	}
	if a.entryTexts != nil && a.entryTextsFor == query {
		return
	}
	a.entryTexts = a.svc.EntryTexts()
	a.entryTextsFor = query
}

// nodeMatches reports whether a node matches the query by title or by the
// content of its entry (an IP or a domain inside it).
func (a *App) nodeMatches(n *Node, query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(n.Title), query) {
		return true
	}
	if text, ok := a.entryTexts[n.ID]; ok {
		return strings.Contains(text, query)
	}
	return false
}

// matchSnippet returns the first content line containing the query, for the
// row hint that explains why a node matched.
func (a *App) matchSnippet(n *Node, query string) string {
	text, ok := a.entryTexts[n.ID]
	if !ok || query == "" {
		return ""
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.Contains(line, query) {
			line = strings.TrimSpace(line)
			if r := []rune(line); len(r) > 48 {
				line = string(r[:48]) + "…"
			}
			return line
		}
	}
	return ""
}

func (a *App) treeRows(c *ui.Context, t *ui.Theme, nodes []*Node, depth int, query string) {
	for _, n := range nodes {
		match := a.nodeMatches(n, query)
		hasBelow := a.subtreeMatches(n.Children, query)
		if !match && !hasBelow {
			continue
		}
		a.treeRow(c, t, n, depth, query)
		if n.Type == TypeFolder && (query != "" || !n.Collapsed) {
			a.treeRows(c, t, n.Children, depth+1, query)
		}
	}
}

func (a *App) subtreeMatches(nodes []*Node, query string) bool {
	if query == "" {
		return false
	}
	for _, n := range nodes {
		if a.nodeMatches(n, query) || a.subtreeMatches(n.Children, query) {
			return true
		}
	}
	return false
}

func (a *App) treeRow(c *ui.Context, t *ui.Theme, n *Node, depth int, query string) {
	// When the node matched because of its content (not its title), show the
	// matching line so the reason is visible.
	snippet := ""
	if !strings.Contains(strings.ToLower(n.Title), query) {
		snippet = a.matchSnippet(n, query)
	}
	height := float32(30)
	if snippet != "" {
		height = 46
	}
	row := ui.Row(c).Key("row-" + n.ID).Gap(4).Height(height).FillWidth().
		AlignItems(ui.Center).Radius(6)
	if n.ID == a.selected {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		ui.Box(c).Width(float32(depth * 14)).Shrink(0)
		if n.Type == TypeFolder {
			mark := "-"
			if n.Collapsed {
				mark = "+"
			}
			if ui.Button(c, mark).Width(24).Height(22).Tooltip("展开或折叠文件夹").Clicked() {
				a.ToggleCollapse(n)
			}
		} else {
			ui.Box(c).Width(24).Shrink(0)
		}

		if ui.ButtonBase(c).Grow(1).Children(func() {
			ui.Column(c).Gap(1).Grow(1).MinWidth(0).Children(func() {
				ui.Row(c).Gap(4).Children(func() {
					ui.Text(c, tagFor(n)).FontSize(9).Bold().TextColor(t.TextMuted).Width(26)
					ui.Text(c, n.Title).FontSize(13).Grow(1).NoWrap().Ellipsis("…")
				})
				if snippet != "" {
					ui.Text(c, snippet).FontSize(10).Font("monospace").
						TextColor(t.TextMuted).NoWrap().Ellipsis("…")
				}
			})
		}).Label("选择 " + n.Title).Clicked() {
			a.selectNode(n.ID)
		}

		if n.Type == TypeLocal || n.Type == TypeRemote {
			on := n.On
			if ui.Switch(c, &on).Label("启用 " + n.Title).Changed() {
				a.ToggleNode(n.ID, on)
			}
		}
	}).ContextMenu(func(m *ui.Menu) { a.nodeMenu(m, n) })
}

func tagFor(n *Node) string {
	switch {
	case n.IsSys || n.ID == SystemNodeID:
		return "SYS"
	case n.Type == TypeRemote:
		return "NET"
	case n.Type == TypeFolder:
		return "DIR"
	case n.Type == TypeGroup:
		return "GRP"
	default:
		return "LOC"
	}
}

func (a *App) nodeMenu(m *ui.Menu, n *Node) {
	if m.Item("编辑").Chosen() {
		a.openNodeForm(true, n, "")
	}
	if n.ID != SystemNodeID {
		if m.Item("删除").Chosen() {
			a.DeleteNode(n.ID)
		}
	}
}

// ---------------------------------------------------------------------------
// Main pane (editor / container)
// ---------------------------------------------------------------------------

func (a *App) mainPane(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Fill().Background(t.Background).Children(func() {
		n := a.current()
		if n == nil {
			ui.Column(c).Fill().Center().Gap(8).Children(func() {
				ui.Text(c, "未选择条目").FontSize(16).Bold()
				ui.Text(c, "用「新建条目」创建一个。").TextColor(t.TextMuted)
			})
			return
		}
		a.paneHeader(c, t, n)
		if n.Type == TypeFolder || n.Type == TypeGroup {
			a.containerPane(c, t, n)
		} else {
			a.editorPane(c, t, n)
		}
		a.paneFooter(c, t, n)
	})
}

func (a *App) paneHeader(c *ui.Context, t *ui.Theme, n *Node) {
	ui.Row(c).Gap(8).Padding(10, 14).AlignItems(ui.Center).
		BorderWidth(0, 0, 1, 0).BorderColor(t.Border).Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, n.Title).FontSize(17).Bold().NoWrap().Ellipsis("…")
			ui.Text(c, a.subtitleFor(n)).FontSize(11).TextColor(t.TextMuted).
				NoWrap().Ellipsis("…")
		})
		if n.Type != TypeFolder && n.Type != TypeGroup {
			dirty := a.editor != nil && a.editorID == n.ID && a.editor.Buffer.Modified()
			// Unchanged: only a grey "保存" that does nothing. Changed: a red
			// "取消" that discards the edits, and a blue "保存" that applies them.
			if dirty {
				cancel := ui.Button(c, "取消").Background(t.Danger).
					TextColor(ui.RGB(0xff, 0xff, 0xff)).
					Tooltip("放弃修改，重新载入磁盘上的内容")
				if cancel.Clicked() {
					a.CancelEdit()
				}
				if ui.PrimaryButton(c, "保存").Tooltip("保存并自动应用（⌘/Ctrl+S）").Clicked() {
					a.Save()
				}
			} else {
				ui.Button(c, "保存").Disabled(true).Tooltip("没有需要保存的修改")
			}
		}
		if n.Type == TypeRemote {
			if ui.Button(c, "刷新").Clicked() {
				a.RefreshOne(n.ID)
			}
		}
	})
}

func (a *App) subtitleFor(n *Node) string {
	switch {
	case n.IsSys || n.ID == SystemNodeID:
		return "操作系统 hosts 文件的实时内容 · 保存即直接写入"
	case n.Type == TypeRemote:
		src, _ := n.Extras["source"].(string)
		if src == "domain" {
			return fmtInt("远程 · %d 个域名 · 上次刷新 %s", len(anyStrings(n.Extras["domains"])), orNever(n.LastRefresh))
		}
		return "远程 · " + orDefault(n.URL, "无 URL") + " · 上次刷新 " + orNever(n.LastRefresh)
	case n.Type == TypeFolder:
		return fmtInt("文件夹 · %d 个子项 · 选择模式 %d", len(n.Children), n.FolderMode)
	case n.Type == TypeGroup:
		return fmtInt("组合 · 包含 %d 个条目", len(n.Include))
	default:
		return "本地条目 · entries/" + n.ID + ".hosts"
	}
}

func orNever(s string) string {
	if s == "" {
		return "从未"
	}
	return s
}

func orDefault(s, fallback string) string {
	if strings.TrimSpace(s) == "" {
		return fallback
	}
	return s
}

func (a *App) editorPane(c *ui.Context, t *ui.Theme, n *Node) {
	if a.editor == nil || a.editorID != n.ID {
		ui.Column(c).Fill().Center().Children(func() {
			ui.Text(c, "正在加载条目…").TextColor(t.TextMuted)
		})
		return
	}
	if a.editorErr != "" {
		ui.Row(c).Padding(8, 14).Children(func() {
			ui.Text(c, a.editorErr).FontSize(11).TextColor(t.Danger)
		})
	}
	a.editor.ReadOnly = false
	editor.View(c, a.editor).Grow(1).FillWidth()
}

func (a *App) paneFooter(c *ui.Context, t *ui.Theme, n *Node) {
	left := "无可编辑内容"
	if a.editor != nil && a.editorID == n.ID {
		pos := a.editor.CursorPos()
		lang := ""
		if l := a.editor.Buffer.Language(); l != nil {
			lang = l.Name
		}
		left = fmtInt("行 %d，列 %d · %d 行 · %s",
			pos.Line+1, pos.Col+1, a.editor.Buffer.LineCount(), lang)
	}
	right := "ID " + n.ID
	if n.Type == TypeRemote && n.RefreshInterval > 0 {
		right = fmtInt("ID %s · 每 %d 秒刷新", n.ID, n.RefreshInterval)
	}
	ui.Row(c).Gap(12).Padding(5, 14).BorderWidth(1, 0, 0, 0).
		BorderColor(t.Border).Children(func() {
		ui.Text(c, left).FontSize(11).TextColor(t.TextMuted).Grow(1)
		ui.Text(c, right).FontSize(11).TextColor(t.TextMuted)
	})
}

func (a *App) containerPane(c *ui.Context, t *ui.Theme, n *Node) {
	ui.Scroll(c).Grow(1).FillWidth().Padding(16).Gap(8).Children(func() {
		if n.Type == TypeFolder {
			ui.Text(c, "选择模式").FontSize(13).Bold()
			ui.Text(c, "控制启用一个子项时是否关闭其它子项。").FontSize(11).TextColor(t.TextMuted)
			labels := a.choiceModeLabels()
			chosen := labels[modeIndex(n.FolderMode)]
			if ui.Select(c, &chosen, labels).Width(240).Changed() {
				id := n.ID
				value := modeOfIndex(indexOf(labels, chosen))
				a.mutate("保存文件夹模式", func() error {
					return a.svc.EditNode(id, func(node *Node) { node.FolderMode = value })
				})
			}
			ui.Divider(c)
			ui.Text(c, "内容").FontSize(13).Bold()
			if len(n.Children) == 0 {
				ui.Text(c, "此文件夹为空。右键它可添加条目。").FontSize(12).TextColor(t.TextMuted)
			}
			for _, ch := range n.Children {
				child := ch
				ui.Row(c).Gap(8).Padding(6, 8).AlignItems(ui.Center).
					Background(t.Surface).Radius(6).Children(func() {
					ui.Text(c, tagFor(child)).FontSize(9).Bold().TextColor(t.TextMuted).Width(26)
					ui.Text(c, child.Title).Grow(1).NoWrap().Ellipsis("…")
					if ui.Button(c, "打开").Clicked() {
						a.selectNode(child.ID)
					}
				})
			}
			return
		}
		ui.Text(c, "包含的条目").FontSize(13).Bold()
		ui.Text(c, "组合会合并此处列出的条目内容。").FontSize(11).TextColor(t.TextMuted)
		if len(n.Include) == 0 {
			ui.Text(c, "尚未包含任何条目。右键该条目 →「编辑」填写 id。").FontSize(12).TextColor(t.TextMuted)
		}
		for _, id := range n.Include {
			ui.Text(c, id).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

func (a *App) choiceModeLabels() []string {
	return []string{"继承全局设置", "单选", "多选"}
}

func modeIndex(mode int) int { return modeOfIndex(mode) }

func modeOfIndex(i int) int {
	switch i {
	case 1:
		return 1
	case 2:
		return 2
	default:
		return 0
	}
}

// sprintf is fmt.Sprintf, kept local so overlays.go need not import fmt.
func sprintf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

func indexOf(ss []string, s string) int {
	for i, x := range ss {
		if x == s {
			return i
		}
	}
	return 0
}

// ---------------------------------------------------------------------------
// Actions
// ---------------------------------------------------------------------------

// CancelEdit discards the editor's unsaved edits by reloading the entry from
// disk, which also clears the modified flag.
func (a *App) CancelEdit() {
	if a.editorID == "" {
		return
	}
	a.loadEditor(a.editorID)
	a.invalidate()
}

func (a *App) Save() {
	if a.editor == nil || a.editorID == "" {
		return
	}
	id := a.editorID
	content := a.editor.Buffer.String()
	if id == SystemNodeID {
		a.askConfirm("写入系统 hosts 文件？",
			"保存此条目将直接写入操作系统的 hosts 文件。", "写入", func() {
				a.commitContent(id, content)
			})
		return
	}
	a.commitContent(id, content)
}

func (a *App) commitContent(id, content string) {
	a.mutateThen("保存条目", func() error { return a.svc.SetContent(id, content) }, func(err error) {
		// Mark the buffer saved only when the write actually succeeded. On a
		// failed elevated write (e.g. the authorization prompt was cancelled)
		// the buffer stays dirty so the change is not silently lost.
		if err == nil && a.editor != nil && a.editorID == id {
			a.editor.Buffer.MarkSaved()
		}
	})
}

func (a *App) ToggleNode(id string, on bool) {
	a.mutate("更新选择", func() error { return a.svc.ToggleNode(id, on) })
}

func (a *App) ToggleCollapse(n *Node) {
	if n == nil || n.Type != TypeFolder {
		return
	}
	id, next := n.ID, !n.Collapsed
	a.mutate("保存文件夹状态", func() error { return a.svc.SetCollapsed(id, next) })
}

func (a *App) RefreshOne(id string) {
	a.mutate("刷新远程条目", func() error { return a.svc.RefreshOne(id) })
}

func (a *App) DeleteNode(id string) {
	n := FindNode(a.tree, id)
	if n == nil || id == SystemNodeID {
		return
	}
	title := n.Title
	a.askConfirm("删除“"+title+"”？",
		"该条目会被永久删除，无法恢复。", "删除", func() {
			a.mutate("删除条目", func() error { return a.svc.DeleteNode(id) })
		})
}

func (a *App) OpenPreferences() {
	a.prefs = prefsFromConfig(a.cfg)
	a.themeBefore = a.prefs.theme
	a.showPrefs = true
	a.invalidate()
}

// applyTheme gives the window the appearance the preference names. The plugin
// only carries SwitchHosts' setting; the platform applies it app-wide.
func (a *App) applyTheme(source string) {
	if a.plugin != nil && a.plugin.opts.SetTheme != nil {
		a.plugin.opts.SetTheme(source)
	}
}

func (a *App) SavePreferences() {
	p := a.prefs
	choice, err := strconv.Atoi(p.choiceMode)
	if err != nil {
		choice = 2
	}
	a.mutateThen("保存偏好设置", func() error {
		return a.svc.UpdateConfig(func(cfg *Config) {
			cfg.WriteMode = p.writeMode
			cfg.Theme = p.theme
			cfg.ChoiceMode = choice
			cfg.DNSProvider = p.dnsProvider
			cfg.CmdAfterHostsApply = p.cmd
			cfg.RemoveDuplicateRecords = p.removeDuplicates
			cfg.RefreshRemoteHostsOnStartup = p.refreshOnStartup
			cfg.MultiChoseFolderSwitchAll = p.switchAllChildren
		})
	}, func(err error) {
		if err == nil {
			a.appearance = p.theme
			a.applyTheme(p.theme)
		}
	})
	a.showPrefs = false
}

// SilentHelperEnabled answers whether password-free applies are available,
// caching the (subprocess-backed) check.
func (a *App) SilentHelperEnabled() bool {
	if a.silentOn == nil {
		v := silentHelperInstalled()
		a.silentOn = &v
	}
	return *a.silentOn
}

// InstallSilentHelper installs the password-free helper behind one prompt.
func (a *App) InstallSilentHelper() {
	a.mutate("启用免密写入", func() error {
		if err := installSilentHelper(); err != nil {
			return err
		}
		if !silentHelperInstalled() {
			return fmt.Errorf("规则已写入但 sudo 仍拒绝，请检查 %s", silentSudoersPath())
		}
		return nil
	})
	v := false
	a.silentOn = &v
}

// RemoveSilentHelper uninstalls it behind one prompt.
func (a *App) RemoveSilentHelper() {
	a.mutate("移除免密写入", func() error { return uninstallSilentHelper() })
	v := true
	a.silentOn = &v
}

func (a *App) NewLocal() { a.openNodeForm(false, nil, "") }

func (a *App) NewFolder() {
	a.openNodeForm(false, nil, "")
	if a.nodeForm != nil {
		a.nodeForm.kind = 2
	}
}

func (a *App) openNodeForm(editing bool, n *Node, parentID string) {
	f := &nodeForm{editing: editing, parentID: parentID, interval: "0", folderMode: "0"}
	if n != nil {
		f.id = n.ID
		f.title = n.Title
		switch n.Type {
		case TypeLocal:
			f.kind = 0
		case TypeRemote:
			f.kind = 1
		case TypeFolder:
			f.kind = 2
		case TypeGroup:
			f.kind = 3
		}
		f.url = n.URL
		f.interval = strconv.Itoa(n.RefreshInterval)
		f.folderMode = strconv.Itoa(n.FolderMode)
		f.include = strings.Join(n.Include, "\n")
		if v, ok := n.Extras["domains"]; ok {
			f.domains = strings.Join(anyStrings(v), "\n")
		}
	}
	a.nodeForm = f
	a.invalidate()
}

func (a *App) SaveNodeForm() {
	f := a.nodeForm
	if f == nil {
		return
	}
	f.err = ""
	title := strings.TrimSpace(f.title)
	if title == "" {
		f.err = "请填写标题。"
		return
	}
	interval, err := strconv.Atoi(strings.TrimSpace(f.interval))
	if err != nil || interval < 0 {
		f.err = "刷新间隔必须是非负整数秒。"
		return
	}
	folderMode, err := strconv.Atoi(f.folderMode)
	if err != nil {
		folderMode = 0
	}
	types := []string{TypeLocal, TypeRemote, TypeFolder, TypeGroup}
	kind := types[f.kind]
	node := &Node{ID: NewID(), Type: kind, Title: title, On: false}
	switch kind {
	case TypeRemote:
		node.RefreshInterval = interval
		u := strings.TrimSpace(f.url)
		if u == "" {
			f.err = "远程条目必须填写 URL。"
			return
		}
		node.URL = u
		node.Extras = map[string]any{"source": "url"}
	case TypeFolder:
		node.FolderMode = folderMode
		node.Children = []*Node{}
	case TypeGroup:
		node.Include = splitList(f.include)
	}
	parentID := f.parentID
	if f.editing {
		id := f.id
		patch := node
		a.mutate("保存条目", func() error {
			return a.svc.EditNode(id, func(n *Node) {
				n.Type = patch.Type
				n.Title = patch.Title
				n.URL = patch.URL
				n.RefreshInterval = patch.RefreshInterval
				n.FolderMode = patch.FolderMode
				n.Include = patch.Include
				if n.Extras == nil {
					n.Extras = map[string]any{}
				}
				delete(n.Extras, "source")
				delete(n.Extras, "domains")
				for k, v := range patch.Extras {
					n.Extras[k] = v
				}
			})
		})
	} else {
		a.mutateThen("添加条目", func() error { return a.svc.AddNode(node, parentID) }, func(err error) {
			if err == nil {
				a.selected = node.ID
				a.loadEditor(node.ID)
			}
		})
	}
	a.nodeForm = nil
}

func (a *App) askConfirm(title, message, okLabel string, fn func()) {
	a.confirmTitle = title
	a.confirmMessage = message
	a.confirmOK = okLabel
	a.confirmAction = fn
	a.confirmOpen = true
	a.invalidate()
}

func (a *App) runConfirm() {
	fn := a.confirmAction
	a.confirmAction = nil
	a.confirmOpen = false
	if fn != nil {
		fn()
	}
}

func prefsFromConfig(cfg Config) prefsForm {
	writeMode := cfg.WriteMode
	if writeMode == "" {
		writeMode = "append"
	}
	return prefsForm{
		writeMode:         writeMode,
		theme:             cfg.Theme,
		choiceMode:        strconv.Itoa(cfg.ChoiceMode),
		dnsProvider:       cfg.DNSProvider,
		cmd:               cfg.CmdAfterHostsApply,
		removeDuplicates:  cfg.RemoveDuplicateRecords,
		refreshOnStartup:  cfg.RefreshRemoteHostsOnStartup,
		switchAllChildren: cfg.MultiChoseFolderSwitchAll,
	}
}
