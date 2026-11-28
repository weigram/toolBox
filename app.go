package main

import (
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"toolbox/plugins/chatBox"
	"toolbox/plugins/composeManage"
	"toolbox/plugins/launcher"
	"toolbox/plugins/switchHost"
	"toolbox/plugins/terminal"
)

// app is the platform shell's state: the window, the plugin platform, and
// the settings dialogs over it. The chats themselves live in the chatBox
// plugin, not here.
type app struct {
	win     *mygo.Window
	dataDir string

	// platform is the plugin shell the window shows, nil until start builds
	// it.
	platform *platform

	// pluginsOpen is the platform's plugin manager dialog. pluginSettings is
	// the id of the plugin whose settings page is open, empty for none, and
	// pluginSettingsDraft holds the values that page is editing.
	pluginsOpen bool
	// launcherOpen is the Apps manager dialog; launcherDraft what its add-app
	// form is typing. launcherMgr holds the apps and their runtime; each app
	// is a plugin of its own registered in the platform.
	launcherOpen  bool
	launcherDraft launcherDraft
	// pluginsTab is which lists the plugin manager shows: 0 插件, 1 应用.
	pluginsTab int
	// launcherFormMode shows the add/edit form alone (not the app list).
	launcherFormMode bool
	// launcherBackToPlugins reopens the plugin manager when the app manager
	// closes, because that is where it was opened from.
	launcherBackToPlugins bool
	launcherMgr           *launcher.Manager
	// logsOpen is the log dialog that shows the app's and plugins' log lines.
	logsOpen            bool
	logsTab             int
	pluginSettings      string
	pluginSettingsDraft map[string]string
	// installRepoOpen is the "from GitHub" prompt, and installRepo what it
	// is typing: owner/repo of the plugin to download.
	installRepoOpen bool
	installRepo     string
	installRepoErr  string

	// settings is the platform settings dialog (shortcut, data directory);
	// setShortcut and setShortcutOn are the shortcut it edits, before it is
	// saved. chatboxSettings is the chatBox plugin's own settings dialog
	// (address bar, search URL), and setSearch/setToolbar its drafts.
	settings            bool
	setShortcut         string
	setShortcutOn       bool
	chatboxSettingsOpen bool
	setSearch           string
	setToolbar          bool

	// quitting is set once the app is on its way out, which lets the
	// window close: a close any other time only puts it away.
	quitting bool

	recording       bool
	recFocused      bool
	recError        string
	recPending      string
	confirmShortcut bool
	// confirmForEnable tells the question apart: one asked as a key is
	// recorded, and one asked as the shortcut is turned on.
	confirmForEnable bool
	settingsMsg      string
	settingsErr      bool
	// shortcutDone is the accelerator the app registered, empty for none.
	shortcutDone string

	pendingToast string
}

// newApp resolves the data directory, and returns the platform shell's app
// over it. The chats are the chatBox plugin's, built when the window opens.
func newApp() (*app, error) {
	dir, err := resolveDataDir()
	if err != nil {
		return nil, err
	}
	return &app{
		dataDir: dir,
	}, nil
}

// resolveDataDir returns the directory the app keeps its data in:
// TOOLBOX_HOME (or the CHATBOX_HOME / MYCHATBOX_HOME an older build read)
// when the user set it, the app's user data directory otherwise. A directory
// the app had under its old names (chatBox, MyChatBox) is moved there the
// first time, so that renaming the app costs no data.
func resolveDataDir() (string, error) {
	if dir := strings.TrimSpace(envVar("HOME")); dir != "" {
		return dir, os.MkdirAll(dir, 0o755)
	}
	var dir string
	if d, err := mygo.App.Path(mygo.PathUserData); err == nil && d != "" {
		dir = d
	} else {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(base, "toolBox")
	}
	moveLegacyDataDir(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return dir, err
	}
	return dir, nil
}

