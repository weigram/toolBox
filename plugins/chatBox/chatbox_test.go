package chatbox

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
)

// testChatbox makes the plugin over a store of the builtin chats in a
// temporary data directory, with no window: chips and store work, pages do
// not open (the empty state path is what the view tests exercise).
func testChatbox(t *testing.T) *Chatbox {
	t.Helper()
	dir := t.TempDir()
	return &Chatbox{
		opts:      Options{DataDir: dir},
		store:     mustLoadStore(t, dir),
		icons:     newIconStore(filepath.Join(dir, "icons")),
		views:     map[string]*mygo.WebView{},
		pageURL:   map[string]string{},
		sessions:  map[string]*mygo.Session{},
		iconTried: map[string]bool{},
	}
}

// writeFile writes a small file for a test.
func writeFile(path, data string) error {
	return os.WriteFile(path, []byte(data), 0o644)
}

// mustLoadStore loads (or seeds) the chats of dir.
func mustLoadStore(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := loadStore(dir)
	if err != nil {
		t.Fatalf("load store: %v", err)
	}
	return s
}

// viewFn returns the plugin's whole left-to-right layout as a plain render
// function, for a tester: the tab bar (which the platform draws atop every
// plugin) over the plugin's own View, as the platform composes them.
func (c *Chatbox) viewFn() func(*ui.Context) {
	return func(ctx *ui.Context) {
		ui.Column(ctx).Fill().Children(func() {
			c.TitleBar(ctx)
			ui.Row(ctx).Grow(1).AlignItems(ui.Stretch).MinHeight(0).Children(func() {
				c.View(ctx, &plugin.Host{})
			})
		})
	}
}

// TestFirstRunSeedsChats checks the builtin chats of a first run: they have
// IDs of their own, and the dock holds some.
func TestFirstRunSeedsChats(t *testing.T) {
	c := testChatbox(t)
	if len(c.store.All()) < 10 {
		t.Fatalf("got %d builtin chats", len(c.store.All()))
	}
	seen := map[string]bool{}
	for _, ch := range c.store.All() {
		if ch.ID == "" {
			t.Fatalf("%s has no ID", ch.Name)
		}
		if seen[ch.ID] {
			t.Fatalf("two chats share the ID %q", ch.ID)
		}
		seen[ch.ID] = true
		if !strings.HasPrefix(ch.URL, "https://") {
			t.Errorf("%s has the URL %q", ch.Name, ch.URL)
		}
	}
	if len(c.store.OpenChats()) == 0 {
		t.Error("the dock starts empty")
	}
}

// TestStoreRoundTrip checks that a store reads back what it saved.
func TestStoreRoundTrip(t *testing.T) {
	c := testChatbox(t)
	ch := &Chat{Name: "本地", URL: "https://example.com/chat", CSS: "body{}", JS: "1;"}
	c.store.Add(ch)
	c.store.SetActive(ch.ID)
	if err := c.store.Save(); err != nil {
		t.Fatalf("save: %v", err)
	}

	again, err := loadStore(c.opts.DataDir)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	got := again.Find(ch.ID)
	if got == nil {
		t.Fatal("the chat did not come back")
	}
	if got.Name != "本地" || got.URL != ch.URL || got.CSS != "body{}" || got.JS != "1;" {
		t.Errorf("got %+v", got)
	}
	if again.Active != ch.ID {
		t.Errorf("active %q, want %q", again.Active, ch.ID)
	}
}

// TestStoreMigrations checks a file of an older app: it gets the global
// shortcut once, and a shortcut the user clears stays cleared.
func TestStoreMigrations(t *testing.T) {
	dir := t.TempDir()
	old := `{"chats":[{"id":"a","name":"旧聊天","url":"https://example.com/"}],` +
		`"open":["a"],"active":"a","seeded":true}`
	if err := writeFile(filepath.Join(dir, "chats.json"), old); err != nil {
		t.Fatal(err)
	}
	s, err := loadStore(dir)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if s.Shortcut != defaultShortcut {
		t.Errorf("shortcut %q, want %q", s.Shortcut, defaultShortcut)
	}
	if s.ShortcutOn {
		t.Error("the shortcut came back on, and it is off by default")
	}
	if s.Schema != 2 {
		t.Errorf("schema %d, want 2", s.Schema)
	}
	if ch := s.Find("a"); ch == nil || ch.Name != "旧聊天" {
		t.Fatal("the old chats did not come back")
	}

	s.Shortcut, s.ShortcutOn = "", false
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := loadStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if again.Shortcut != "" || again.ShortcutOn {
		t.Errorf("the cleared shortcut came back as %q on=%v", again.Shortcut, again.ShortcutOn)
	}
}

// TestPinToDock checks the menu item that keeps a chat in the dock: it
// pins, opens, and comes back as the one that lets it go.
func TestPinToDock(t *testing.T) {
	c := testChatbox(t)
	ch := c.store.All()[0]

	act := c.pinAction(ch)
	if act.label != "固定到 Dock 栏" {
		t.Fatalf("a loose chat offers %q", act.label)
	}
	act.run()
	if !ch.Pinned || !c.store.IsOpen(ch.ID) {
		t.Errorf("pinning gave pinned=%v open=%v", ch.Pinned, c.store.IsOpen(ch.ID))
	}
	if again, err := loadStore(c.opts.DataDir); err != nil || !again.Find(ch.ID).Pinned {
		t.Errorf("the pin did not reach the file: %v", err)
	}

	// 固定之后，菜单里那一项变成“取消固定”。
	act = c.pinAction(ch)
	if act.label != "取消固定" {
		t.Fatalf("a pinned chat offers %q", act.label)
	}
	act.run()
	if ch.Pinned {
		t.Error("unpinning left it pinned")
	}
}

