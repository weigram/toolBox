package switchHost

// Overlays — adapted from SwitchHosts-mygo internal/uiapp/overlays.go:
// confirm dialog, new/edit entry form, preferences, about.

import (
	"path/filepath"
	"strconv"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (a *App) overlays(c *ui.Context, t *ui.Theme) {
	if f := a.nodeForm; f != nil {
		open := true
		if ui.Modal(c, &open, func() { a.nodeFormView(c, t, f) }).Dismissed() || !open {
			a.nodeForm = nil
		}
	}
	if a.showPrefs {
		ui.Modal(c, &a.showPrefs, func() { a.prefsView(c, t) })
	}
	if a.showAbout {
		ui.Modal(c, &a.showAbout, func() { a.aboutView(c, t) })
	}
	// The confirmation dialog is drawn LAST so it always sits above every
	// other overlay (a confirm opened from inside a modal must not be hidden
	// behind it).
	if a.confirmOpen {
		switch ui.AlertDialog(c, &a.confirmOpen,
			a.confirmTitle, a.confirmMessage, "取消", a.confirmOK) {
		case 1:
			a.runConfirm()
		case 0, ui.AlertDismissed:
			a.confirmAction = nil
			a.confirmOpen = false
		}
	}
}

func modalHeader(c *ui.Context, t *ui.Theme, title, subtitle string) {
	ui.Column(c).Gap(2).FillWidth().Children(func() {
		ui.Text(c, title).FontSize(18).Bold()
		if subtitle != "" {
			ui.Text(c, subtitle).FontSize(11).TextColor(t.TextMuted).Wrap()
		}
	})
}

// modalButtons puts the actions at the right edge. Empty saveLabel = read-only
// panel with one Close button.
func (a *App) modalButtons(c *ui.Context, saveLabel string, save, cancel func()) {
	ui.Row(c).Gap(8).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Box(c).Grow(1)
		if saveLabel == "" {
			if ui.PrimaryButton(c, "关闭").Clicked() {
				cancel()
			}
			return
		}
		if ui.Button(c, "取消").Clicked() {
			cancel()
		}
		if ui.PrimaryButton(c, saveLabel).Clicked() {
			save()
		}
	})
}

func prefHeading(c *ui.Context, t *ui.Theme, s string) {
	ui.Text(c, s).FontSize(12).Bold().TextColor(t.Accent)
}

// prefHeadingTip is a section heading with a circled "i" whose tooltip
// summarises what the section's settings do.
func prefHeadingTip(c *ui.Context, t *ui.Theme, s, tip string) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		ui.Text(c, s).FontSize(12).Bold().TextColor(t.Accent)
		infoTip(c, t, tip)
	})
}

// infoTip draws the small circled "i" that explains a setting on hover.
func infoTip(c *ui.Context, t *ui.Theme, tip string) {
	ui.Icon(c, infoIcon).Size(13, 13).TextColor(t.TextMuted).Tooltip(tip)
}

// withTip puts a control and its explanatory icon on one row.
func withTip(c *ui.Context, t *ui.Theme, tip string, control func()) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		control()
		infoTip(c, t, tip)
	})
}

func prefNote(c *ui.Context, t *ui.Theme, s string) {
	ui.Text(c, s).FontSize(11).TextColor(t.TextMuted).Wrap()
}

func (a *App) formError(c *ui.Context, t *ui.Theme, s string) {
	if s == "" {
		return
	}
	ui.Text(c, s).FontSize(11).TextColor(t.Danger).Wrap()
}

// ---------------------------------------------------------------------------
// New / edit entry
// ---------------------------------------------------------------------------

func (a *App) nodeFormView(c *ui.Context, t *ui.Theme, f *nodeForm) {
	ui.Column(c).Gap(10).Width(540).Children(func() {
		head, sub := "新建 hosts 条目", "选择要加入树的内容类型。"
		if f.editing {
			head, sub = "编辑 hosts 条目", "修改标题与类型设置。"
		}
		modalHeader(c, t, head, sub)

		ui.TextInput(c, &f.title).Label("标题").Placeholder("我的 hosts").FillWidth()

		if f.editing {
			prefHeading(c, t, "类型："+a.kindLabel(f.kind)+"（创建后不可更改）")
		} else {
			if ui.Segmented(c, &f.kind, "本地", "远程", "文件夹", "组合").
				Label("类型").Changed() {
				f.err = ""
			}
		}

		switch f.kind {
		case 1: // remote
			ui.TextInput(c, &f.url).Label("URL").
				Placeholder("https://example.com/hosts").FillWidth()
			ui.TextInput(c, &f.interval).
				Label("刷新间隔（秒；0 表示手动）").Width(240)
			prefNote(c, t, "远程条目会拉取该 URL 的内容作为其 hosts 文本。")
		case 2: // folder
			labels := a.choiceModeLabels()
			fm, _ := strconv.Atoi(f.folderMode)
			chosen := labels[modeOfIndex(fm)]
			if ui.Select(c, &chosen, labels).Width(260).Label("选择模式").Changed() {
				f.folderMode = strconv.Itoa(modeOfIndex(indexOf(labels, chosen)))
			}
			prefNote(c, t, "文件夹本身不保存 hosts 内容，仅用于分组条目。")
		case 3: // group
			ui.TextArea(c, &f.include).Label("包含的条目 ID（每行一个）").
				MinHeight(100).FillWidth()
			prefNote(c, t, "组合会合并所列条目的内容。")
		default: // local
			if f.editing {
				a.contentFileRow(c, t, f.id)
			} else {
				prefNote(c, t, "内容存于 entries/<id>.hosts，创建后可编辑。")
			}
		}

		a.formError(c, t, f.err)
		a.modalButtons(c, "保存", a.SaveNodeForm, func() { a.nodeForm = nil })
	})
}