// envVar reads TOOLBOX_<name>, and the CHATBOX_<name> / MYCHATBOX_<name> an
// older build read, so that a script or a shell profile keeps working across
// the renames.
func envVar(name string) string {
	for _, prefix := range []string{"TOOLBOX_", "CHATBOX_", "MYCHATBOX_"} {
		if v := os.Getenv(prefix + name); v != "" {
			return v
		}
	}
	return ""
}

// moveLegacyDataDir moves the directory the app had before it was renamed to
// the one it uses now, once: without it, a rename would look like a fresh
// install, data and all. It tries the older names newest-first (chatBox, then
// MyChatBox) and stops at the first that exists.
func moveLegacyDataDir(dir string) {
	if dir == "" {
		return
	}
	// Already there: nothing to move.
	if _, err := os.Stat(dir); err == nil {
		return
	}
	base := filepath.Dir(dir)
	cur := filepath.Base(dir)
	// A directory that is itself one of the old names is left alone.
	if cur == "chatBox" || cur == "MyChatBox" {
		return
	}
	for _, name := range []string{"chatBox", "MyChatBox"} {
		legacy := filepath.Join(base, name)
		if _, err := os.Stat(legacy); err != nil {
			continue
		}
		if err := os.Rename(legacy, dir); err != nil {
			log.Printf("toolBox: 老数据目录没搬过来（%v），可以从 %s 手动拷到 %s", err, legacy, dir)
		}
		return
	}
}

// newChatbox builds the built-in chatBox plugin over the running app. The
// app lends it the window, the data directory, the version, a way to show a
// message and a way to ask for a redraw.
// newLauncher builds the launcher manager over the running app: it loads the
// apps and hands one plugin per app to the platform, and adds or removes them
// as the user adds or removes apps. Lending it the window, data directory,
// toast and redraw.
func (a *app) newLauncher() *launcher.Manager {
	m := launcher.New(launcher.Options{
		Win:     a.win,
		DataDir: filepath.Join(a.dataDir, "pluginsData", "launcher"),
		Version: version,
		Toast:   a.toast,
		Invalidate: func() {
			if a.win != nil {
				a.win.Invalidate()
			}
		},
		Register: func(ap launcher.AppPlugin) {
			if a.platform != nil {
				a.platform.reg.Register(ap)
				a.platform.enabled[ap.Info().ID] = true
				a.platform.saveEnabled()
				if a.win != nil {
					a.win.Invalidate()
				}
			}
		},
		AppDir: func(id string) string {
			return filepath.Join(a.dataDir, "pluginsData", "app-"+id)
		},
		Unregister: func(id string) {
			if a.platform != nil {
				a.platform.reg.Remove(id)
				delete(a.platform.enabled, id)
				a.platform.saveEnabled()
				if a.win != nil {
					a.win.Invalidate()
				}
			}
		},
	})
	a.launcherMgr = m
	return m
}

// newComposeManage builds the built-in Compose Launcher plugin over the
// running app, lending it the window, a data directory, a toast and a redraw.
func (a *app) newSwitchHost() *switchHost.SwitchHost {
	return switchHost.New(switchHost.Options{
		Win:     a.win,
		DataDir: filepath.Join(a.dataDir, "pluginsData", "switchHost"),
		Version: version,
		Toast:   a.toast,
		Invalidate: func() {
			if a.win != nil {
				a.win.Invalidate()
			}
		},
		// The SwitchHosts appearance preference drives the one window the app
		// has. While the platform is built the window does not exist yet, so
		// only a later save applies it here; start() applies the saved one.
		SetTheme: func(source string) {
			if a.win != nil {
				a.setThemeSource(source)
			}
		},
	})
}

func (a *app) newComposeManage() *composeManage.ComposeManage {
	return composeManage.New(composeManage.Options{
		Win:     a.win,
		DataDir: filepath.Join(a.dataDir, "pluginsData", "composeManage"),
		Version: version,
		Toast:   a.toast,
		Invalidate: func() {
			if a.win != nil {
				a.win.Invalidate()
			}
		},
	})
}