// TestDockGroupsPinnedFirst checks the order the dock shows: the pinned
// chats, then the open ones, the two groups apart.
func TestDockGroupsPinnedFirst(t *testing.T) {
	c := testChatbox(t)
	all := c.store.All()
	// 固定的聊天排在列表的后面，好看出分组不是照列表顺序来的。
	pinned := all[len(all)-1]
	c.store.Pin(pinned.ID)

	got, rest := c.store.DockChats()
	if len(got) != 1 || got[0].ID != pinned.ID {
		t.Fatalf("the pinned group is %v", got)
	}
	for _, ch := range rest {
		if ch.ID == pinned.ID {
			t.Error("the pinned chat is in the open group too")
		}
	}

	// 关掉标签页，固定的那个还留着。
	c.store.Close(pinned.ID)
	got, _ = c.store.DockChats()
	if len(got) != 1 {
		t.Errorf("closing the tab took the pinned chat away: %v", got)
	}
}

// TestMovePinned checks the order the pinned chats keep: dragging one up
// or down changes it, and it stays within the group.
func TestMovePinned(t *testing.T) {
	c := testChatbox(t)
	all := c.store.All()
	first, second, third := all[0], all[1], all[2]
	for _, ch := range []*Chat{first, second, third} {
		c.store.Pin(ch.ID)
	}
	order := func() string {
		var ids []string
		for _, ch := range c.store.PinnedChats() {
			ids = append(ids, ch.Name)
		}
		return strings.Join(ids, ">")
	}
	if got, want := order(), first.Name+">"+second.Name+">"+third.Name; got != want {
		t.Fatalf("pinning gave %s, want %s", got, want)
	}

	if !c.store.MovePinned(third.ID, -1) {
		t.Fatal("a move of one place did nothing")
	}
	if got, want := order(), first.Name+">"+third.Name+">"+second.Name; got != want {
		t.Errorf("up one gave %s, want %s", got, want)
	}

	// 拖过头就停在两端。
	if !c.store.MovePinned(third.ID, -9) {
		t.Error("a move past the top did nothing")
	}
	if got := order(); !strings.HasPrefix(got, third.Name) {
		t.Errorf("moving past the top gave %s", got)
	}
	c.store.MovePinned(third.ID, 9)
	if got := order(); !strings.HasSuffix(got, third.Name) {
		t.Errorf("moving past the bottom gave %s", got)
	}

	// 没挪动就说没挪动。
	if c.store.MovePinned(third.ID, 0) {
		t.Error("a move of no places said it moved")
	}

	// 顺序写进文件。
	c.saveStore()
	if again, err := loadStore(c.opts.DataDir); err != nil {
		t.Fatal(err)
	} else if got := len(again.PinOrder); got != 3 {
		t.Errorf("the file holds %d pinned ids, want 3", got)
	}
}

// TestDockDragReorders checks the drag itself, through the view: dragging a
// pinned icon up moves it up the dock.
func TestDockDragReorders(t *testing.T) {
	c := testChatbox(t)
	open := c.store.OpenChats()
	if len(open) < 3 {
		t.Skip("this store opens too few chats")
	}
	// 固定前三个，第四个拖到最上面。
	for _, ch := range open[:3] {
		c.store.Pin(ch.ID)
	}
	top := open[0]
	last := open[2]
	tt := ui.NewTester(c.viewFn(), 1200, 800)
	tt.Frame()

	box, ok := tt.Find("打开 " + last.Name)
	if !ok {
		t.Fatalf("no dock icon for %s: %q", last.Name, tt.Texts())
	}
	x, y := box.X+box.W/2, box.Y+box.H/2
	tt.Press(x, y)
	for i := 1; i <= 6; i++ {
		tt.Move(x, y-float32(i)*15)
	}
	tt.Release(x, y-90)
	tt.Frame()

	if got := c.store.PinnedChats()[0].ID; got != last.ID {
		t.Errorf("the drag left %v on top, want %v", got, last.ID)
	}
	if got := c.store.PinnedChats()[1].ID; got != top.ID {
		t.Errorf("the next one is %v, want %v", got, top.ID)
	}
}

// TestMoveOpenTo checks moving an open chat along the list, which is what
// dragging a tab does.
func TestMoveOpenTo(t *testing.T) {
	c := testChatbox(t)
	open := c.store.OpenChats()
	if len(open) < 3 {
		t.Skip("this store opens too few chats")
	}
	first, third := open[0], open[2]
	if !c.store.MoveOpenTo(third.ID, 0) {
		t.Fatal("a move to the front did nothing")
	}
	got := c.store.OpenChats()
	if got[0].ID != third.ID || got[1].ID != first.ID {
		t.Errorf("moving to the front gave %v %v", got[0].Name, got[1].Name)
	}
	// 位置越界、原地不动都不算移动。
	if c.store.MoveOpenTo(third.ID, len(open)) {
		t.Error("a move past the end said it moved")
	}
	if c.store.MoveOpenTo(third.ID, 0) {
		t.Error("a move to where it is said it moved")
	}

	c.saveStore()
	if again, err := loadStore(c.opts.DataDir); err != nil {
		t.Fatal(err)
	} else if again.Open[0] != third.ID {
		t.Errorf("the file keeps %q first, want %q", again.Open[0], third.ID)
	}
}

