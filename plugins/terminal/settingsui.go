package terminal

import (
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

// The settings overlay: every setting Motty offers for a local terminal, in
// five pages (appearance, behaviour, startup, tabs, shortcuts). Each control
// writes straight into the plugin's settings, and the next frame applies and
// saves them.

// lineHeights are the three row heights of the "行高" choice.
var lineHeights = []string{"compact", "normal", "roomy"}

// currentLineHeightIndex is the choice the settings hold.
func currentLineHeightIndex(v string) int {
	for i, name := range lineHeights {
		if name == v {
			return i
		}
	}
	return 1
}

// settingsOverlay draws the settings dialog over the terminal.
func (m *Terminal) settingsOverlay(c *ui.Context) {
	if !m.settingsOpen {
		return
	}
	t := c.Theme()
	open := true
	// One size for every page: the dialog must not jump when the pages differ
	// in length, and the buttons stay at its foot while only the middle
	// scrolls.
	winW, winH := c.Size()
	width := minF(700, winW-80)
	height := clampF(winH-120, 360, 620)
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(width).Height(height).Gap(12).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "终端设置").FontSize(17).Bold().Grow(1)
				close := ui.Row(c).Size(24, 24).Radius(5).AlignItems(ui.Center).Justify(ui.Center)
				close.Label("关闭设置")
				if close.Hovered() {
					close.Background(t.SurfaceHover)
				}
				if close.Clicked() {
					open = false
					m.settingsOpen = false
					m.focusTerminal()
				}
				close.Children(func() { ui.Icon(c, closeIcon).Size(12, 12).TextColor(t.TextMuted) })
			})
			ui.Segmented(c, &m.settingsTab, "外观", "行为", "启动", "标签", "快捷键")
			ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).Gap(10).Padding(0, 18, 4, 0).Children(func() {
					switch m.settingsTab {
					case 0:
						m.settingsAppearance(c)
					case 1:
						m.settingsBehaviour(c)
					case 2:
						m.settingsStartup(c)
					case 3:
						m.settingsTabs(c)
					default:
						m.settingsShortcuts(c)
					}
				})
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, "恢复默认").Clicked() {
					m.st.st.Settings = defaultSettings()
					m.changed()
				}
				ui.Spacer(c).Grow(1)
				if ui.PrimaryButton(c, "完成").Clicked() {
					m.settingsOpen = false
					m.focusTerminal()
				}
			})
		})
	})
	if !open {
		m.settingsOpen = false
	}
}

// changed applies and saves the settings the controls just wrote.
func (m *Terminal) changed() {
	m.applySettings()
	m.publishSettings()
	m.save()
	m.invalidate()
}

// group draws a section heading.
func (m *Terminal) group(c *ui.Context, title string) {
	t := c.Theme()
	ui.Text(c, title).FontSize(12).Bold().TextColor(t.TextMuted).MarginY(4)
}

// row is one labelled setting: its name at the left, its control at the right,
// and an optional line of help under it.
func (m *Terminal) row(c *ui.Context, label, help string, control func()) {
	t := c.Theme()
	ui.Column(c).Gap(2).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(12).Width(150)
			ui.Box(c).Grow(1).Children(control)
		})
		if help != "" {
			ui.Text(c, help).FontSize(10.5).TextColor(t.TextMuted).PaddingStart(160)
		}
	})
}

