package main

import (
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"toolbox/plugins/launcher"
)

// The manager for the Apps (launcher) plugin: the small dialog its gear in the
// plugin manager opens, where a user adds the local web apps that run inside
// toolBox, edits them, and removes the ones they do not want.

// launcherDraft is the app the form is typing, before it is saved. Editing holds
// the app being changed (empty when adding), and IconSrc the picture to copy
// into the app's folder (empty keeps whatever icon it has).
type launcherDraft struct {
	Name    string
	URL     string
	IconSrc string
	// ShowAddressBar is the "显示地址栏" switch for a web app (default on).
	ShowAddressBar bool
	// addrInit makes a new draft default the switch on.
	addrInit bool
	Editing  string
	Err      string
}

// openLauncherManager opens the app manager, resetting the draft.
func (a *app) openLauncherManager() {
	a.pluginsOpen = false
	a.launcherDraft = launcherDraft{}
	a.launcherOpen = true
	a.launcherFormMode = false // the list
	a.launcherBackToPlugins = true
}

// openLauncherAddForm opens the add/edit form alone (no list), for a new app.
func (a *app) openLauncherAddForm() {
	a.launcherDraft = launcherDraft{}
	a.launcherOpen = true
	a.launcherFormMode = true
}

// openLauncherEditor opens the app manager with one app already in the form,
// which is what an app plugin's gear in the plugin manager does.
func (a *app) openLauncherEditor(id string) {
	l := a.platform.launcher()
	if l == nil {
		return
	}
	app := l.Find(id)
	if app == nil {
		a.openLauncherManager()
		return
	}
	a.pluginsOpen = false
	a.launcherOpen = true
	a.launcherBackToPlugins = true
	a.editLauncherApp(app)
}

// launcherManagerView builds the Apps manager: the apps there are (each with
// 编辑 and 移除), and a form that adds one or edits the chosen one.
func (a *app) launcherManagerView(c *ui.Context) {
	if !a.launcherOpen {
		// Closed from the plugin manager: hand the window back to it.
		if a.launcherBackToPlugins {
			a.launcherBackToPlugins = false
			a.pluginsOpen = true
			if a.win != nil {
				a.win.Invalidate()
			}
		}
		return
	}
	t := c.Theme()
	l := a.platform.launcher()
	ui.Modal(c, &a.launcherOpen, func() {
		ui.Column(c).Width(600).Gap(12).Children(func() {
			if a.launcherFormMode {
				a.launcherFormPane(c, t, l)
			} else {
				a.launcherListPane(c, t, l)
			}
		})
	})
}

// launcherListPane draws the app list (each with 编辑 / 移除) and a button to
// add one; it holds no form.
func (a *app) launcherListPane(c *ui.Context, t *ui.Theme, l *launcher.Manager) {
	ui.Column(c).Gap(2).Children(func() {
		ui.Text(c, "应用").FontSize(18).Bold()
		ui.Text(c, "在 toolBox 内运行本地 Web 应用；它们在左侧插件栏里作为一个插件。").
			FontSize(12).TextColor(t.TextMuted)
	})
	ui.Row(c).Justify(ui.End).Children(func() {
		if ui.PrimaryButton(c, "＋ 添加应用").Clicked() {
			a.openLauncherAddForm()
		}
	})
	if l == nil {
		ui.Text(c, "应用插件未启用").FontSize(12).TextColor(t.TextMuted)
	} else if len(l.Apps()) == 0 {
		ui.Text(c, "还没有应用，点上面「＋ 添加应用」添加一个。").FontSize(12).TextColor(t.TextMuted)
	} else {
		h := float32(len(l.Apps())*40 + 4)
		if h > 320 {
			h = 320
		}
		ui.Scroll(c).Height(h).Children(func() {
			ui.Column(c).Gap(2).AlignItems(ui.Stretch).Children(func() {
				for _, app := range l.Apps() {
					a.launcherRow(c, t, l, app)
				}
			})
		})
	}
	ui.Row(c).Justify(ui.End).Children(func() {
		if ui.Button(c, "关闭").Clicked() {
			a.launcherOpen = false
			a.launcherDraft = launcherDraft{}
		}
	})
}