// TestTabDragReorders checks the drag itself: dragging a tab over another
// one puts it there.
func TestTabDragReorders(t *testing.T) {
	c := testChatbox(t)
	open := c.store.OpenChats()
	if len(open) < 3 {
		t.Skip("this store opens too few chats")
	}
	first := open[0]
	third := open[2]
	tt := ui.NewTester(c.viewFn(), 1200, 800)
	tt.Frame()

	from, ok := tt.Find(first.Name)
	if !ok {
		t.Fatalf("no tab named %s: %q", first.Name, tt.Texts())
	}
	to, ok := tt.Find(third.Name)
	if !ok {
		t.Fatalf("no tab named %s", third.Name)
	}
	x0, y0 := from.X+from.W/2, from.Y+from.H/2
	x1 := to.X + to.W/2
	// 拖的过程中不要再手动 Frame：Tester 的每次事件本就会推动帧，
	// 多插一帧会把这一帧的位移吃掉。
	tt.Press(x0, y0)
	for i := 1; i <= 6; i++ {
		tt.Move(x0+(x1-x0)*float32(i)/6, y0)
	}
	tt.Release(x1, y0)
	tt.Frame()

	// 第一个标签落到第三个位置上：它现在排第三，原来的第二个顶上来。
	if got := c.store.OpenChats()[2].ID; got != first.ID {
		t.Errorf("the third tab is %q, want %q", got, first.ID)
	}
	if got := c.store.OpenChats()[0].ID; got == first.ID {
		t.Error("the dragged tab stayed first")
	}
}

// TestPinLeadsWithTheWindowButtons checks which side the pin takes: the one
// the window's own buttons leave free. macOS keeps the traffic lights on the
// left, Windows the minimise, maximise and close on the right.
func TestPinLeadsWithTheWindowButtons(t *testing.T) {
	for _, c := range []struct {
		name string
		bar  ui.TitleBar
		want bool
	}{
		{"macOS", ui.TitleBar{Height: 28, Left: 61}, false},
		{"Windows", ui.TitleBar{Height: 32, Right: 138}, true},
		{"no buttons", ui.TitleBar{}, false},
	} {
		if got := pinLeads(c.bar); got != c.want {
			t.Errorf("%s: pinLeads=%v, want %v", c.name, got, c.want)
		}
	}
}

// TestAlwaysOnTopChecksTheStore checks the toggle the toolbar and the
// settings share.
func TestAlwaysOnTopChecksTheStore(t *testing.T) {
	c := testChatbox(t)
	c.store.AlwaysOnTop = true
	if err := c.store.Save(); err != nil {
		t.Fatal(err)
	}
	if again, err := loadStore(c.opts.DataDir); err != nil || !again.AlwaysOnTop {
		t.Errorf("always on top did not reach the file: %v %v", again.AlwaysOnTop, err)
	}
}

// TestDockSwitchesChats checks the dock: a click on an icon shows that
// chat, and the toolbar names it.
func TestDockSwitchesChats(t *testing.T) {
	c := testChatbox(t)
	open := c.store.OpenChats()
	c.store.SetActive(open[0].ID)

	tt := ui.NewTester(c.viewFn(), 1200, 800)
	if !tt.HasText(open[0].Name) {
		t.Fatalf("the toolbar does not name %s: %q", open[0].Name, tt.Texts())
	}
	// The dock's bottom holds the new-chat button: a chat is added from the
	// tab strip's +, or ⌘N. Both are icon buttons, which the tester finds by
	// their label, as the icons have no text.
	if box, ok := tt.Find("新增聊天"); !ok {
		t.Errorf("no add button in the tab strip: %q", tt.Texts())
	} else if box.X < dockWidth {
		t.Errorf("the add button is at x=%v, in the dock", box.X)
	}
	// The chats' names are on their tabs, in the plugin's top row.
	if box, ok := tt.Find(open[0].Name); !ok {
		t.Error("no tab names the chat")
	} else if box.Y > 44 {
		t.Errorf("the tab is at y=%v, below the title bar", box.Y)
	}
	if err := tt.Click("打开 " + open[0].Name); err != nil {
		t.Fatalf("the dock's icon of %s: %v", open[0].Name, err)
	}
	if err := tt.Click("打开 " + open[1].Name); err != nil {
		t.Fatalf("the dock's icon of %s: %v", open[1].Name, err)
	}
	if c.store.Active != open[1].ID {
		t.Errorf("the dock did not switch chats, showing %q", c.store.Active)
	}
	tt.Frame()
	if !tt.HasText(open[1].Name) {
		t.Errorf("no tab names %s: %q", open[1].Name, tt.Texts())
	}
}

