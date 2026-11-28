package terminal

import (
	"runtime"

	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
)

// View is the plugin's content: the find bar when it shows, and the chosen
// tab's terminal filling the rest, with the settings and the small questions
// drawn over it.
func (m *Terminal) View(c *ui.Context, h *plugin.Host) ui.Element {
	m.flushClipboard(c)
	m.drainEvents()
	m.dark = m.terminalDark(c.Theme().Dark)
	m.publishSettings()
	m.pollCwd()

	col := ui.Column(c).Fill().AlignItems(ui.Stretch)
	col.Children(func() {
		if m.find.open {
			m.findBar(c)
		}
		m.canvas(c)
	})
	m.registerShortcuts(col)
	m.settingsOverlay(c)
	m.fontOverlay(c)
	m.fallbackOverlay(c)
	m.renameOverlay(c)
	m.closeOverlay(c)
	m.pasteOverlay(c)
	m.clipboardOverlay(c)
	return col
}

// canvas draws the chosen terminal and routes its input.
func (m *Terminal) canvas(c *ui.Context) {
	t := c.Theme()
	tb := m.activeTab()
	if tb == nil {
		ui.Column(c).Grow(1).FillWidth().Center().Children(func() {
			ui.Text(c, "没有终端标签").TextColor(t.TextMuted)
		})
		return
	}
	s := m.sessionFor(tb)
	if s != nil {
		s.setName(m.tabName(tb))
	}
	box := ui.Box(c).Grow(1).FillWidth().Cursor(ui.CursorText)
	if s != nil && m.hoveringLink(s) {
		box.Cursor(ui.CursorPointer)
	}
	box.Draw(func(pt *ui.Painter, r ui.Rect) {
		m.paintTerminal(pt, r, tb, s)
		if m.bellOn() {
			pt.Fill(r, ui.RGBA(0xFF, 0xFF, 0xFF, 0.10), 0)
		}
	})
	// The keyboard and input methods: the box takes text (for the IME) at the
	// caret, which is where the shell's cursor is.
	box.Focusable()
	box.TextCaret(m.caretRect(s))
	// Ask for the keyboard once when the terminal is clicked, chosen, or the
	// find bar closes; never every frame, which would steal it from whatever
	// dialog is open.
	if m.focusReq || (m.focusTab == tb.ID && !m.find.open) {
		box.Focus()
		m.focusReq = false
		m.focusTab = ""
	}
	if !m.st.st.Settings.RightClickPaste {
		box.ContextMenu(func(menu *ui.Menu) { m.terminalMenu(c, menu, tb, s) })
	}
	box.HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown {
			m.focusReq = true
		}
		return m.handleTerminalInput(c, tb, s, ev)
	})
	m.canvasFocused = box.Focused()
}

// hoveringLink reports whether the pointer rests on a link, so the pointer
// shape can say so.
func (m *Terminal) hoveringLink(s *session) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hoverLink != ""
}

// caretRect places the input method's composition at the shell's cursor,
// relative to the canvas.
func (m *Terminal) caretRect(s *session) ui.Rect {
	mt := m.lastMetrics
	if s == nil || !mt.valid {
		return ui.Rect{X: mt.padX, Y: mt.padY, W: maxF(mt.cellW, 1), H: maxF(mt.lineH, 1)}
	}
	s.mu.Lock()
	cur := s.vt.Cursor()
	s.mu.Unlock()
	return ui.Rect{
		X: mt.padX + mt.gutterW + float32(cur.X)*mt.cellW,
		Y: mt.padY + float32(cur.Y)*mt.lineH,
		W: mt.cellW, H: mt.lineH,
	}
}

// terminalMenu is the terminal's context menu.
func (m *Terminal) terminalMenu(c *ui.Context, menu *ui.Menu, tb *tab, s *session) {
	if menu.Item("复制").Chosen() {
		m.copySelection(c, s)
	}
	if menu.Item("粘贴").Chosen() {
		m.pasteFromClipboard(c, s)
	}
	if menu.Item("全选").Chosen() {
		s.selectAll()
		m.invalidate()
	}
	menu.Separator()
	if menu.Item("查找…").Chosen() {
		m.openFind()
	}
	if menu.Item("清屏").Chosen() {
		s.clearScreen()
		m.invalidate()
	}
	if menu.Item("重开 Shell").Chosen() {
		m.restartTab(tb)
	}
	menu.Separator()
	if menu.Item("新建终端").Chosen() {
		m.newTab("")
	}
	if menu.Item("关闭标签").Chosen() {
		m.askClose(tb)
	}
	menu.Separator()
	if menu.Item("终端设置…").Chosen() {
		m.settingsOpen = true
		m.invalidate()
	}
}

// registerShortcuts binds the tab keys Motty binds, as window shortcuts of the
// plugin's own view (they only answer while the terminal is showing).
func (m *Terminal) registerShortcuts(col ui.Element) {
	mod := shortcutMod()
	col.OnShortcut(mod, ui.KeyT, func() { m.newTab("") })
	col.OnShortcut(mod|ui.Shift, ui.KeyT, func() { m.newTab(m.tabDir(m.activeTab())) })
	col.OnShortcut(mod, ui.KeyW, func() { m.askClose(m.activeTab()) })
	col.OnShortcut(mod, ui.KeyF, func() {
		if m.find.open {
			m.closeFind()
		} else {
			m.openFind()
		}
	})
	col.OnShortcut(mod, ui.KeyK, func() {
		if s := m.sessionFor(m.activeTab()); s != nil {
			s.clearScreen()
		}
		m.invalidate()
	})
	col.OnShortcut(mod, ui.KeyEqual, func() { m.zoomBy(1.1) })
	col.OnShortcut(mod, ui.KeyMinus, func() { m.zoomBy(1 / 1.1) })
	col.OnShortcut(mod, ui.Key0, func() { m.zoomReset() })
	col.OnShortcut(mod|ui.Shift, ui.KeyBracketRight, func() { m.nextTab(1) })
	col.OnShortcut(mod|ui.Shift, ui.KeyBracketLeft, func() { m.nextTab(-1) })
	col.OnShortcut(ui.Ctrl, ui.KeyTab, func() { m.nextTab(1) })
	col.OnShortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() { m.nextTab(-1) })
	digits := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, k := range digits {
		n := i + 1
		col.OnShortcut(mod, k, func() { m.selectTab(n) })
	}
}