func (a *App) kindLabel(kind int) string {
	switch kind {
	case 1:
		return "远程"
	case 2:
		return "文件夹"
	case 3:
		return "组合"
	default:
		return "本地"
	}
}

// ---------------------------------------------------------------------------
// Preferences
// ---------------------------------------------------------------------------

func (a *App) prefsView(c *ui.Context, t *ui.Theme) {
	p := &a.prefs
	ui.Column(c).Gap(10).Width(560).Children(func() {
		modalHeader(c, t, "偏好设置", "")
		ui.Scroll(c).MaxHeight(420).FillWidth().Children(func() {
			ui.Column(c).Gap(12).FillWidth().Children(func() {
				prefHeadingTip(c, t, "Hosts 文件",
					"写入系统 hosts 的方式：追加模式只替换标记段并保留其它内容；覆盖模式整份重写。")
				writeIdx := 0
				if p.writeMode == "overwrite" {
					writeIdx = 1
				}
				withTip(c, t,
					"追加：保留文件里原有内容，只替换 # --- SWITCHHOSTS_CONTENT --- 标记段。覆盖：用聚合结果重写整个文件。",
					func() {
						if ui.Segmented(c, &writeIdx,
							"追加快（带标记段）", "覆盖整个文件").
							Label("写入模式").Changed() {
							if writeIdx == 1 {
								p.writeMode = "overwrite"
							} else {
								p.writeMode = "append"
							}
						}
					})
				withTip(c, t,
					"按域名去重（IPv4 与 IPv6 分开统计）：保留第一条，重复的写成 # invalid hosts (repeated) 注释。",
					func() {
						ui.Checkbox(c, &p.removeDuplicates, "聚合时移除重复记录")
					})
				withTip(c, t,
					"应用 hosts 成功后执行的 shell 命令，例如刷新 DNS 或重启服务。",
					func() {
						ui.TextInput(c, &p.cmd).Label("应用 hosts 后执行的命令").
							Placeholder("可选 shell 命令").FillWidth()
					})
				ui.Divider(c)

				prefHeading(c, t, "外观与选择")
				themes := []string{"system", "light", "dark"}
				themeIdx := indexOf(themes, p.theme)
				withTip(c, t, "跟随系统 / 浅色 / 深色；改动会立即预览，点取消会还原。",
					func() {
						if ui.Segmented(c, &themeIdx, "跟随系统", "浅色", "深色").
							Label("外观").Changed() {
							p.theme = themes[themeIdx]
							a.applyTheme(p.theme) // preview; 取消 puts it back
						}
					})
				choiceIdx := 0
				if p.choiceMode == "2" {
					choiceIdx = 1
				}
				withTip(c, t,
					"单选：启用一个条目时自动关闭同级的其它条目。多选：可以同时启用多个。",
					func() {
						if ui.Segmented(c, &choiceIdx, "单选", "多选").
							Label("默认选择模式").Changed() {
							if choiceIdx == 1 {
								p.choiceMode = "2"
							} else {
								p.choiceMode = "1"
							}
						}
					})
				withTip(c, t, "勾选后，打开或关闭文件夹会同时作用于它下面所有条目。",
					func() {
						ui.Checkbox(c, &p.switchAllChildren, "切换文件夹时联动其全部子项")
					})
				ui.Divider(c)

				// 免密写入只有 macOS 有（sudoers + 辅助脚本）；别的平台靠
				// pkexec / UAC，这一行就不出现。
				if silentSudoAvailable {
					prefHeading(c, t, "写入权限")
					a.permissionRow(c, t)
					ui.Divider(c)
				}

				prefHeading(c, t, "启动")
				withTip(c, t, "启动应用时自动拉取所有远程条目的内容。",
					func() {
						ui.Checkbox(c, &p.refreshOnStartup, "启动时刷新远程条目")
					})
			})
		})
		a.formError(c, t, p.err)
		// About and "open data folder" live here rather than in the toolbar.
		ui.Row(c).Gap(8).FillWidth().AlignItems(ui.Center).Children(func() {
			if ui.Button(c, "打开数据目录").Tooltip(a.svc.DataDir()).Clicked() {
				a.openDataDir()
			}
			if ui.Button(c, "关于").Clicked() {
				a.showAbout = true
			}
			ui.Box(c).Grow(1)
			if ui.Button(c, "取消").Clicked() {
				p.theme = a.themeBefore
				a.applyTheme(p.theme)
				p.err = ""
				a.showPrefs = false
			}
			if ui.PrimaryButton(c, "保存").Clicked() {
				a.SavePreferences()
			}
		})
	})
}