// TestDockSizesFit checks that the biggest circle of the dock fits inside
// it: a ring wider than the column leaves would be cut at its edges, which
// is what happened when the dock was 58 wide with 6 of padding and a 48
// ring.
func TestDockSizesFit(t *testing.T) {
	const padding = float32(4)
	if got, want := dockRing+2*padding, dockWidth; got > want {
		t.Errorf("the circle, %.0f with the padding, is wider than the dock's %.0f", got, want)
	}
	if dockIcon >= dockRing {
		t.Errorf("the icon (%.0f) leaves no ring in the circle (%.0f)", dockIcon, dockRing)
	}
}

// TestChatMenuItems checks the one list of a chat's menu: its view-side
// menu and the native one the toolbar's ⋯ pops up hold the same items.
func TestChatMenuItems(t *testing.T) {
	c := testChatbox(t)
	ch := c.store.All()[0]

	native := c.chatMenuNative(ch)
	got := labelsList(native)
	want := []string{
		"编辑聊天…", "固定到 Dock 栏", "---",
		"重新载入", "开发者工具", "在浏览器中打开", "清空缓存…", "---",
		"关闭标签页",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("the menu holds\n  %v\nwant\n  %v", got, want)
	}

	// The same menu on a tab, through the view: right-clicking it lists
	// the same labels.
	tt := ui.NewTester(c.viewFn(), 1200, 800)
	if err := tt.RightClick(ch.Name); err != nil {
		t.Fatalf("right-click the chat's tab: %v", err)
	}
	shown := tt.Menu()
	if len(shown) != len(want) {
		t.Fatalf("the tab's menu holds %v, want %v", shown, want)
	}
	for i, label := range want {
		if label != "---" && shown[i] != label {
			t.Errorf("item %d is %q, want %q", i, shown[i], label)
		}
	}
}

// TestTabsSwitchAndClose checks the tab strip: a click on a tab shows that
// chat, and a click on the close button beside it takes it out of the dock.
func TestTabsSwitchAndClose(t *testing.T) {
	c := testChatbox(t)
	open := c.store.OpenChats()
	c.store.SetActive(open[0].ID)
	tt := ui.NewTester(c.viewFn(), 1200, 800)

	for _, ch := range open[:3] {
		if !tt.HasText(ch.Name) {
			t.Fatalf("no tab named %s: %q", ch.Name, tt.Texts())
		}
	}
	if box, ok := tt.Find(open[1].Name); !ok {
		t.Fatal("no box for the second tab")
	} else if box.Y > 38 {
		t.Errorf("the tab is at y=%v, not in the strip", box.Y)
	}

	if err := tt.Click(open[1].Name); err != nil {
		t.Fatalf("click the tab: %v", err)
	}
	if c.store.Active != open[1].ID {
		t.Errorf("the tab did not switch chats, showing %q", c.store.Active)
	}

	if err := tt.Click("关闭 " + open[1].Name); err != nil {
		t.Fatalf("click the close button: %v", err)
	}
	if c.store.IsOpen(open[1].ID) {
		t.Error("the close button did not close the tab")
	}
	if c.store.Active != open[0].ID {
		t.Errorf("after closing, the app shows %q", c.store.Active)
	}
}

// TestAddressBarShowsTheAddress checks the address bar: the toolbar is off
// by default, and once on it shows the page's own address, ready to edit.
func TestAddressBarShowsTheAddress(t *testing.T) {
	c := testChatbox(t)
	ch := c.store.All()[0]
	c.store.SetActive(ch.ID)
	c.pageURL[ch.ID] = "https://chat.example.com/c/42"

	tt := ui.NewTester(c.viewFn(), 1200, 800)
	// 后退按钮是那一行独有的，用它判断整行在不在。
	if tt.HasText("后退") {
		t.Error("the toolbar shows while it is off")
	}

	c.store.ShowToolbar = true
	tt.Frame()
	if !tt.HasText("后退") {
		t.Fatalf("the toolbar is not drawn: %q", tt.Texts())
	}
	if c.addrText != "https://chat.example.com/c/42" {
		t.Errorf("the address bar reads %q", c.addrText)
	}
}

// TestAddressBarEdits checks that the address bar opens for typing when
// clicked, and that what is typed stays there instead of being overwritten
// by the page's own address.
func TestAddressBarEdits(t *testing.T) {
	c := testChatbox(t)
	c.store.ShowToolbar = true
	ch := c.store.All()[0]
	c.store.SetActive(ch.ID)
	c.pageURL[ch.ID] = "https://chat.example.com/"
	tt := ui.NewTester(c.viewFn(), 1200, 800)
	tt.Frame()

	if err := tt.Click("地址"); err != nil {
		t.Fatalf("click the address bar: %v", err)
	}
	tt.Frame()
	if !c.addrFocused {
		t.Fatal("clicking the address bar did not open it for typing")
	}
	tt.Type("/new")
	tt.Frame()
	if !strings.HasSuffix(c.addrText, "/new") {
		t.Errorf("what was typed reads %q", c.addrText)
	}
	// 页面自己的地址不会再盖掉正在输入的内容。
	c.pageURL[ch.ID] = "https://changed.example/"
	tt.Frame()
	if !strings.HasSuffix(c.addrText, "/new") {
		t.Errorf("the page's address overwrote the typing: %q", c.addrText)
	}
}