// settingsAppearance draws the 外观 page.
func (m *Terminal) settingsAppearance(c *ui.Context) {
	st := &m.st.st.Settings
	m.group(c, "字体")
	m.row(c, "字体", "留空使用系统的等宽字体（Motty 默认 Fira Code）。图标要等宽字体带图标字形，见下面的「字体回退」。", func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			m.bind(ui.TextInput(c, &st.FontFamily).Placeholder("monospace")).Grow(1)
			if ui.Button(c, "选择…").Clicked() {
				m.fontOpen, m.fontQuery = true, ""
				m.invalidate()
			}
		})
	})
	m.row(c, "字体回退", "补主字体缺的字形（Nerd Font 图标、符号）。留空时自动尝试常见 Nerd Font、Apple Symbols。", func() {
		t := c.Theme()
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if len(st.FontFallbacks) == 0 {
				ui.Text(c, "自动").FontSize(12).TextColor(t.TextMuted).Grow(1)
			} else {
				ui.Row(c).Gap(4).AlignItems(ui.Center).Grow(1).Children(func() {
					for i, name := range st.FontFallbacks {
						m.fallbackChip(c, i, name)
					}
				})
			}
			if ui.Button(c, "选择…").Clicked() {
				m.fontFallbackOpen, m.fontQuery = true, ""
				m.invalidate()
			}
		})
	})

	m.row(c, "字号", "", func() {
		m.bind(ui.NumberInput(c, &st.FontSize, 9, 28, 1)).Width(130)
	})
	m.row(c, "行高", "", func() {
		idx := currentLineHeightIndex(st.LineHeight)
		m.bind(ui.Segmented(c, &idx, "紧凑", "标准", "宽松")).OnChange(func() {
			st.LineHeight = lineHeights[idx]
			m.changed()
		})
	})
	m.row(c, "正文字重", "100-900，Motty 的 font_main_weight。", func() {
		v := float64(st.FontMainWeight)
		m.bind(ui.NumberInput(c, &v, 100, 900, 100)).Width(130).OnChange(func() {
			st.FontMainWeight = int(v)
			m.changed()
		})
	})
	m.row(c, "粗体字重", "OSC/ANSI 的粗体文字用这个字重。", func() {
		v := float64(st.FontBoldWeight)
		m.bind(ui.NumberInput(c, &v, 100, 900, 100)).Width(130).OnChange(func() {
			st.FontBoldWeight = int(v)
			m.changed()
		})
	})

	m.group(c, "光标")
	m.row(c, "形状", "", func() {
		idx := 0
		switch st.CursorShape {
		case "bar":
			idx = 1
		case "underline":
			idx = 2
		}
		m.bind(ui.Segmented(c, &idx, "方块", "竖线", "下划线")).OnChange(func() {
			st.CursorShape = []string{"block", "bar", "underline"}[idx]
			m.changed()
		})
	})
	m.row(c, "粗细", "竖线与下划线光标的厚度。", func() {
		idx := 1
		switch st.CursorThickness {
		case "thin":
			idx = 0
		case "thick":
			idx = 2
		}
		m.bind(ui.Segmented(c, &idx, "细", "中", "粗")).OnChange(func() {
			st.CursorThickness = []string{"thin", "medium", "thick"}[idx]
			m.changed()
		})
	})
	m.row(c, "闪烁", "", func() {
		m.bind(ui.Switch(c, &st.CursorBlink))
	})

	m.group(c, "外观")
	m.row(c, "终端外观", "只改终端自己的配色，不改变整个应用的外观。标签带上的按钮也切它。", func() {
		idx := 0
		switch st.Theme {
		case "light":
			idx = 1
		case "dark":
			idx = 2
		}
		ui.Segmented(c, &idx, "跟随系统", "浅色", "深色").OnChange(func() {
			m.setTerminalTheme([]string{"", "light", "dark"}[idx], c.Theme().Dark)
		})
	})

	m.group(c, "配色")
	m.row(c, "深色方案", "跟随系统深色外观。把方案文件（Xresources 写法）放进 "+m.schemesDir()+" 即可出现在这里。", func() {
		names := m.schemes.names(true)
		if len(names) == 0 {
			return
		}
		m.bind(ui.Select(c, &st.SchemeDark, names))
	})
	m.row(c, "浅色方案", "", func() {
		names := m.schemes.names(false)
		if len(names) == 0 {
			return
		}
		m.bind(ui.Select(c, &st.SchemeLight, names))
	})
	m.row(c, "加粗提亮", "粗体文字用 1-7 号色的亮色版（Motty 的 intense）。", func() {
		m.bind(ui.Switch(c, &st.IntenseBold))
	})

	m.group(c, "排版")
	m.row(c, "内边距", "", func() {
		v := float64(st.Padding)
		m.bind(ui.NumberInput(c, &v, 0, 24, 1)).Width(130).OnChange(func() {
			st.Padding = int(v)
			m.changed()
		})
	})
	m.row(c, "透明度", "只作用于终端底色（百分比）。", func() {
		v := float64(st.Transparency)
		m.bind(ui.NumberInput(c, &v, 0, 90, 5)).Width(130).OnChange(func() {
			st.Transparency = int(v)
			m.changed()
		})
	})
	m.row(c, "行号栏", "", func() {
		idx := 0
		switch st.Gutter {
		case "time":
			idx = 1
		case "numbers":
			idx = 2
		case "both":
			idx = 3
		}
		m.bind(ui.Segmented(c, &idx, "关", "时间", "行号", "两者")).OnChange(func() {
			st.Gutter = []string{"off", "time", "numbers", "both"}[idx]
			m.changed()
		})
	})
	m.row(c, "行号栏分隔符", "行号栏与正文之间那一列用的字符。", func() {
		m.bind(ui.TextInput(c, &st.GutterChar).Width(80))
	})
	m.row(c, "滚动条", "", func() {
		m.bind(ui.Switch(c, &st.Scrollbar))
	})
}

