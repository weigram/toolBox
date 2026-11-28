package chatbox

import (
	"log"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
)

// Options are the services the platform lends the chatBox plugin: the
// window its pages open in, where its data lives, the app version the rail
// reads, and how to show a message and ask for a redraw.
type Options struct {
	Win        *mygo.Window
	DataDir    string
	Version    string
	Toast      func(string)
	Invalidate func()
	// OnChatActivated is called when a chat tab or dock item is picked, so
	// the platform can make this plugin the active one: the tab bar shows on
	// top of every plugin now, so a click on it must bring chatBox forward.
	OnChatActivated func()
}

// Chatbox is the built-in chatBox plugin: the web-chat aggregator the app
// is known for, made a plugin of the platform.
//
// It owns its own UI: the **session dock** that used to be the window's whole
// left column now lives here, drawn by this plugin (see dock below) inside the
// plugin's content area, beside the platform's plugin rail rather than in
// place of it. The platform keeps only the window, the settings and the rail;
// everything about chats — the dock, the pages, the editor — is the plugin's.
type Chatbox struct {
	opts Options

	store *Store
	icons *iconStore

	// views are the web views of the chats open, by chat ID. One the plugin
	// did not open yet has none.
	views map[string]*mygo.WebView
	// pageURL is the address each chat's page was at last, which its
	// context menu copies and opens: the menu shows while the page waits,
	// when asking the page itself would hold it.
	pageURL map[string]string
	// sessions are the isolated sessions of chats that keep their website
	// data apart.
	sessions map[string]*mygo.Session

	library bool
	// addrText is what the address bar shows, and addrFocused whether it is
	// open for typing: while it is, the page's own address stops
	// overwriting what the user types.
	addrText    string
	addrFocused bool

	// dragTab is the tab being dragged along the strip, dragTabFrom how far
	// it has gone, and tabRects where the tabs sat when the frame was built:
	// the drop takes the one the pointer is over.
	dragTab     string
	dragTabFrom float32
	// tabRects are the tabs' places from the frame before, which a drop
	// looks at: this frame's are still being filled while it happens.
	tabRects  []tabRect
	nextRects []tabRect

	// dragChat is the pinned chat being dragged up or down the dock, and
	// dragDY how far it has gone: Dragged reports one frame at a time.
	dragChat string
	dragDY   float32

	editor    bool
	editorTab int
	draft     draft
	editingID string

	detectSeq int

	// iconMu guards iconTried: the chats whose icon the plugin looked for.
	iconMu    sync.Mutex
	iconTried map[string]bool

	pendingToast string
}

// The editor's tabs, in the order it shows them.
const (
	tabBasic = iota
	tabProxy
	tabCSS
	tabJS
)

// draft is the chat the editor edits, before it is saved.
type draft struct {
	ID        string
	Name      string
	URL       string
	CSS       string
	JS        string
	UserAgent string
	Zoom      string
	ProxyMode string
	ProxyURL  string
	Bypass    string
	Isolated  bool
	AllFrames bool
	IconName  string
	IconPic   ui.ImageSource

	Detecting bool
	Message   string
	Error     string
	Advanced  bool
}

// New builds the built-in chatBox plugin over the platform's services, and
// loads the chats of its data directory.
func New(opts Options) *Chatbox {
	store, err := loadStore(opts.DataDir)
	if err != nil {
		log.Printf("chatBox: 读不到聊天列表：%v", err)
		store = &Store{}
	}
	return &Chatbox{
		opts:      opts,
		store:     store,
		icons:     newIconStore(filepath.Join(opts.DataDir, "icons")),
		views:     map[string]*mygo.WebView{},
		pageURL:   map[string]string{},
		sessions:  map[string]*mygo.Session{},
		iconTried: map[string]bool{},
	}
}

// Info is the plugin's static identity. It is builtin; the rail shows the
// first letter of its name until it is given an icon.
// Dir is where the plugin lives in the source tree; its icon is plugin.png
// in that folder, the original chatBox logo (the raster mark the plugin has
// always shipped).
func (c *Chatbox) Dir() string { return "plugins/chatBox" }

func (c *Chatbox) Info() plugin.Manifest {
	return plugin.Manifest{
		ID:          "chatbox",
		Name:        "chatBox",
		Version:     c.opts.Version,
		Description: "把常用的网页版 AI 聊天聚合在一个窗口里",
		Icon:        "chatbox",
		Kind:        "builtin",
	}
}

// View renders the chatBox plugin: its chat tabs on top (the open chats as a
// browser's tabs), then its own session dock at the left, and the active
// chat's page beside it. This is the old window layout, moved one level in —
// the tabs and the dock are now this plugin's, not the platform's. The chat
// dialogs (library and editor) are drawn over it, by the plugin too.
func (c *Chatbox) View(ctx *ui.Context, h *plugin.Host) ui.Element {
	if c.pendingToast != "" {
		ctx.Toast(c.pendingToast)
		c.pendingToast = ""
	}
	col := ui.Column(ctx).Fill().AlignItems(ui.Stretch)
	col.OnShortcut(ui.Cmd, ui.KeyN, func() { c.openEditor("", tabBasic) })
	col.OnShortcut(ui.Cmd, ui.KeyL, func() { c.library = true })
	// The tab bar is drawn by the platform above every plugin now (see
	// platform.view), so this View is just the dock and the page.
	col.Children(func() {
		ui.Row(ctx).Grow(1).AlignItems(ui.Stretch).MinHeight(0).Children(func() {
			c.dock(ctx)
			ui.Column(ctx).Grow(1).MinWidth(0).Children(func() {
				if c.store.ShowToolbar {
					c.toolbar(ctx)
				}
				c.content(ctx)
			})
		})
	})
	c.libraryView(ctx)
	c.editorView(ctx)
	return col
}

// Dispose lets the plugin go when it is unloaded. The web views are the
// plugin's, torn down with the window; nothing else is held here.
func (c *Chatbox) Dispose() {}

// toast shows a message over the window.
func (c *Chatbox) toast(msg string) {
	if c.opts.Toast == nil {
		return
	}
	c.opts.Toast(msg)
}

// invalidate asks the platform for a redraw.
func (c *Chatbox) invalidate() {
	if c.opts.Invalidate != nil {
		c.opts.Invalidate()
	}
}