// TestAddressTarget checks what the address bar does with what was typed.
func TestAddressTarget(t *testing.T) {
	c := testChatbox(t)
	for typed, want := range map[string]string{
		"example.com":         "https://example.com",
		"https://a.example/x": "https://a.example/x",
		"http://b.example/":   "http://b.example/",
	} {
		if got := c.addressTarget(typed); got != want {
			t.Errorf("%q became %q, want %q", typed, got, want)
		}
	}
	if got := c.addressTarget("今天的天气"); !strings.HasPrefix(got, "https://") {
		t.Errorf("words became %q, want a search", got)
	}
}

// TestLibraryEditButton checks the pencil at the end of a chat's row: it
// opens that chat's editor, and puts the list away.
func TestLibraryEditButton(t *testing.T) {
	c := testChatbox(t)
	ch := c.store.All()[0]
	c.library = true
	tt := ui.NewTester(c.viewFn(), 1200, 800)
	tt.Frame()

	if err := tt.Click("编辑 " + ch.Name); err != nil {
		t.Fatalf("click the edit button: %v", err)
	}
	tt.Frame()
	if c.library {
		t.Error("the list stayed open over the editor")
	}
	if !c.editor {
		t.Fatal("the edit button opened no editor")
	}
	if c.draft.ID != ch.ID {
		t.Errorf("the editor edits %q, want %q", c.draft.ID, ch.ID)
	}
}

// TestLibraryListsChats checks the library dialog lists every chat.
func TestLibraryListsChats(t *testing.T) {
	c := testChatbox(t)
	tt := ui.NewTester(c.viewFn(), 1200, 800)
	c.library = true
	tt.Frame()
	if !tt.HasText("聊天列表") {
		t.Fatalf("the library did not open: %q", tt.Texts())
	}
	if !tt.HasText("恢复内置聊天") {
		t.Error("no way to restore the builtin chats")
	}
	tt.Click("关闭")
	tt.Frame()
	if c.library {
		t.Error("the library did not close")
	}
}

// TestEditorSavesAChat checks the editor: a URL without a scheme gets one,
// a chat without a name takes its host's, and the CSS is kept.
func TestEditorSavesAChat(t *testing.T) {
	c := testChatbox(t)
	tt := ui.NewTester(c.viewFn(), 1200, 800)

	c.openEditor("", 0)
	tt.Frame()
	if !tt.HasText("新增聊天") {
		t.Fatalf("the editor did not open: %q", tt.Texts())
	}

	// Without a URL the editor keeps a message, not a chat.
	tt.Click("保存")
	tt.Frame()
	if got, want := len(c.store.All()), len(builtinChats()); got != want {
		t.Fatalf("the editor saved a chat without a URL: %d chats", got)
	}
	if c.draft.Error == "" {
		t.Error("the editor shows no message for a missing URL")
	}

	// The fields change the draft, as typing does.
	c.draft.Name = "我的聊天"
	c.draft.URL = "example.com/chat"
	c.draft.CSS = "body { color: red; }"
	c.draft.JS = "window.x = 1;"
	c.draft.Zoom = "125%"
	tt.Frame()
	tt.Click("保存")
	tt.Frame()

	ch := c.store.Find(c.store.Active)
	if ch == nil {
		t.Fatal("no chat was saved")
	}
	if ch.Name != "我的聊天" {
		t.Errorf("name %q", ch.Name)
	}
	if ch.URL != "https://example.com/chat" {
		t.Errorf("URL %q", ch.URL)
	}
	if !strings.Contains(ch.CSS, "color: red") || ch.JS != "window.x = 1;" {
		t.Errorf("CSS %q, JS %q", ch.CSS, ch.JS)
	}
	if ch.Zoom != 1.25 {
		t.Errorf("zoom %v", ch.Zoom)
	}
	if !c.store.IsOpen(ch.ID) {
		t.Error("the saved chat is not in the dock")
	}

	// A chat without a name takes the host of its URL.
	c.openEditor("", 0)
	c.draft.URL = "https://chat.example.org/"
	c.saveDraft()
	named := c.store.Find(c.store.Active)
	if named == nil || named.Name != "chat.example.org" {
		t.Errorf("name %q, want the host", named.Name)
	}
}

// TestClosingTheChatOpenShowsAnother checks that closing the chat the app
// shows picks another one of the dock, and that the last one leaves none.
func TestClosingTheChatOpenShowsAnother(t *testing.T) {
	c := testChatbox(t)
	open := c.store.OpenChats()
	first, second := open[0], open[1]
	c.store.SetActive(first.ID)

	c.closeChat(first.ID)
	if c.store.Active != second.ID {
		t.Fatalf("after closing %s the app shows %q, want %s", first.Name, c.store.Active, second.Name)
	}
	if c.store.IsOpen(first.ID) {
		t.Error("the closed chat is still in the dock")
	}

	for _, id := range append([]string{}, c.store.Open...) {
		c.closeChat(id)
	}
	if c.store.Active != "" {
		t.Errorf("the app still shows %q with an empty dock", c.store.Active)
	}
	if len(c.store.OpenChats()) != 0 {
		t.Error("the dock is not empty")
	}
	if len(c.store.All()) != len(builtinChats()) {
		t.Error("closing a chat removed it from the library")
	}
}