// shortcutMod is the modifier of the terminal's own shortcuts: Command on
// macOS, Control+Shift elsewhere, where Control alone belongs to the shell.
func shortcutMod() ui.Modifiers {
	if runtime.GOOS == "darwin" {
		return ui.Super
	}
	return ui.Ctrl | ui.Shift
}

// zoomBy widens or narrows the text, and says so.
func (m *Terminal) zoomBy(factor float32) {
	m.zoom = clampF(m.zoom*factor, 0.6, 2.6)
	m.toast("字号 " + itoa(int(m.st.st.Settings.zoomedSize(m.zoom)+0.5)) + " pt")
	m.invalidate()
}

// zoomReset returns to the font size the settings hold.
func (m *Terminal) zoomReset() {
	m.zoom = 1
	m.toast("字号已复位")
	m.invalidate()
}

// renameOverlay asks for a tab's name.
func (m *Terminal) renameOverlay(c *ui.Context) {
	if !m.renameOpen {
		return
	}
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(380).Gap(12).Children(func() {
			ui.Text(c, "重命名标签").FontSize(16).Bold()
			f := ui.TextInput(c, &m.renameDraft).Placeholder("标签名称").AutoFocus()
			f.OnSubmit(func() { m.applyRename() })
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, "确定").Clicked() {
					m.applyRename()
				}
			})
		})
	})
	if !open {
		m.renameOpen = false
		m.renameTab = ""
		m.invalidate()
	}
}

// closeOverlay asks before ending a running shell.
func (m *Terminal) closeOverlay(c *ui.Context) {
	if m.confirmClose == "" {
		return
	}
	id := m.confirmClose
	tb := m.st.find(id)
	if tb == nil {
		m.confirmClose = ""
		return
	}
	t := c.Theme()
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(420).Gap(12).Children(func() {
			ui.Text(c, "关闭「"+m.tabName(tb)+"」？").FontSize(16).Bold()
			ui.Text(c, "这个终端的 shell 仍在运行，关闭标签会结束它。").FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, "关闭").Clicked() {
					m.closeTab(id)
					open = false
				}
			})
		})
	})
	if !open {
		m.confirmClose = ""
		m.invalidate()
	}
}

// pasteOverlay asks before typing a multiline paste into the shell.
func (m *Terminal) pasteOverlay(c *ui.Context) {
	if m.pasteAsk == nil {
		return
	}
	req := m.pasteAsk
	t := c.Theme()
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(520).Gap(12).Children(func() {
			ui.Text(c, "粘贴多行文本？").FontSize(16).Bold()
			ui.Text(c, "这段文本里有换行，粘贴后 shell 会直接执行每一行。").FontSize(12).TextColor(t.TextMuted)
			lines := splitLines(req.Text, 6)
			ui.Column(c).Padding(8).Gap(2).Radius(6).Background(t.Surface).Children(func() {
				for _, line := range lines {
					ui.Text(c, line).FontSize(11.5).Font("monospace").SingleLine()
				}
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, "粘贴").Clicked() {
					if tb := m.st.find(req.TabID); tb != nil && tb.s != nil {
						tb.s.paste(req.Text)
					}
					open = false
				}
			})
		})
	})
	if !open {
		m.pasteAsk = nil
		m.invalidate()
	}
}

// clipboardOverlay asks whether a program may put text on the clipboard (OSC
// 52), when the setting says to ask.
func (m *Terminal) clipboardOverlay(c *ui.Context) {
	if m.clipAsk == nil {
		return
	}
	req := m.clipAsk
	t := c.Theme()
	open := true
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(520).Gap(12).Children(func() {
			ui.Text(c, "程序要写入剪贴板").FontSize(16).Bold()
			ui.Text(c, "终端里运行的程序请求把这段文字放进剪贴板：").FontSize(12).TextColor(t.TextMuted)
			ui.Column(c).Padding(8).Gap(2).Radius(6).Background(t.Surface).Children(func() {
				for _, line := range splitLines(req.Text, 6) {
					ui.Text(c, line).FontSize(11.5).Font("monospace").SingleLine()
				}
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "拒绝").Clicked() {
					open = false
				}
				if ui.PrimaryButton(c, "允许").Clicked() {
					m.allowClip = req.Text
					open = false
				}
			})
		})
	})
	if !open {
		m.clipAsk = nil
		m.invalidate()
	}
}

// splitLines takes at most n of the text's lines, marking the cut.
func splitLines(text string, n int) []string {
	lines := make([]string, 0, n+1)
	for _, line := range cutLines(text) {
		if len(lines) == n {
			lines = append(lines, "…")
			break
		}
		lines = append(lines, line)
	}
	return lines
}

// cutLines splits text into its lines without the trailing empties.
func cutLines(text string) []string {
	var out []string
	cur := make([]rune, 0, 256)
	for _, r := range text {
		if r == '\n' {
			out = append(out, string(cur))
			cur = cur[:0]
			continue
		}
		if r != '\r' {
			cur = append(cur, r)
		}
	}
	out = append(out, string(cur))
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}