// settingsBehaviour draws the 行为 page.
func (m *Terminal) settingsBehaviour(c *ui.Context) {
	st := &m.st.st.Settings
	m.group(c, "滚动与选择")
	m.row(c, "回滚行数", "保留在屏幕上方、可以滚回去的历史行数。", func() {
		v := float64(st.Scrollback)
		m.bind(ui.NumberInput(c, &v, 0, 200000, 500)).Width(150).OnChange(func() {
			st.Scrollback = int(v)
			m.changed()
		})
	})
	m.row(c, "选中即复制", "", func() { m.bind(ui.Switch(c, &st.CopyOnSelect)) })
	m.row(c, "分词字符", "双击选词时当作分隔符的字符，留空按 Unicode 规则。", func() {
		m.bind(ui.TextInput(c, &st.WordSeparators).Placeholder("默认"))
	})

	m.group(c, "鼠标")
	m.row(c, "链接单击打开", "关闭时按住 ⌘ 再点链接（与大多数终端一致）。", func() {
		m.bind(ui.Switch(c, &st.LinkPlainClick))
	})
	m.row(c, "右键粘贴", "开启后右键直接粘贴；关闭时右键打开菜单。", func() {
		m.bind(ui.Switch(c, &st.RightClickPaste))
	})
	m.row(c, "多行粘贴确认", "", func() { m.bind(ui.Switch(c, &st.PasteConfirm)) })

	m.group(c, "提示")
	m.row(c, "响铃", "", func() {
		idx := 0
		switch st.Bell {
		case "system":
			idx = 1
		case "visual":
			idx = 2
		}
		m.bind(ui.Segmented(c, &idx, "静音", "系统提示音", "闪烁")).OnChange(func() {
			st.Bell = []string{"off", "system", "visual"}[idx]
			m.changed()
		})
	})
	m.row(c, "桌面通知", "程序通过 OSC 9 / 99 请求的通知。", func() {
		m.bind(ui.Switch(c, &st.Notifications))
	})
	m.row(c, "剪贴板写入", "程序通过 OSC 52 写入剪贴板时如何处理。", func() {
		idx := 0
		switch st.ClipboardAccess {
		case "allow":
			idx = 1
		case "block":
			idx = 2
		}
		m.bind(ui.Segmented(c, &idx, "询问", "允许", "拒绝")).OnChange(func() {
			st.ClipboardAccess = []string{"ask", "allow", "block"}[idx]
			m.changed()
		})
	})
}