// ---------------------------------------------------------------------------
// About
// ---------------------------------------------------------------------------

func (a *App) aboutView(c *ui.Context, t *ui.Theme) {
	ui.Column(c).Gap(8).Width(480).Children(func() {
		ui.Text(c, "Switch Hosts").FontSize(20).Bold()
		ui.Text(c, "基于 MyGo 原生 UI，用纯 Go 重写的 SwitchHosts 5（移植为 toolBox 插件）。").
			TextColor(t.TextMuted).Wrap()
		ui.Divider(c)
		aboutRow(c, t, "界面", "MyGo 原生控件 · ui/editor 编辑器")
		aboutRow(c, t, "数据布局", "v5：manifest.json / entries/<id>.hosts / internal/config.json / internal/state.json")
		aboutRow(c, t, "来源", "SatanKiss/SwitchHost-mygo（oldj/SwitchHosts 5 的纯 Go 重写）")
		aboutRow(c, t, "数据目录", a.svc.DataDir())
		ui.Divider(c)
		prefNote(c, t, "读写与 SwitchHosts 5 相同的 v5 布局，可与原程序互相切换而无需导出。")
		a.modalButtons(c, "", nil, func() { a.showAbout = false })
	})
}

func aboutRow(c *ui.Context, t *ui.Theme, k, v string) {
	ui.Row(c).Gap(10).FillWidth().Children(func() {
		ui.Text(c, k).FontSize(11).Bold().TextColor(t.TextMuted).Width(94)
		ui.Text(c, v).FontSize(11).Grow(1).Wrap()
	})
}

// fmtInt formats like fmt.Sprintf but tolerates a literal string.
func fmtInt(format string, args ...any) string {
	if len(args) == 0 {
		return format
	}
	return sprintf(format, args...)
}

// contentFileRow shows a local entry's on-disk content file as an icon plus
// its full path. Clicking the icon or the path reveals and selects that file in
// the OS file manager (Finder / Explorer).
func (a *App) contentFileRow(c *ui.Context, t *ui.Theme, id string) {
	full := filepath.Join(a.svc.Paths().EntriesDir, id+".hosts")
	reveal := func() {
		if a.win == nil {
			return
		}
		mygo.Shell.ShowItemInFolder(full)
	}
	// The dialog column is 540 wide; the path is capped so it ellipsizes inside
	// the card instead of running past its right edge.
	const pathWidth = 456
	row := ui.Row(c).Gap(8).AlignItems(ui.Center)
	row.Label("在文件管理器显示 " + full).Tooltip(full)
	if row.Clicked() {
		reveal()
	}
	row.Children(func() {
		ui.Icon(c, fileIcon).Size(16, 16).TextColor(t.Text)
		ui.Text(c, full).FontSize(11).Font("monospace").TextColor(t.TextMuted).
			Width(pathWidth).SingleLine().Ellipsis("…")
	})
}

// permissionRow explains and controls the password-free apply helper. Without
// it every real change to /etc/hosts asks macOS for an admin password; with it
// installed (one prompt, once) applies are silent.
func (a *App) permissionRow(c *ui.Context, t *ui.Theme) {
	on := a.SilentHelperEnabled()
	ui.Column(c).Gap(6).FillWidth().Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if on {
				ui.Text(c, "免密写入：已启用").FontSize(12).Bold().TextColor(ui.RGB(0x2f, 0xa8, 0x7a))
			} else {
				ui.Text(c, "免密写入：未启用").FontSize(12).Bold().TextColor(t.TextMuted)
			}
			// The longer explanation lives in the icon's tooltip, not in a
			// paragraph under the row.
			tip := "修改 hosts 时通过 " + silentHelperPath +
				" 静默写入 /etc/hosts（sudoers 规则仅授权该脚本，脚本自身校验输入）。"
			if !on {
				tip = "未启用时，每次实际改动 /etc/hosts 都会弹出一次 macOS 管理员密码（内容未变则不弹）。"
			}
			ui.Icon(c, infoIcon).Size(14, 14).TextColor(t.TextMuted).Tooltip(tip)
			ui.Box(c).Grow(1)
			if on {
				if ui.Button(c, "移除免密规则").Clicked() {
					a.askConfirm("移除免密写入？",
						"将删除 "+silentHelperPath+" 与 "+silentSudoersPath()+"，之后每次修改 hosts 会再次询问密码。",
						"移除", a.RemoveSilentHelper)
				}
			} else {
				if ui.PrimaryButton(c, "启用免密写入…").Clicked() {
					a.askConfirm("启用免密写入？",
						"将安装一个仅能写入 /etc/hosts 的辅助脚本，并添加一条 sudoers 免密规则。\n"+
							"安装需要一次管理员授权；之后修改 hosts 不再询问密码。",
						"安装", a.InstallSilentHelper)
				}
			}
		})
	})
}
