package main

import (
	"strings"

	"toolbox/plugins/chatBox"
)

// chatboxSettings returns the slice of the chatBox plugin's store the
// settings dialog edits, zero when there is no chatBox plugin.
func (a *app) chatboxSettings() chatbox.Settings {
	if cb := a.chatboxPlugin(); cb != nil {
		return cb.Settings()
	}
	return chatbox.Settings{}
}

// setChatboxSettings writes the values the settings dialog edits back to the
// chatBox plugin's store, and returns what went wrong saving them.
func (a *app) setChatboxSettings(s chatbox.Settings) error {
	if cb := a.chatboxPlugin(); cb != nil {
		return cb.SetSettings(s)
	}
	return nil
}

// openSettings opens the settings dialog on what the app has stored.
func (a *app) openSettings() {
	s := a.chatboxSettings()
	a.setShortcut = s.Shortcut
	a.setShortcutOn = s.ShortcutOn
	a.setSearch = s.SearchURL
	a.setToolbar = s.ShowToolbar
	a.recording, a.recError, a.recPending = false, "", ""
	a.confirmShortcut, a.confirmForEnable = false, false
	a.settingsMsg, a.settingsErr = "", false
	a.settings = true
}

// saveSettings keeps the shortcut the dialog edits, and registers it. It
// keeps the dialog open, with what went wrong, when the system refuses it.
func (a *app) saveSettings() {
	a.recording = false
	s := a.chatboxSettings()
	s.Shortcut = strings.TrimSpace(a.setShortcut)
	s.ShortcutOn = a.setShortcutOn && s.Shortcut != ""
	s.SearchURL = strings.TrimSpace(a.setSearch)
	s.ShowToolbar = a.setToolbar
	if err := a.setChatboxSettings(s); err != nil {
		a.settingsMsg, a.settingsErr = err.Error(), true
		return
	}
	if err := a.registerShortcut(); err != nil {
		a.settingsMsg, a.settingsErr = err.Error(), true
		return
	}
	a.settingsMsg, a.settingsErr = "", false
	a.settings = false
	a.toast("设置已保存")
}

// defaultSearchURL searches the web for what the app asks it to: "%s" is
// the words, quoted. The settings change it. It is the same default the
// chatBox plugin's page menu uses.
const defaultSearchURL = "https://cn.bing.com/search?q=%s"

// defaultShortcut is the chord the settings offer until the user changes it:
// it is the same one the chatBox plugin seeds into a fresh chats.json.
const defaultShortcut = "CmdOrCtrl+Shift+M"

// openChatboxSettings opens the chatBox plugin's settings dialog on what its
// store holds.
func (a *app) openChatboxSettings() {
	s := a.chatboxSettings()
	a.setSearch = s.SearchURL
	a.setToolbar = s.ShowToolbar
	a.pluginsOpen = false
	a.chatboxSettingsOpen = true
}

// saveChatboxSettings keeps the address-bar and search-URL choices the chatBox
// settings dialog edits, and closes it.
func (a *app) saveChatboxSettings() {
	s := a.chatboxSettings()
	s.SearchURL = strings.TrimSpace(a.setSearch)
	s.ShowToolbar = a.setToolbar
	if err := a.setChatboxSettings(s); err != nil {
		a.toast("保存失败：" + err.Error())
		return
	}
	a.chatboxSettingsOpen = false
	a.toast("已保存 chatBox 设置")
}