// settingsStartup draws the 启动 page.
func (m *Terminal) settingsStartup(c *ui.Context) {
	st := &m.st.st.Settings
	t := c.Theme()
	m.group(c, "Shell")
	m.row(c, "Shell 路径", "留空使用 $SHELL（Windows 上是 PowerShell）。", func() {
		m.bind(ui.TextInput(c, &st.ShellPath).Placeholder("$SHELL"))
	})
	m.row(c, "启动目录", "", func() {
		idx := 0
		switch st.StartDir {
		case "home":
			idx = 1
		case "custom":
			idx = 2
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			m.bind(ui.Segmented(c, &idx, "上次目录", "主目录", "自定义")).OnChange(func() {
				st.StartDir = []string{"remember", "home", "custom"}[idx]
				m.changed()
			})
			if button := ui.Button(c, "选择…"); button.Clicked() {
				if dir, ok := m.chooseDirectory("选择终端启动目录", st.StartDirPath); ok {
					st.StartDir = "custom"
					st.StartDirPath = dir
					m.changed()
				}
			}
			if st.StartDir == "custom" && st.StartDirPath != "" {
				ui.Text(c, st.StartDirPath).FontSize(11).TextColor(t.TextMuted).SingleLine().Tooltip(st.StartDirPath)
			}
		})
	})
	m.row(c, "启动命令", "每行一条，新开的 shell 启动后逐条输入。", func() {
		m.bind(ui.TextArea(c, &st.StartupCommands).Height(88).FillWidth().
			Placeholder("export LANG=en_US.UTF-8"))
	})
}

// settingsTabs draws the 标签 page.
func (m *Terminal) settingsTabs(c *ui.Context) {
	st := &m.st.st.Settings
	m.group(c, "标签")
	m.row(c, "标题来源", "自动：程序设置的标题优先，其次是目录名。", func() {
		idx := 0
		switch st.TabTitle {
		case "directory":
			idx = 1
		case "title":
			idx = 2
		}
		m.bind(ui.Segmented(c, &idx, "自动", "目录名", "程序标题")).OnChange(func() {
			st.TabTitle = []string{"auto", "directory", "title"}[idx]
			m.changed()
		})
	})
	m.row(c, "显示序号", "", func() { m.bind(ui.Switch(c, &st.TabNumbers)) })
	m.row(c, "双击重命名", "", func() { m.bind(ui.Switch(c, &st.TabRename)) })
	m.row(c, "关闭时确认", "shell 仍在运行时先问一句。", func() { m.bind(ui.Switch(c, &st.TabConfirm)) })
	m.row(c, "总是显示关闭按钮", "", func() { m.bind(ui.Switch(c, &st.TabCloseButton)) })
}

// settingsShortcuts lists the keys the plugin binds.
func (m *Terminal) settingsShortcuts(c *ui.Context) {
	t := c.Theme()
	line := func(keys, what string) {
		ui.Row(c).Gap(10).Children(func() {
			ui.Text(c, keys).FontSize(11.5).Font("monospace").Width(230)
			ui.Text(c, what).FontSize(11.5).TextColor(t.TextMuted)
		})
	}
	m.group(c, "标签")
	line(modLabel("T"), "新建终端")
	line(modLabel("⇧T"), "在此目录新建终端")
	line(modLabel("W"), "关闭标签")
	line("Ctrl+Tab / Ctrl+⇧Tab", "下一个 / 上一个标签")
	line(modLabel("⇧]")+" / "+modLabel("⇧["), "下一个 / 上一个标签")
	line(modLabel("1…9"), "选择第 N 个标签")
	m.group(c, "查看")
	line(modLabel("F"), "查找")
	line(modLabel("K"), "清屏")
	line("Shift+PageUp / PageDown", "向上 / 向下翻一页")
	line(modLabel("=")+" / "+modLabel("-")+" / "+modLabel("0"), "放大 / 缩小 / 复位字号")
	line("⌘C / ⌘V（Ctrl+⇧C / Ctrl+⇧V）", "复制 / 粘贴")
	line("⌘点击链接", "打开链接")
	m.group(c, "说明")
	ui.Text(c, "标签带右侧的放大镜和齿轮也做同样的事；终端里程序自己要用的键（Ctrl+C 等）保持原样。").
		FontSize(11).TextColor(t.TextMuted)
}

// fontsDir is where the user can drop font files the plugin registers.
func (m *Terminal) fontsDir() string {
	if m.opts.DataDir == "" {
		return "fonts"
	}
	return m.opts.DataDir + "/fonts"
}

// schemesDir is where the user's own scheme files live.
func (m *Terminal) schemesDir() string {
	if m.opts.DataDir == "" {
		return "schemes"
	}
	return m.opts.DataDir + "/schemes"
}

// modLabel writes a shortcut with the platform's own modifier.
func modLabel(key string) string {
	if shortcutMod() == ui.Super {
		return "⌘" + key
	}
	return "Ctrl+⇧" + key
}