// launcherFormPane draws only the add/edit form: name, address, address bar,
// icon, and 添加/保存 (+ 取消) and 关闭. It holds no app list.
func (a *app) launcherFormPane(c *ui.Context, t *ui.Theme, l *launcher.Manager) {
	d := &a.launcherDraft
	title := "添加应用"
	if d.Editing != "" {
		title = "编辑应用"
	}
	ui.Column(c).Gap(2).Children(func() {
		ui.Text(c, title).FontSize(18).Bold()
		ui.Text(c, "在 toolBox 内运行本地 Web 应用；它们在左侧插件栏里作为一个插件。").
			FontSize(12).TextColor(t.TextMuted)
	})

	snapshot := *d // to clear a stale error when the user edits anything
	ui.TextInput(c, &d.Name).Label("名称").Placeholder("例如 本地面板")

	ui.Field(c, "地址", func() {
		ui.Row(c).Gap(6).Children(func() {
			ui.TextInput(c, &d.URL).
				Placeholder("http://localhost:3000 或本地 .html 路径").Grow(1)
			if ui.Button(c, "选择文件…").Clicked() {
				a.pickLauncherWebFile()
			}
		})
	})

	if !d.addrInit {
		d.addrInit = true
		if d.Editing == "" {
			d.ShowAddressBar = true
		}
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Switch(c, &d.ShowAddressBar).Label("显示地址栏")
		ui.Text(c, "显示地址栏（前进/后退/刷新/地址）").FontSize(12).TextColor(t.TextMuted)
	})

	ui.Field(c, "图标", func() {
		ui.Row(c).Gap(6).Children(func() {
			if d.IconSrc != "" {
				ui.Text(c, filepath.Base(d.IconSrc)).FontSize(11.5).
					TextColor(t.Text).Grow(1).MinWidth(0).SingleLine().Tooltip(d.IconSrc)
				if ui.Button(c, "清除").Clicked() {
					d.IconSrc = ""
				}
			} else if d.Editing != "" {
				ui.Text(c, "留空保持当前图标").FontSize(11.5).
					TextColor(t.TextMuted).Grow(1)
			} else {
				ui.Text(c, "留空用名称首字母；可选 SVG / PNG / JPEG / WebP").
					FontSize(11.5).TextColor(t.TextMuted).Grow(1)
			}
			if ui.Button(c, "选择图片…").Clicked() {
				a.pickLauncherIcon()
			}
		})
	})

	if !sameDraft(snapshot, *d) {
		d.Err = ""
	}
	if d.Err != "" {
		ui.Text(c, d.Err).FontSize(12).TextColor(t.Danger)
	}

	ui.Row(c).Justify(ui.SpaceBetween).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			label := "＋ 添加"
			if d.Editing != "" {
				label = "保存"
			}
			if ui.PrimaryButton(c, label).Clicked() {
				a.saveLauncherApp(l)
			}
			if ui.Button(c, "取消").Clicked() {
				a.launcherDraft = launcherDraft{}
				a.launcherFormMode = false
			}
		})
		if ui.Button(c, "关闭").Clicked() {
			a.launcherOpen = false
			a.launcherDraft = launcherDraft{}
			a.launcherFormMode = false
		}
	})
}

// launcherRow is one app in the manager: its icon, name, address, and 编辑 /
// 移除.
func (a *app) launcherRow(c *ui.Context, t *ui.Theme, l *launcher.Manager, app *launcher.App) {
	row := ui.Row(c).Padding(6, 3).Radius(8).Gap(10).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.Children(func() {
		// The app's own icon when it has one, else its initial on a tile.
		svg, img := loadDirIcon(l.AppDir(app.ID))
		switch {
		case img != nil:
			ui.Image(c, img).Size(28, 28).Fit(ui.Contain).Radius(8)
		case svg != nil:
			ui.Image(c, svg).Size(28, 28).Fit(ui.Contain).Radius(8)
		default:
			ui.Row(c).Size(28, 28).Radius(8).AlignItems(ui.Center).Justify(ui.Center).
				Background(t.Accent).Children(func() {
				ui.Text(c, initialOf(app.Name)).FontSize(14).Bold().TextColor(t.AccentText)
			})
		}
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, app.Name)
			ui.Text(c, "Web 应用 · "+app.URL).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		if ui.Button(c, "编辑").Clicked() {
			a.editLauncherApp(app)
		}
		if ui.Button(c, "移除").Clicked() {
			l.RemoveApp(app.ID)
			if a.launcherDraft.Editing == app.ID {
				a.launcherDraft = launcherDraft{}
			}
			if a.win != nil {
				a.win.Invalidate()
			}
		}
	})
}

