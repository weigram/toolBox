package chatbox

import "log"

// The platform's settings dialog edits four values the app keeps beside the
// chats in chats.json (the shortcut that shows the window, whether that
// shortcut is on, the search URL, and whether the toolbar shows) and the
// window's always-on-top choice. They live in the plugin's store, so these
// accessors let the platform shell read and write them without owning the
// store itself.

// Settings is the slice of the store the platform's settings dialog edits.
type Settings struct {
	Shortcut    string
	ShortcutOn  bool
	SearchURL   string
	ShowToolbar bool
	AlwaysOnTop bool
}

// Settings returns the values the platform's settings dialog edits.
func (c *Chatbox) Settings() Settings {
	return Settings{
		Shortcut:    c.store.Shortcut,
		ShortcutOn:  c.store.ShortcutOn,
		SearchURL:   c.store.SearchURL,
		ShowToolbar: c.store.ShowToolbar,
		AlwaysOnTop: c.store.AlwaysOnTop,
	}
}

// SetSettings writes the values the platform's settings dialog edits, and
// saves the store. It returns what went wrong when it could not save.
func (c *Chatbox) SetSettings(s Settings) error {
	c.store.Shortcut = s.Shortcut
	c.store.ShortcutOn = s.ShortcutOn
	c.store.SearchURL = s.SearchURL
	c.store.ShowToolbar = s.ShowToolbar
	c.store.AlwaysOnTop = s.AlwaysOnTop
	if err := c.store.Save(); err != nil {
		log.Printf("toolBox: 保存设置失败：%v", err)
		return err
	}
	return nil
}

// AlwaysOnTop reports the window's always-on-top choice.
func (c *Chatbox) AlwaysOnTop() bool { return c.store.AlwaysOnTop }