// fallbackChip is one chosen fallback name, with a ✕ to drop it.
func (m *Terminal) fallbackChip(c *ui.Context, index int, name string) {
	t := c.Theme()
	chipRow := ui.Row(c).Height(24).Radius(5).Padding(2, 6).Gap(4).AlignItems(ui.Center).
		Background(t.SurfacePressed)
	chipRow.Tooltip(name)
	chipRow.Children(func() {
		ui.Text(c, shorten(name, 16)).FontSize(11.5).SingleLine()
		x := ui.Row(c).Size(14, 14).Radius(3).AlignItems(ui.Center).Justify(ui.Center)
		x.Label("移除回退字体 " + name)
		if x.Hovered() {
			x.Background(t.SurfaceHover)
		}
		if x.Clicked() {
			m.st.st.Settings.FontFallbacks = append(
				append(stringList(nil), m.st.st.Settings.FontFallbacks[:index]...),
				m.st.st.Settings.FontFallbacks[index+1:]...)
			m.changed()
		}
		x.Children(func() { ui.Icon(c, closeIcon).Size(9, 9).TextColor(t.TextMuted) })
	})
}

// installedFamilies lists the fonts this machine has, monospaced ones first.
var (
	familiesOnce   sync.Once
	familiesCached []ui.FontFamily
)

func installedFamilies() []ui.FontFamily {
	familiesOnce.Do(func() {
		fams := append([]ui.FontFamily(nil), ui.FontFamilies()...)
		sort.SliceStable(fams, func(i, j int) bool {
			if fams[i].Monospaced != fams[j].Monospaced {
				return fams[i].Monospaced
			}
			return strings.ToLower(fams[i].Name) < strings.ToLower(fams[j].Name)
		})
		familiesCached = fams
	})
	return familiesCached
}

// fontOverlay is the font chooser the 字体 row opens: the machine's families,
// monospaced ones first, with a search.
func (m *Terminal) fontOverlay(c *ui.Context) {
	if !m.fontOpen {
		return
	}
	t := c.Theme()
	open := true
	winW, winH := c.Size()
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(minF(460, winW-80)).Height(clampF(winH-180, 320, 520)).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "选择字体").FontSize(16).Bold().Grow(1)
				close := ui.Row(c).Size(24, 24).Radius(5).AlignItems(ui.Center).Justify(ui.Center)
				close.Label("关闭字体选择")
				if close.Hovered() {
					close.Background(t.SurfaceHover)
				}
				if close.Clicked() {
					open = false
				}
				close.Children(func() { ui.Icon(c, closeIcon).Size(12, 12).TextColor(t.TextMuted) })
			})
			field := ui.TextInput(c, &m.fontQuery).Placeholder("搜索字体…").AutoFocus()
			field.OnChange(func() { m.invalidate() })
			ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).Gap(1).Children(func() {
					m.fontRow(c, "", "默认（系统等宽）", true)
					query := strings.ToLower(strings.TrimSpace(m.fontQuery))
					shown := 0
					for _, fam := range installedFamilies() {
						if query != "" && !strings.Contains(strings.ToLower(fam.Name), query) {
							continue
						}
						if shown >= 300 {
							break
						}
						shown++
						m.fontRow(c, fam.Name, fam.Name, fam.Monospaced)
					}
				})
			})
			ui.Row(c).Children(func() {
				ui.Text(c, "图标（Nerd Font）不在主字体里时，会在「字体回退」里找；可装上例如 brew install --cask font-meslo-lg-nerd-font。").
					FontSize(10.5).TextColor(t.TextMuted)
			})
		})
	})
	if !open {
		m.fontOpen = false
		m.focusTerminal()
		m.invalidate()
	}
}

