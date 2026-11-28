package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// settingsView builds the settings dialog: the global shortcut that shows
// and hides the window, whether the page row shows, where the app searches
// from, and where it keeps its files.
func (a *app) settingsView(c *ui.Context) {
	if !a.settings {
		return
	}
	t := c.Theme()
	ui.Modal(c, &a.settings, func() {
		ui.Column(c).Width(520).Gap(12).Children(func() {
			ui.Text(c, "设置").FontSize(18).Bold()
			ui.Field(c, "全局快捷键", func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					a.shortcutRecorder(c)
					// 打开启用时先问系统能不能拿到这个组合：拿不到就先弹框，
					// 确认之后才真的打开。
					on := a.setShortcutOn
					sw := ui.Switch(c, &on)
					// 给开关一个名字：读屏和测试都按它找控件。
					sw.Label("启用快捷键")
					if sw.Changed() {
						if on {
							a.tryEnable()
						} else {
							a.setShortcutOn, a.recError = false, ""
						}
					}
					ui.Text(c, "启用").TextColor(t.TextMuted)
				})
			})
			ui.Divider(c)
			ui.Field(c, "数据目录", func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, a.dataDir).FontSize(11).TextColor(t.TextMuted).Grow(1)
					if ui.Button(c, "打开").Clicked() {
						if err := mygo.Shell.OpenPath(a.dataDir); err != nil {
							a.toast("打不开数据目录：" + err.Error())
						}
					}
				})
			})
			switch {
			case a.settingsErr:
				ui.Text(c, a.settingsMsg).FontSize(12).TextColor(t.Danger)
			case a.settingsMsg != "":
				ui.Text(c, a.settingsMsg).FontSize(12).TextColor(t.TextMuted)
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.settings = false
					a.recording, a.confirmShortcut = false, false
					// The shortcut claimed while the dialog was open is
					// the stored one again.
					_ = a.registerShortcut()
				}
				if ui.PrimaryButton(c, "保存").Clicked() {
					a.saveSettings()
				}
			})
		})
	})
}

// shortcutRecorder is the box that records the global shortcut: a click
// starts listening, the keys that follow become the accelerator, and Esc
// puts the recording away.
func (a *app) shortcutRecorder(c *ui.Context) {
	t := c.Theme()
	box := ui.Row(c).Width(230).Height(30).Radius(t.Radius+2).
		AlignItems(ui.Center).Padding(2, 10).Gap(8)
	box.Label("快捷键")
	if a.recording {
		box.Border(2, t.Accent)
		box.Background(t.Background)
	} else {
		box.Border(1, t.Border)
		box.Background(t.Background)
	}
	if box.Clicked() && !a.recording {
		a.recording, a.recFocused, a.recError = true, false, ""
	}
	if a.recording {
		// The recorder takes the keys as they come, so Tab and the arrows
		// do not move the focus away while it listens. It takes the focus
		// once, as it starts: asking for it on every frame would keep the
		// view asking for frames.
		if !a.recFocused {
			a.recFocused = true
			box.Focus()
		}
		box.HandleInput(a.recordKey)
	}
	box.Children(func() {
		text := displayAccel(a.setShortcut)
		if a.recording {
			text = "按下组合键…"
		}
		ui.Text(c, text).FontSize(12).TextColor(t.Text)
		ui.Row(c).Grow(1)
		if !a.recording {
			ui.Text(c, "录制").FontSize(11).TextColor(t.Accent)
		}
	})
}

// confirmShortcutView asks about an accelerator the system refused: another
// application holds it, most of the time, and the user may still want it
// for when that application quits.
func (a *app) confirmShortcutView(c *ui.Context) {
	if !a.confirmShortcut {
		return
	}
	t := c.Theme()
	ui.Modal(c, &a.confirmShortcut, func() {
		ui.Column(c).Width(430).Gap(10).Children(func() {
			title := "快捷键可能被占用"
			if a.confirmForEnable {
				title = "这个快捷键用不了"
			}
			ui.Text(c, title).FontSize(16).Bold()
			ui.Text(c, displayAccel(a.recPending)+"（"+a.recPending+"）").FontSize(13)
			body := conflictReason(a.recError) + "。仍然保存的话，等它空出来就会生效；" +
				"在这之前按它不会有反应。"
			if a.confirmForEnable {
				body = conflictReason(a.recError) + "。现在打开也不会生效；" +
					"可以先关掉它，或者等那个应用放开这个组合再来开。"
			}
			ui.Text(c, body).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if a.confirmForEnable {
					if ui.Button(c, "先不开").Clicked() {
						a.confirmShortcut, a.confirmForEnable, a.recPending = false, false, ""
						a.setShortcutOn = false
					}
					if ui.PrimaryButton(c, "仍然启用").Clicked() {
						a.confirmForEnable = false
						a.enableRecorded()
					}
					return
				}
				if ui.Button(c, "换一个").Clicked() {
					a.confirmShortcut, a.recPending = false, ""
					a.recording = true
				}
				if ui.PrimaryButton(c, "仍然保存").Clicked() {
					a.confirmShortcut = false
					a.keepRecorded()
				}
			})
		})
	})
}

// chatboxSettingsView builds the chatBox plugin's own settings dialog: the
// address bar toggle and the search URL, which are the plugin's, not the
// platform's. It is what the chatBox row's gear in the plugin manager opens.
func (a *app) chatboxSettingsView(c *ui.Context) {
	if !a.chatboxSettingsOpen {
		return
	}
	ui.Modal(c, &a.chatboxSettingsOpen, func() {
		ui.Column(c).Width(520).Gap(12).Children(func() {
			ui.Text(c, "chatBox 设置").FontSize(18).Bold()
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Switch(c, &a.setToolbar).Label("显示地址栏")
				ui.Text(c, "显示地址栏")
			})
			ui.Divider(c)
			ui.Field(c, "搜索用网址", func() {
				ui.TextInput(c, &a.setSearch).Placeholder(defaultSearchURL).Grow(1)
			})
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(c, "取消").Clicked() {
					a.chatboxSettingsOpen = false
				}
				if ui.PrimaryButton(c, "保存").Clicked() {
					a.saveChatboxSettings()
				}
			})
		})
	})
}
