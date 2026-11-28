package chatbox

import (
	"log"

	"github.com/egoist/mygo"
)

// The editor's tabs, exported for the development aid (debug.go in the
// platform), which opens the editor on a chosen tab.
const (
	TabBasic = tabBasic
	TabProxy = tabProxy
	TabCSS   = tabCSS
	TabJS    = tabJS
)

// OpenChats returns the chats of the dock, in its order.
func (c *Chatbox) OpenChats() []*Chat { return c.store.OpenChats() }

// SaveStore writes the store, and returns what went wrong if it did.
func (c *Chatbox) SaveStore() error { return c.store.Save() }

// Activate shows a chat.
func (c *Chatbox) Activate(id string) { c.activate(id) }

// Active reports the id of the chat the plugin shows, empty for none.
func (c *Chatbox) Active() string { return c.store.Active }

// ActiveChat returns the chat the plugin shows, nil for none.
func (c *Chatbox) ActiveChat() *Chat { return c.store.Find(c.store.Active) }

// OpenLibrary shows the chat library dialog.
func (c *Chatbox) OpenLibrary() { c.library = true }

// OpenEditor opens the editor on a chat, or on a new one, on a tab.
func (c *Chatbox) OpenEditor(id string, tab int) { c.openEditor(id, tab) }

// ViewOf returns the chat's web view, nil before the plugin opened it.
func (c *Chatbox) ViewOf(ch *Chat) *mygo.WebView { return c.viewOf(ch) }

// ReloadChat reloads a chat's page, the way its menu does.
func (c *Chatbox) ReloadChat(ch *Chat) { c.reloadChat(ch) }

// DevTools opens a chat's page inspector.
func (c *Chatbox) DevTools(ch *Chat) { c.devTools(ch) }

// SetAlwaysOnTop records the window's always-on-top choice.
func (c *Chatbox) SetAlwaysOnTop(on bool) { c.store.AlwaysOnTop = on }

// Report logs what a chat's page says: its title and URL, what it was given
// as a proxy, and what the plugin injected into it.
func (c *Chatbox) Report(label string, ch *Chat) {
	if c.opts.Win == nil {
		return
	}
	c.opts.Win.Update(func() {
		v := c.viewOf(ch)
		if v == nil {
			log.Printf("debug: %s %s has no web view", label, ch.Name)
			return
		}
		title, err := v.Page().Eval("document.title")
		href, _ := v.Page().Eval("location.href")
		log.Printf("debug: %s title=%v href=%v err=%v proxy=%q session=%v",
			label, title, href, err, ch.Proxy, c.sessions[ch.ID] != nil)
		style, _ := v.Page().Eval("(document.getElementById('mychatbox-style') || {}).textContent || ''")
		probe, _ := v.Page().Eval("window.__mychatboxProbe || ''")
		log.Printf("debug: %s css=%q js=%v", label, style, probe)
	})
}

// SetWin hands the plugin the window its pages open in, once the platform
// has made it. It is used when the plugin is built before the window, so
// that the window can start with the always-on-top choice the chats store.
func (c *Chatbox) SetWin(w *mygo.Window) { c.opts.Win = w }

// SetToast and SetInvalidate hand the plugin the platform's message and
// redraw hooks, for the same build-before-window ordering.
func (c *Chatbox) SetToast(fn func(string)) { c.opts.Toast = fn }
func (c *Chatbox) SetInvalidate(fn func())  { c.opts.Invalidate = fn }