// newTerminal builds the built-in Terminal plugin over the running app: local
// shells in tabs, drawn natively, with its settings kept in its own data
// directory.
func (a *app) newTerminal() *terminal.Terminal {
	return terminal.New(terminal.Options{
		Win:     a.win,
		DataDir: filepath.Join(a.dataDir, "pluginsData", "terminal"),
		Version: version,
		Toast:   a.toast,
		Invalidate: func() {
			if a.win != nil {
				a.win.Invalidate()
			}
		},
	})
}

func (a *app) newChatbox() *chatbox.Chatbox {
	return chatbox.New(chatbox.Options{
		Win:     a.win,
		DataDir: a.dataDir,
		Version: version,
		Toast:   a.toast,
		Invalidate: func() {
			if a.win != nil {
				a.win.Invalidate()
			}
		},
		// The tab bar shows on every plugin; picking a chat brings chatBox
		// forward. a.platform is nil while it is being built, so guard it.
		OnChatActivated: func() {
			if a.platform != nil {
				a.platform.active = "chatbox"
			}
		},
	})
}

// start opens the app's window, and builds the plugin platform over it.
func (a *app) start() {
	// The plugin shell is built first: its chatBox plugin owns the chats
	// store, and the window starts with the always-on-top choice that store
	// keeps. The plugin gets the window right after it is made.
	a.platform = newPlatform(a)
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:       "toolBox",
		Width:       1240,
		Height:      820,
		MinWidth:    780,
		MinHeight:   520,
		StateKey:    "main",
		AlwaysOnTop: a.alwaysOnTop(),
		// 标签栏自己画在窗口最上面，交通灯浮在它左侧；窗口上沿的空白
		// 用来拖动窗口。
		TitleBarStyle:   mygo.TitleBarHidden,
		BackgroundColor: "light-dark(#f5f5f7, #1b1b1d)",
		Content:         ui.View(a.view),
	})
	if cb := a.chatboxPlugin(); cb != nil {
		cb.SetWin(a.win)
	}
	if cm := a.composeManagePlugin(); cm != nil {
		cm.SetWin(a.win)
	}
	if sh := a.switchHostPlugin(); sh != nil {
		sh.SetWin(a.win)
	}
	if tm := a.terminalPlugin(); tm != nil {
		tm.SetWin(a.win)
	}
	// The apps' web views need the window too, and it is made after the
	// launcher that holds them.
	if lm := a.launcherMgr; lm != nil {
		lm.SetWin(a.win)
	}
	// The SwitchHosts appearance preference drives the app's one window.
	a.applySwitchHostTheme()
	// 关窗口只是把窗口收起来，应用继续跑着——否则窗口一关，进程跟着退出，
	// 全局快捷键自然就没了。真正退出走 ⌘Q（或应用菜单里的「退出」）。
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		a.quitting = true
		// A terminal's shell would outlive the window without this: the plugin
		// ends every PTY before the process goes away.
		if tm := a.terminalPlugin(); tm != nil {
			tm.Dispose()
		}
	})
	a.win.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			return
		}
		e.PreventDefault()
		a.win.Hide()
	})
	a.registerShortcut()
	// The window comes back when the app is activated with none showing,
	// as a click on the Dock icon after the shortcut hid it.
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows && a.win != nil && !a.win.IsVisible() {
			a.win.Show()
		}
	})
	if debugWanted() {
		a.debugRun()
	}
}