// TestValidateProxy checks what the editor takes as a proxy: the three
// modes, an HTTP or SOCKS5 proxy with its port, and nothing else.
func TestValidateProxy(t *testing.T) {
	for _, spec := range []string{
		"", "direct",
		"http://127.0.0.1:7890",
		"https://proxy.lan:8443",
		"http://proxy.lan",
		"socks5://127.0.0.1:1080",
		"socks5h://user:secret@127.0.0.1:1080",
	} {
		if err := validateProxy(spec); err != nil {
			t.Errorf("%q was refused: %v", spec, err)
		}
	}
	for _, spec := range []string{
		"socks5://127.0.0.1",     // no port
		"ftp://127.0.0.1:21",     // not a proxy Go or the system speaks
		"http://",                // no host
		"127.0.0.1:7890",         // no scheme
		"http://proxy.lan:99999", // no such port
		"http://proxy.lan:abc",   // not a port
	} {
		if err := validateProxy(spec); err == nil {
			t.Errorf("%q was taken for a proxy", spec)
		}
	}
}

// TestProxyModes checks what the editor's modes and its text mean.
func TestProxyModes(t *testing.T) {
	if got := proxySpecOf(proxyModes[0], "http://x:1"); got != "" {
		t.Errorf("跟随系统 saved %q", got)
	}
	if got := proxySpecOf(proxyModes[1], "http://x:1"); got != proxyDirect {
		t.Errorf("直连 saved %q", got)
	}
	if got := proxySpecOf(proxyModes[2], " http://x:1 "); got != "http://x:1" {
		t.Errorf("自定义 saved %q", got)
	}
	for spec, want := range map[string]string{
		"":           proxyModes[0],
		proxyDirect:  proxyModes[1],
		"http://x:1": proxyModes[2],
	} {
		if got := proxyModeOf(spec); got != want {
			t.Errorf("%q read as %q, want %q", spec, got, want)
		}
	}
	got := parseBypass("localhost\n*.lan, example.com;foo.com\n\n bar.com")
	want := []string{"localhost", "*.lan", "example.com", "foo.com", "bar.com"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("bypass %q, want %q", got, want)
	}
	if got := describeProxyFully("http://x:1"); !strings.Contains(got, "http://x:1") {
		t.Errorf("a proxy reads as %q", got)
	}
	if got := describeProxyFully(""); !strings.Contains(got, "系统") {
		t.Errorf("no proxy reads as %q", got)
	}
}

// TestEditorSavesTheProxy checks the editor's proxy tab: what it saves,
// and that a proxy the system cannot parse keeps the dialog open on it.
func TestEditorSavesTheProxy(t *testing.T) {
	c := testChatbox(t)
	tt := ui.NewTester(c.viewFn(), 1200, 800)

	c.openEditor("", tabProxy)
	tt.Frame()
	if !tt.HasText("代理") || !tt.HasText("跟随系统") {
		t.Fatalf("the proxy tab does not show: %q", tt.Texts())
	}
	c.draft.Name = "走代理的聊天"
	c.draft.URL = "https://chat.example.com/"
	c.draft.ProxyMode = proxyModes[2]
	c.draft.ProxyURL = "http://127.0.0.1:7890"
	c.draft.Bypass = "localhost\n*.lan"
	tt.Frame()
	tt.Click("保存")
	tt.Frame()

	ch := c.store.Find(c.store.Active)
	if ch == nil {
		t.Fatal("no chat was saved")
	}
	if ch.Proxy != "http://127.0.0.1:7890" {
		t.Errorf("proxy %q", ch.Proxy)
	}
	if strings.Join(ch.ProxyBypass, " ") != "localhost *.lan" {
		t.Errorf("bypass %q", ch.ProxyBypass)
	}

	// A proxy the system cannot parse keeps the dialog open, on its tab.
	c.openEditor(ch.ID, tabBasic)
	c.draft.ProxyMode = proxyModes[2]
	c.draft.ProxyURL = "socks5://127.0.0.1"
	tt.Frame()
	tt.Click("保存")
	tt.Frame()
	if !c.editor {
		t.Error("the editor closed on a proxy that cannot work")
	}
	if c.editorTab != tabProxy {
		t.Errorf("the editor stayed on tab %d, want the proxy one", c.editorTab)
	}
	if c.draft.Error == "" {
		t.Error("the editor shows no message for a bad proxy")
	}
	if saved := c.store.Find(ch.ID); saved.Proxy != "http://127.0.0.1:7890" {
		t.Errorf("the bad proxy reached the chat: %q", saved.Proxy)
	}
}