// fallbackOverlay picks the fallback fonts: the installed families, each one a
// check box that adds or removes it.
func (m *Terminal) fallbackOverlay(c *ui.Context) {
	if !m.fontFallbackOpen {
		return
	}
	t := c.Theme()
	open := true
	winW, winH := c.Size()
	ui.Modal(c, &open, func() {
		ui.Column(c).Width(minF(460, winW-80)).Height(clampF(winH-180, 320, 520)).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
				ui.Text(c, "选择回退字体").FontSize(16).Bold().Grow(1)
				close := ui.Row(c).Size(24, 24).Radius(5).AlignItems(ui.Center).Justify(ui.Center)
				close.Label("关闭回退字体选择")
				if close.Hovered() {
					close.Background(t.SurfaceHover)
				}
				if close.Clicked() {
					open = false
				}
				close.Children(func() { ui.Icon(c, closeIcon).Size(12, 12).TextColor(t.TextMuted) })
			})
			field := ui.TextInput(c, &m.fontQuery).Placeholder("搜索字体…").AutoFocus()
			field.OnChange(func() { m.invalidate() })
			ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).Gap(1).Children(func() {
					query := strings.ToLower(strings.TrimSpace(m.fontQuery))
					shown := 0
					for _, fam := range installedFamilies() {
						if query != "" && !strings.Contains(strings.ToLower(fam.Name), query) {
							continue
						}
						if shown >= 300 {
							break
						}
						shown++
						m.fallbackRow(c, fam.Name, fam.Monospaced)
					}
				})
			})
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, "清空").Clicked() {
					m.st.st.Settings.FontFallbacks = nil
					m.changed()
				}
				ui.Text(c, "主字体缺的字形按这些顺序往后找；留空只用自动列表。").
					FontSize(10.5).TextColor(t.TextMuted).Grow(1)
				if ui.PrimaryButton(c, "完成").Clicked() {
					open = false
				}
			})
		})
	})
	if !open {
		m.fontFallbackOpen = false
		m.focusTerminal()
		m.invalidate()
	}
}

// fallbackRow is one installed family in the fallback chooser, a check box.
func (m *Terminal) fallbackRow(c *ui.Context, name string, mono bool) {
	t := c.Theme()
	chosen := containsString(m.st.st.Settings.FontFallbacks, name)
	row := ui.Row(c).Height(28).Padding(4, 8).Radius(5).Gap(8).AlignItems(ui.Center)
	row.Cursor(ui.CursorPointer)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	if row.Clicked() {
		if chosen {
			out := make(stringList, 0, len(m.st.st.Settings.FontFallbacks))
			for _, n := range m.st.st.Settings.FontFallbacks {
				if n != name {
					out = append(out, n)
				}
			}
			m.st.st.Settings.FontFallbacks = out
		} else {
			m.st.st.Settings.FontFallbacks = append(m.st.st.Settings.FontFallbacks, name)
		}
		m.changed()
	}
	row.Children(func() {
		if chosen {
			ui.Text(c, "✓").FontSize(12).TextColor(t.Accent).Width(14)
		} else {
			ui.Spacer(c).Width(14)
		}
		ui.Text(c, name).FontSize(12.5).SingleLine().Grow(1)
		if mono {
			ui.Text(c, "等宽").FontSize(10).TextColor(t.TextMuted)
		}
	})
}

// fontRow is one family in the chooser; the chosen one is tinted.
func (m *Terminal) fontRow(c *ui.Context, name, label string, mono bool) {
	t := c.Theme()
	row := ui.Row(c).Height(28).Padding(4, 8).Radius(5).Gap(8).AlignItems(ui.Center)
	row.Cursor(ui.CursorPointer)
	if m.st.st.Settings.FontFamily == name {
		row.Background(t.SurfaceHover)
	} else if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	if row.Clicked() {
		m.st.st.Settings.FontFamily = name
		m.changed()
		m.fontOpen = false
		m.focusTerminal()
	}
	row.Children(func() {
		if m.st.st.Settings.FontFamily == name {
			ui.Text(c, "✓").FontSize(12).TextColor(t.Accent).Width(14)
		} else {
			ui.Spacer(c).Width(14)
		}
		ui.Text(c, label).FontSize(12.5).SingleLine().Grow(1)
		if mono {
			ui.Text(c, "等宽").FontSize(10).TextColor(t.TextMuted)
		}
	})
}

// bind attaches the save-and-apply step to a control, and returns it so the
// caller can keep chaining.
func (m *Terminal) bind(e ui.Element) ui.Element {
	return e.OnChange(func() { m.changed() })
}