// editLauncherApp loads an app into the form; saving updates that app instead of
// adding another one.
func (a *app) editLauncherApp(app *launcher.App) {
	a.launcherDraft = launcherDraft{Name: app.Name, URL: app.URL, Editing: app.ID,
		ShowAddressBar: app.WantsAddressBar(), addrInit: true}
	a.launcherOpen = true
	a.launcherFormMode = true
	if a.win != nil {
		a.win.Invalidate()
	}
}

// saveLauncherApp files the draft as a new app, or saves the one being edited,
// and copies its icon into the app's folder.
func (a *app) saveLauncherApp(l *launcher.Manager) {
	if l == nil {
		return
	}
	d := &a.launcherDraft
	name := trim(d.Name)
	if name == "" {
		d.Err = "先填名称"
		return
	}
	url := trim(d.URL)
	if url == "" {
		d.Err = "Web 应用要填地址"
		return
	}
	target := (*launcher.App)(nil)
	if d.Editing != "" {
		target = l.Find(d.Editing)
		if target == nil {
			d.Err = "这个应用已经不在了"
			return
		}
		target.Name, target.URL, target.Kind = name, url, "web"
		target.Program, target.Args, target.Dir = "", nil, ""
		ab := d.ShowAddressBar
		target.ShowAddressBar = &ab
		if err := l.UpdateApp(target); err != nil {
			d.Err = "保存失败：" + err.Error()
			return
		}
	} else {
		ab := d.ShowAddressBar
		target = &launcher.App{Name: name, Kind: "web", URL: url, ShowAddressBar: &ab}
		if err := l.AddApp(target); err != nil {
			d.Err = "保存失败：" + err.Error()
			return
		}
	}
	if d.IconSrc != "" {
		if err := l.SetIcon(target.ID, d.IconSrc); err != nil {
			d.Err = "图标保存失败：" + err.Error()
			return
		}
		// The rail caches decoded icons per folder: drop it so the new picture
		// loads in this frame.
		forgetPluginIcons(l.AppDir(target.ID))
	}
	edited := d.Editing != ""
	a.launcherDraft = launcherDraft{}
	a.launcherFormMode = false // back to the list after saving
	if a.win != nil {
		a.win.Invalidate()
	}
	if edited {
		a.toast("已保存应用：" + name)
	} else {
		a.toast("已添加应用：" + name)
	}
}

// trim strips surrounding spaces.
func trim(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\n' || s[0] == '\r') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t' || s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}

// sameDraft reports whether two drafts match on every field the form edits, so
// an error can be cleared when the user changes any of them.
func sameDraft(a, b launcherDraft) bool {
	return a.Name == b.Name && a.URL == b.URL && a.IconSrc == b.IconSrc
}

// pickLauncherWebFile opens a file dialog to choose a local .html (or any file)
// a web app should open.
func (a *app) pickLauncherWebFile() {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      a.win,
			Title:       "选择网页文件",
			ButtonLabel: "使用",
			Filters: []mygo.FileFilter{
				{Name: "网页", Extensions: []string{"html", "htm"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.launcherDraft.URL = paths[0]
	})
}

// pickLauncherIcon opens a file dialog for the app's icon picture.
func (a *app) pickLauncherIcon() {
	if a.win == nil {
		return
	}
	a.win.Update(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      a.win,
			Title:       "选择应用图标",
			ButtonLabel: "使用",
			Filters: []mygo.FileFilter{
				{Name: "图标", Extensions: []string{"svg", "png", "jpeg", "jpg", "webp", "gif", "ico"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		a.launcherDraft.IconSrc = paths[0]
	})
}
