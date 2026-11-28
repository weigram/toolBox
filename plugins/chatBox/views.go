package chatbox

import (
	"github.com/egoist/mygo/ui"
)

// libraryView builds the list of every chat, from which one opens in the
// dock.
func (c *Chatbox) libraryView(ctx *ui.Context) {
	if !c.library {
		return
	}
	t := ctx.Theme()
	ui.Modal(ctx, &c.library, func() {
		ui.Column(ctx).Width(520).Gap(10).Children(func() {
			ui.Row(ctx).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Column(ctx).Gap(2).Children(func() {
					ui.Text(ctx, "聊天列表").FontSize(17).Bold()
					ui.Text(ctx, "选择后打开到左侧 Dock 栏").FontSize(12).TextColor(t.TextMuted)
				})
				if ui.PrimaryButton(ctx, "＋ 新建聊天").Clicked() {
					c.openEditor("", tabBasic)
				}
			})
			ui.Scroll(ctx).Height(400).Children(func() {
				ui.Column(ctx).Gap(2).Children(func() {
					for _, ch := range c.store.All() {
						c.libraryRow(ctx, ch)
					}
				})
			})
			ui.Row(ctx).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				if ui.Button(ctx, "恢复内置聊天").Tooltip(
					"把内置的 14 个网站加回列表：已经有的（按域名判断）不会重复加",
				).Clicked() {
					// 一个都没加，说明内置的都已经在列表里了，也要说一声。
					n := c.store.RestoreBuiltins()
					if n > 0 {
						_ = c.store.Save()
						c.toast("已恢复 " + itoa(n) + " 个内置聊天")
					} else {
						c.toast("内置聊天都在列表里了")
					}
					c.invalidate()
				}
				if ui.Button(ctx, "关闭").Clicked() {
					c.library = false
				}
			})
		})
	})
}

// libraryRow builds one chat of the library.
func (c *Chatbox) libraryRow(ctx *ui.Context, ch *Chat) {
	t := ctx.Theme()
	row := ui.Row(ctx).Key("lib:"+ch.ID).Padding(6, 8).Gap(10).Radius(8).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	if row.Clicked() {
		c.library = false
		c.activate(ch.ID)
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item("打开").Chosen() {
			c.library = false
			c.activate(ch.ID)
		}
		if m.Item("编辑聊天…").Chosen() {
			c.openEditor(ch.ID, tabBasic)
		}
		pin := c.pinAction(ch)
		if m.Item(pin.label).Chosen() {
			pin.run()
			if !ch.Pinned {
				c.library = false
			}
		}
		m.Separator()
		if m.Item("从列表中删除").Chosen() {
			c.deleteChat(ch.ID)
		}
	})
	row.Children(func() {
		c.avatar(ctx, ch, 28)
		ui.Column(ctx).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Text(ctx, ch.Name)
			ui.Text(ctx, hostOf(ch.URL)).FontSize(11).TextColor(t.TextMuted)
		})
		if c.store.IsOpen(ch.ID) {
			ui.Text(ctx, "已打开").FontSize(11).TextColor(t.TextMuted)
		}
		// 每行最后一个按钮：改名字、网址、图标、代理、CSS / JS。
		edit := ui.Row(ctx).Size(26, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
		edit.Label("编辑 " + ch.Name)
		edit.Tooltip("编辑 " + ch.Name)
		if edit.Hovered() {
			edit.Background(t.Surface)
		}
		if edit.Clicked() {
			c.library = false
			c.openEditor(ch.ID, tabBasic)
		}
		edit.Children(func() {
			ui.Icon(ctx, editIcon).Size(15, 15).TextColor(t.TextMuted)
		})
	})
}

// avatar builds a chat's icon, or the first letter of its name on a color
// the name picks while it has none.
func (c *Chatbox) avatar(ctx *ui.Context, ch *Chat, size float32) {
	if pic := c.icons.get(ch.Icon); pic != nil {
		ui.Image(ctx, pic).Size(size, size).Fit(ui.Contain).Radius(size / 2)
		return
	}
	ui.Row(ctx).Size(size, size).Radius(size / 2).
		Justify(ui.Center).AlignItems(ui.Center).
		Background(initialColor(ch.Name)).Children(func() {
		ui.Text(ctx, initialOf(ch.Name)).FontSize(size * 0.44).Bold().
			TextColor(ui.RGBA(255, 255, 255, 1))
	})
}

// editorView builds the editor of a chat: its name, URL and icon, and the
// CSS and JS the plugin injects into its pages.
func (c *Chatbox) editorView(ctx *ui.Context) {
	if !c.editor {
		return
	}
	t := ctx.Theme()
	d := &c.draft
	title := "新增聊天"
	if c.editingID != "" && c.store.Find(c.editingID) != nil {
		title = "编辑聊天"
	}
	ui.Modal(ctx, &c.editor, func() {
		ui.Column(ctx).Width(560).Gap(12).Children(func() {
			ui.Text(ctx, title).FontSize(18).Bold()
			ui.Tabs(ctx, &c.editorTab, "基本信息", "代理", "CSS 注入", "JS 注入")
			switch c.editorTab {
			case tabProxy:
				c.editorProxy(ctx)
			case tabCSS:
				c.editorCSS(ctx)
			case tabJS:
				c.editorJS(ctx)
			default:
				c.editorBasic(ctx, t)
			}
			switch {
			case d.Error != "":
				ui.Text(ctx, d.Error).FontSize(12).TextColor(t.Danger)
			case d.Message != "":
				ui.Text(ctx, d.Message).FontSize(12).TextColor(t.TextMuted)
			}
			ui.Row(ctx).Gap(8).Justify(ui.End).Children(func() {
				if ui.Button(ctx, "取消").Clicked() {
					c.editor = false
				}
				if ui.PrimaryButton(ctx, "保存").Clicked() {
					c.saveDraft()
				}
			})
		})
	})
}