// setThemeSource makes the app follow a system, light or dark appearance.
func (a *app) setThemeSource(source string) {
	switch source {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}

// applySwitchHostTheme applies the appearance saved in the SwitchHosts
// preferences, once the window exists to follow it. A plugin that never chose
// one leaves the app on whatever the terminal plugin's theme button saved
// before the window was made.
func (a *app) applySwitchHostTheme() {
	if sh := a.switchHostPlugin(); sh != nil {
		if source := sh.ThemeSource(); source != "" {
			a.setThemeSource(source)
		}
	}
}

// alwaysOnTop reads the window's always-on-top choice from the chatBox
// plugin's store, before the window exists.
func (a *app) alwaysOnTop() bool {
	if cb := a.chatboxPlugin(); cb != nil {
		return cb.AlwaysOnTop()
	}
	return false
}

// chatboxPlugin returns the chatBox plugin of the platform, nil for none.
func (a *app) chatboxPlugin() *chatbox.Chatbox {
	if a.platform == nil {
		return nil
	}
	if cb, ok := a.platform.reg.Get("chatbox").(*chatbox.Chatbox); ok {
		return cb
	}
	return nil
}

// composeManagePlugin returns the Compose Launcher plugin of the platform,
// nil for none.
// switchHostPlugin answers the registered Switch Host plugin, or nil.
func (a *app) switchHostPlugin() *switchHost.SwitchHost {
	if a.platform == nil {
		return nil
	}
	if sh, ok := a.platform.reg.Get("switchHost").(*switchHost.SwitchHost); ok {
		return sh
	}
	return nil
}

// terminalPlugin answers the registered Terminal plugin, or nil.
func (a *app) terminalPlugin() *terminal.Terminal {
	if a.platform == nil {
		return nil
	}
	if tm, ok := a.platform.reg.Get("terminal").(*terminal.Terminal); ok {
		return tm
	}
	return nil
}

func (a *app) composeManagePlugin() *composeManage.ComposeManage {
	if a.platform == nil {
		return nil
	}
	if cm, ok := a.platform.reg.Get("composeManage").(*composeManage.ComposeManage); ok {
		return cm
	}
	return nil
}

// toggleWindow shows the app's window, or hides it while it is the one
// the user is looking at. It is what the global shortcut does.
func (a *app) toggleWindow() {
	if a.win == nil {
		return
	}
	// Visible and in front: the key puts it away. Otherwise it comes up:
	// hidden, under other windows, or in the Dock.
	if a.win.IsVisible() && !a.win.IsMinimized() && mygo.App.IsActive() {
		a.win.Hide()
		return
	}
	mygo.App.Show()
	a.win.Show()
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	mygo.App.Focus()
	a.win.Focus()
}

// registerShortcut claims the global shortcut of the settings, and lets go
// of the one claimed before. It returns what mygo says when the system
// refuses it, as when another application holds the keys.
func (a *app) registerShortcut() error {
	if a.win == nil {
		return nil
	}
	if a.shortcutDone != "" {
		mygo.GlobalShortcut.Unregister(a.shortcutDone)
		a.shortcutDone = ""
	}
	cb := a.chatboxPlugin()
	if cb == nil {
		return nil
	}
	set := cb.Settings()
	acc := strings.TrimSpace(set.Shortcut)
	if !set.ShortcutOn || acc == "" {
		return nil
	}
	if err := mygo.GlobalShortcut.Register(acc, a.toggleWindow); err != nil {
		return err
	}
	a.shortcutDone = acc
	return nil
}

// applyAlwaysOnTop keeps the window above the other applications', and
// remembers the choice in the chatBox plugin's store.
func (a *app) applyAlwaysOnTop() {
	on := a.alwaysOnTop()
	if a.win != nil {
		a.win.SetAlwaysOnTop(on)
	}
	if on {
		a.toast("窗口已固定在最前")
	} else {
		a.toast("窗口不再固定在最前")
	}
}

// view builds the window: the plugin platform. The chats, their dock and
// their dialogs are the chatBox plugin's, drawn by its View.
func (a *app) view(c *ui.Context) {
	if a.pendingToast != "" {
		c.Toast(a.pendingToast)
		a.pendingToast = ""
	}
	if a.platform != nil {
		a.platform.view(c)
		return
	}
	ui.Column(c).Grow(1).Center().Children(func() {
		ui.Text(c, "toolBox").FontSize(24).Bold()
	})
}

// toast shows a message over the window.
func (a *app) toast(msg string) {
	if a.win == nil {
		return
	}
	a.win.Update(func() { a.pendingToast = msg })
	a.win.Invalidate()
}