// TestProxyOfAChatIsKept checks that a chat's proxy and its bypass list
// reach the file, and come back.
func TestProxyOfAChatIsKept(t *testing.T) {
	c := testChatbox(t)
	ch := &Chat{
		Name: "代理聊天", URL: "https://example.com/",
		Proxy:       "socks5://user:pw@127.0.0.1:1080",
		ProxyBypass: []string{"localhost", "*.lan"},
	}
	c.store.Add(ch)
	c.store.SetActive(ch.ID)
	if err := c.store.Save(); err != nil {
		t.Fatal(err)
	}
	again, err := loadStore(c.opts.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	got := again.Find(ch.ID)
	if got == nil || got.Proxy != ch.Proxy {
		t.Fatalf("proxy came back as %+v", got)
	}
	if strings.Join(got.ProxyBypass, " ") != "localhost *.lan" {
		t.Errorf("bypass %q", got.ProxyBypass)
	}
}

// TestTextFragment checks the link the menu copies for a selection: the
// page's URL with a text fragment, which browsers highlight.
func TestTextFragment(t *testing.T) {
	if got := textFragment("https://example.com/doc#part2", "月度均价 测算"); got !=
		"https://example.com/doc#:~:text=%E6%9C%88%E5%BA%A6%E5%9D%87%E4%BB%B7%20%E6%B5%8B%E7%AE%97" {
		t.Errorf("fragment %q", got)
	}
	if got := textFragment("", "x"); got != "" {
		t.Errorf("no page reads as %q", got)
	}
	if got := textFragment("https://example.com/", "  "); got != "https://example.com/" {
		t.Errorf("no text reads as %q", got)
	}
	long := strings.Repeat("字", 200)
	got := textFragment("https://example.com/", long)
	if !strings.HasPrefix(got, "https://example.com/#:~:text=") {
		t.Fatalf("long fragment %q", got)
	}
	encoded := strings.TrimPrefix(got, "https://example.com/#:~:text=")
	decoded, err := url.QueryUnescape(encoded)
	if err != nil {
		t.Fatalf("the fragment does not decode: %v", err)
	}
	if runes := len([]rune(decoded)); runes != 120 {
		t.Errorf("the fragment holds %d runes of the text, want 120", runes)
	}
}

// TestSearchURL checks the URL the menu searches with, from the settings'
// template.
func TestSearchURL(t *testing.T) {
	c := testChatbox(t)
	if got := c.searchURL("月度 均价"); got != "https://cn.bing.com/search?q=%E6%9C%88%E5%BA%A6+%E5%9D%87%E4%BB%B7" {
		t.Errorf("default search %q", got)
	}
	c.store.SearchURL = "https://www.baidu.com/s?wd=%s&ie=utf-8"
	if got := c.searchURL("abc"); got != "https://www.baidu.com/s?wd=abc&ie=utf-8" {
		t.Errorf("own search %q", got)
	}
	// A template with nowhere to put the words falls back to the app's.
	c.store.SearchURL = "https://example.com/none"
	if got := c.searchURL("abc"); !strings.HasPrefix(got, "https://cn.bing.com/search?q=") {
		t.Errorf("a template without %s gave %q", "%s", got)
	}
}

// TestPageMenu checks the menu a page shows on a right-click: the web
// view's items stay, and a browser's are added, without doubling the ones
// the web view already has.
func TestPageMenu(t *testing.T) {
	c := testChatbox(t)
	ch := c.store.All()[0]
	c.pageURL[ch.ID] = "https://chat.example.com/c/1"

	// What WebKit gives for a selection: copying, looking up.
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{ID: mygo.ContextMenuCopy, Label: "拷贝"},
		{ID: mygo.ContextMenuLookUp, Label: "查询"},
	})
	e := &mygo.ContextMenuEvent{
		SelectionText: "支持用户选择不同套餐测算月度均价",
		LinkURL:       "https://chat.example.com/plan",
		Menu:          menu,
	}
	c.pageMenuFor(e, ch, nil)

	labels := map[string]bool{}
	for _, it := range menu.Items() {
		if it.Label != "" {
			labels[it.Label] = true
		}
	}
	for _, want := range []string{
		"重新载入", "复制所选中内容的链接", "在浏览器中搜索“支持用户选择不同套餐测算月度均价”",
		"复制链接地址", "用默认浏览器打开链接", "复制页面地址", "用默认浏览器打开当前页", "打印…",
	} {
		if !labels[want] {
			t.Errorf("the menu has no %q: %v", want, labelsList(menu))
		}
	}
	if labels["复制选中文字"] {
		t.Error("the menu copies the selection twice: WebKit's item was there")
	}
	if menu.ItemByID(mygo.ContextMenuCopy) == nil {
		t.Error("WebKit's own copy item is gone")
	}
	// The web view gave no navigation of its own, so the app's go first.
	if first := menu.Items()[0]; first.ID != "mychatbox.back" {
		t.Errorf("the menu begins with %q, want the navigation items", first.Label)
	}

	// A menu of the web view's own that already has them: the app adds no
	// second copy of any of it.
	full := mygo.NewMenu([]*mygo.MenuItem{
		{ID: mygo.ContextMenuBack, Label: "返回"},
		{ID: mygo.ContextMenuForward, Label: "前进"},
		{ID: mygo.ContextMenuReload, Label: "重新载入"},
		{ID: mygo.ContextMenuCopy, Label: "拷贝"},
		{ID: mygo.ContextMenuCopyLink, Label: "拷贝链接"},
		{ID: mygo.ContextMenuPrint, Label: "打印"},
		{ID: mygo.ContextMenuInspect, Label: "检查元素"},
	})
	e2 := &mygo.ContextMenuEvent{SelectionText: "x", Menu: full}
	c.pageMenuFor(e2, ch, nil)
	count := 0
	for _, it := range full.Items() {
		if it.ID == "mychatbox.copyLink" || it.ID == "mychatbox.print" || it.ID == "mychatbox.inspect" {
			count++
		}
	}
	if count != 0 {
		t.Errorf("the app added %d items the web view already had: %v", count, labelsList(full))
	}

	// No selection, no link: the page's own address is still offered.
	plain := mygo.NewMenu(nil)
	c.pageMenuFor(&mygo.ContextMenuEvent{Menu: plain}, ch, nil)
	if plain.ItemByID("mychatbox.copyPage") == nil {
		t.Errorf("no copy of the page address: %v", labelsList(plain))
	}
	if plain.ItemByID("mychatbox.copySelectionLink") != nil {
		t.Error("the menu offers a selection link with nothing selected")
	}
}