// editorBasic builds the editor's name, URL and icon.
func (c *Chatbox) editorBasic(ctx *ui.Context, t *ui.Theme) {
	d := &c.draft
	ui.Column(ctx).Gap(10).Children(func() {
		ui.TextInput(ctx, &d.Name).Label("名称").Placeholder("聊天名称").AutoFocus()
		ui.Field(ctx, "网址", func() {
			ui.Row(ctx).Gap(6).Children(func() {
				ui.TextInput(ctx, &d.URL).Placeholder("https://chat.example.com").Grow(1)
				label := "识别"
				if d.Detecting {
					label = "识别中…"
				}
				if ui.Button(ctx, label).Disabled(d.Detecting).Tooltip("按网址识别名称和图标").Clicked() {
					c.detectDraft()
				}
			})
		})
		ui.Field(ctx, "图标", func() {
			ui.Row(ctx).Gap(12).AlignItems(ui.Center).Children(func() {
				if d.IconPic != nil {
					ui.Image(ctx, d.IconPic).Size(44, 44).Fit(ui.Contain).Radius(12)
				} else {
					ui.Row(ctx).Size(44, 44).Radius(12).Border(1, t.Border).
						Justify(ui.Center).AlignItems(ui.Center).Children(func() {
						ui.Text(ctx, initialOf(d.Name)).FontSize(18).TextColor(t.TextMuted)
					})
				}
				ui.Column(ctx).Gap(6).Children(func() {
					ui.Row(ctx).Gap(6).Children(func() {
						if ui.Button(ctx, "上传图标").Clicked() {
							c.uploadIcon()
						}
						if ui.Button(ctx, "清除").Disabled(d.IconName == "").Clicked() {
							c.clearIcon()
						}
					})
					ui.Text(ctx, "可从网址识别，或上传 PNG、SVG、GIF、ICO").FontSize(11).TextColor(t.TextMuted)
				})
			})
		})
		ui.Collapsible(ctx, "高级选项", &d.Advanced, func() {
			ui.Column(ctx).Gap(10).Children(func() {
				ui.Field(ctx, "User-Agent", func() {
					ui.TextInput(ctx, &d.UserAgent).Placeholder("留空使用系统默认").Grow(1)
				})
				ui.Field(ctx, "缩放", func() {
					ui.Select(ctx, &d.Zoom, []string{"80%", "90%", "100%", "110%", "125%", "150%"}).Width(120)
				})
				ui.Checkbox(ctx, &d.Isolated, "独立会话：Cookie 与缓存和其他聊天分开")
				ui.Checkbox(ctx, &d.AllFrames, "CSS 与 JS 也注入页面里的 iframe")
			})
		})
	})
}

// editorProxy builds the editor's proxy: how the chat's pages reach the
// network, and the hosts that skip its proxy.
func (c *Chatbox) editorProxy(ctx *ui.Context) {
	d := &c.draft
	t := ctx.Theme()
	ui.Column(ctx).Gap(10).Children(func() {
		ui.Field(ctx, "代理", func() {
			ui.Select(ctx, &d.ProxyMode, proxyModes).Width(160)
		})
		if d.ProxyMode == proxyModes[2] {
			ui.Field(ctx, "代理地址", func() {
				ui.TextInput(ctx, &d.ProxyURL).
					Placeholder("http://127.0.0.1:7890 或 socks5://127.0.0.1:1080").Grow(1)
			})
			ui.Field(ctx, "不走代理", func() {
				ui.TextArea(ctx, &d.Bypass).Height(80).Lines(2, 6).
					Placeholder("每行一个域名，子域也算，例如\nlocalhost\n*.我司内网")
			})
		}
		ui.Text(ctx, "这个聊天页面里的所有请求都从这份代理出去，第三方域名（CDN、登录、"+
			"接口）也在内；别的聊天各按各的设置。需要 macOS 14 或更新。").
			FontSize(11).TextColor(t.TextMuted)
		if d.ProxyMode != proxyModes[0] {
			ui.Text(ctx, "走代理（或直连）的聊天会换成它自己的会话：Cookie 和登录状态与其它"+
				"聊天分开，原来共享会话里的登录看不到，需要在这个聊天里重新登录一次。").
				FontSize(11).TextColor(t.TextMuted)
		}
	})
}

// editorCSS builds the editor's style sheet.
func (c *Chatbox) editorCSS(ctx *ui.Context) {
	d := &c.draft
	t := ctx.Theme()
	ui.Column(ctx).Gap(8).Children(func() {
		ui.Text(ctx, "加载页面时注入下面的 CSS，可用于隐藏元素、调整布局。").
			FontSize(12).TextColor(t.TextMuted)
		ui.TextArea(ctx, &d.CSS).Height(300).Font("monospace").
			Placeholder("/* 例如 */\nheader, nav { display: none !important; }")
	})
}

// editorJS builds the editor's script.
func (c *Chatbox) editorJS(ctx *ui.Context) {
	d := &c.draft
	t := ctx.Theme()
	ui.Column(ctx).Gap(8).Children(func() {
		ui.Text(ctx, "页面就绪（DOMContentLoaded）后在页面中运行下面的 JS。").
			FontSize(12).TextColor(t.TextMuted)
		ui.TextArea(ctx, &d.JS).Height(300).Font("monospace").
			Placeholder("// 例如：自动展开输入框\nconst box = document.querySelector('textarea');\nbox && box.focus();")
	})
}