// TestPreloadInjects checks the script a chat's pages get: its CSS and JS
// as JavaScript literals, and the hook the plugin changes them through.
func TestPreloadInjects(t *testing.T) {
	ch := &Chat{ID: "abc", CSS: "body { content: \"a\" }\n", JS: `console.log("</script>")`}
	script := preloadScript(ch)
	if !strings.Contains(script, jsLiteral(ch.CSS)) {
		t.Error("the CSS is not in the script")
	}
	if !strings.Contains(script, "__mychatboxApply") {
		t.Error("the script has no hook to change the CSS")
	}
	apply := applyScript(ch, true)
	if !strings.HasSuffix(apply, "true)") {
		t.Errorf("apply does not run the JS: %s", apply)
	}
	if !strings.Contains(apply, `\"a\"`) {
		t.Errorf("the CSS is not encoded for JavaScript: %s", apply)
	}
}

// TestDetectMetaReadsATitleAndIcon checks the name and icon a page gives,
// with the site served by the test.
func TestDetectMetaReadsATitleAndIcon(t *testing.T) {
	icon := []byte("\x89PNG\r\n\x1a\nnot really a png")
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(`<!doctype html><html><head>
			<title> 火苗 Chat | 对话 </title>
			<link rel="icon" type="image/png" sizes="64x64" href="/static/icon.png">
		</head><body>hi</body></html>`))
	})
	mux.HandleFunc("/static/icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(icon)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	meta, err := detectMeta(t.Context(), srv.URL)
	if err != nil {
		t.Fatalf("detect: %v", err)
	}
	if meta.Title != "火苗 Chat | 对话" {
		t.Errorf("title %q", meta.Title)
	}
	if meta.IconURL != srv.URL+"/static/icon.png" {
		t.Errorf("icon URL %q", meta.IconURL)
	}
	if len(meta.IconData) != len(icon) {
		t.Errorf("icon data %d bytes", len(meta.IconData))
	}
	if meta.IconExt != "png" {
		t.Errorf("icon extension %q", meta.IconExt)
	}
}

// TestChooseIconPrefersPNG checks the icon the app picks from a page's
// links: a bitmap over an .ico, and the favicon when the page links none.
func TestChooseIconPrefersPNG(t *testing.T) {
	base, err := parseURL("https://chat.example.com/app")
	if err != nil {
		t.Fatal(err)
	}
	got := chooseIcon([]iconLink{
		{href: "/favicon.ico", rel: "icon"},
		{href: "/icon.png", rel: "icon", typ: "image/png", sizes: "32x32"},
		{href: "/big.png", rel: "apple-touch-icon", sizes: "180x180"},
	}, base)
	if want := "https://chat.example.com/big.png"; got != want {
		t.Errorf("icon %q, want %q", got, want)
	}
	if got := chooseIcon(nil, base); got != "https://chat.example.com/favicon.ico" {
		t.Errorf("fallback icon %q", got)
	}
}

// TestParseURL checks the URL a chat is given.
func TestParseURL(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"chat.deepseek.com", "https://chat.deepseek.com"},
		{" https://example.com/a?b=c ", "https://example.com/a?b=c"},
		{"http://localhost:8080/x", "http://localhost:8080/x"},
	} {
		u, err := parseURL(c.in)
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if u.String() != c.want {
			t.Errorf("%q: got %q, want %q", c.in, u.String(), c.want)
		}
	}
	for _, in := range []string{"", "   ", "file:///etc/passwd", "javascript:alert(1)", "https://"} {
		if _, err := parseURL(in); err == nil {
			t.Errorf("%q was accepted", in)
		}
	}
}

// TestZoomLabels checks the zoom the editor shows and reads.
func TestZoomLabels(t *testing.T) {
	for _, zoom := range []float64{0.8, 1, 1.25} {
		label := zoomLabel(zoom)
		if got := zoomValue(label); got != zoom {
			t.Errorf("%v reads as %v through %q", zoom, got, label)
		}
	}
	if got := zoomValue("bad"); got != 1 {
		t.Errorf("bad label reads as %v", got)
	}
}

// TestToolbarSettingChat checks the switch that shows the row of page
// controls: off at first, kept in the file, and drawn or not as it says.
func TestToolbarSettingChat(t *testing.T) {
	c := testChatbox(t)
	if c.store.ShowToolbar {
		t.Error("the toolbar is on at first")
	}
	c.store.ShowToolbar = true
	ch := c.store.All()[0]
	c.store.SetActive(ch.ID)
	tt := ui.NewTester(c.viewFn(), 1200, 800)
	tt.Frame()
	// 地址栏画出来了：那一行跟着 store 走。
	if !tt.HasText("地址") {
		t.Errorf("the toolbar is not drawn: %q", tt.Texts())
	}
}
