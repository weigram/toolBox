package chatbox

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// activate shows a chat: it joins the dock, and the plugin opens its page.
func (c *Chatbox) activate(id string) {
	ch := c.store.Find(id)
	if ch == nil {
		return
	}
	c.store.SetActive(id)
	if err := c.store.Save(); err != nil {
		log.Printf("toolBox: 保存聊天失败：%v", err)
	}
	c.syncTitle()
	// A chat picked from the always-shown tab bar brings chatBox forward.
	if c.opts.OnChatActivated != nil {
		c.opts.OnChatActivated()
	}
	// The view is made between frames: a web view is not made while the
	// window builds one.
	if w := c.opts.Win; w != nil {
		w.Update(func() { c.openView(ch) })
		w.Invalidate()
	}
}

// openView creates the chat's web view, once.
func (c *Chatbox) openView(ch *Chat) {
	if c.opts.Win == nil || c.viewOf(ch) != nil {
		return
	}
	v, err := c.opts.Win.NewWebView(mygo.WebViewOptions{
		URL: ch.URL,
		Page: mygo.PageOptions{
			PreloadScript:    preloadScript(ch),
			PreloadAllFrames: ch.AllFrames,
			UserAgent:        strings.TrimSpace(ch.UserAgent),
			ZoomFactor:       zoomOf(ch),
			Session:          c.sessionOf(ch),
			// 打包后的 app 里 mygo 默认关掉网页检查器（它按 production 判断），
			// 但这是给人自己用的聚合浏览器，右键「开发者工具」得能开。
			DevTools: mygo.DevToolsEnabled,
		},
		BackgroundColor: "light-dark(#ffffff, #1e1e1e)",
	})
	if err != nil {
		c.toast("打开 " + ch.Name + " 失败：" + err.Error())
		return
	}
	c.views[ch.ID] = v
	v.Page().OnDidNavigate(func(url string) {
		c.pageURL[ch.ID] = url
		c.invalidate()
	})
	// The page's context menu, as a browser's: the web view's own items,
	// with the plugin's around them.
	v.Page().OnContextMenu(func(e *mygo.ContextMenuEvent) { c.pageMenu(e, ch, v) })
	v.Page().OnDidFinishLoad(func() {
		c.invalidate()
		if debugWanted() {
			log.Printf("debug: loaded %s <%s>", ch.Name, c.pageURL[ch.ID])
		}
		c.autoIcon(ch, v)
	})
	v.Page().OnDidFailLoad(func(e *mygo.LoadError) {
		if e.URL != "" {
			c.toast("打不开 " + ch.Name + "：" + e.Description)
		}
	})
	c.invalidate()
}

// sessionOf returns the chat's own session: one it asked for, to keep its
// website data apart, and one a proxy needs, since the system takes
// proxies per store. It is nil for a chat that shares the app's default
// one.
func (c *Chatbox) sessionOf(ch *Chat) *mygo.Session {
	if !ch.Isolated && strings.TrimSpace(ch.Proxy) == "" {
		return nil
	}
	s, ok := c.sessions[ch.ID]
	if !ok {
		s = mygo.NewSession("chat-" + ch.ID)
		c.sessions[ch.ID] = s
	}
	// Applied every time the chat opens, so that a proxy the user changed,
	// or took away, reaches the pages from their next request on.
	if err := s.SetProxy(strings.TrimSpace(ch.Proxy), ch.ProxyBypass...); err != nil {
		c.toast(ch.Name + " 的代理没生效：" + err.Error())
		// A chat that only wanted a proxy keeps sharing the app's
		// session, and its sign-ins, where the system has none for it.
		if !ch.Isolated {
			return nil
		}
	}
	return s
}

// closeChat takes a chat out of the dock, and closes its page.
func (c *Chatbox) closeChat(id string) {
	if v, ok := c.views[id]; ok {
		v.Destroy()
		delete(c.views, id)
		delete(c.pageURL, id)
	}
	c.store.Close(id)
	if err := c.store.Save(); err != nil {
		log.Printf("toolBox: 保存聊天失败：%v", err)
	}
	c.syncTitle()
	// The chat that takes its place opens too, so the window never waits
	// for one nobody asked for.
	if next := c.store.Active; next != "" && c.opts.Win != nil {
		c.activate(next)
		return
	}
	c.invalidate()
}

// deleteChat deletes a chat from the library, once the user confirms. The
// dialog waits for a frame of its own: a menu reports a choice while the
// window builds one, and a system dialog is not opened there.
func (c *Chatbox) deleteChat(id string) {
	if c.opts.Win == nil {
		return
	}
	c.opts.Win.Update(func() { c.confirmDelete(id) })
}

// confirmDelete asks about deleting a chat, and deletes it.
func (c *Chatbox) confirmDelete(id string) {
	ch := c.store.Find(id)
	if ch == nil {
		return
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:       c.opts.Win,
		Type:         mygo.MessageWarning,
		Title:        "删除聊天",
		Message:      "从聊天列表删除「" + ch.Name + "」？",
		Detail:       "它的图标和自定义的 CSS、JS 会一起删除。",
		Buttons:      []string{"删除", "取消"},
		CancelButton: 1,
	})
	if err != nil || res.Button != 0 {
		return
	}
	c.closeChat(id)
	c.store.Remove(id)
	c.icons.drop(ch.Icon)
	if err := c.store.Save(); err != nil {
		log.Printf("toolBox: 保存聊天失败：%v", err)
	}
	c.invalidate()
}

// chatAction is one item of a chat's menu.
type chatAction struct {
	label string
	run   func()
	// disabled grays the item out: “添加到 Dock 栏” of a chat already there.
	disabled bool
}

// chatActions are the items of a chat's menu, which its dock icon, its tab
// and the toolbar's ⋯ all show.
func (c *Chatbox) chatActions(ch *Chat) []chatAction {
	return []chatAction{
		{label: "编辑聊天…", run: func() { c.openEditor(ch.ID, tabBasic) }},
		// 固定到 Dock 栏：固定的一直显示，点一次换一种状态。
		c.pinAction(ch),
		{},
		{label: "重新载入", run: func() { c.reloadChat(ch) }},
		{label: "开发者工具", run: func() { c.devTools(ch) }},
		{label: "在浏览器中打开", run: func() {
			if err := mygo.Shell.OpenExternal(ch.URL); err != nil {
				c.toast("打不开浏览器：" + err.Error())
			}
		}},
		{label: "清空缓存…", run: func() { c.clearChatPrompt(ch) }},
		{},
		{label: "关闭标签页", run: func() { c.closeChat(ch.ID) }},
	}
}

// reloadChat reloads a chat's page. The page work waits for the next frame:
// a menu reports its choice while the window builds one, and a web view
// does nothing asked there.
func (c *Chatbox) reloadChat(ch *Chat) {
	if c.opts.Win == nil {
		return
	}
	c.opts.Win.Update(func() {
		v := c.viewOf(ch)
		if v == nil {
			c.toast(ch.Name + " 还没打开")
			return
		}
		v.Page().Reload()
	})
}

// devTools opens the page's inspector, between frames for the same reason.
func (c *Chatbox) devTools(ch *Chat) {
	if c.opts.Win == nil {
		return
	}
	c.opts.Win.Update(func() {
		v := c.viewOf(ch)
		if v == nil {
			c.toast(ch.Name + " 还没打开")
			return
		}
		v.Page().OpenDevTools()
	})
}

// clearChatPrompt asks what to clear of a chat's web data: the cache alone,
// or its sign-ins too, which is what a page stuck in a bad state wants.
func (c *Chatbox) clearChatPrompt(ch *Chat) {
	if c.opts.Win == nil {
		return
	}
	c.opts.Win.Update(func() { c.confirmClear(ch) })
}

// confirmClear is the question clearChatPrompt asks, and doing what it says.
func (c *Chatbox) confirmClear(ch *Chat) {
	detail := "只清缓存：网页缓存和服务用不到旧副本，登录状态保留。" +
		"\n连登录一起清：还会清掉 Cookie 和本地存储，需要重新登录。"
	if c.sessions[ch.ID] == nil {
		detail += "\n注意：这个聊天和别的聊天共用网站数据，清登录会把它们的也清掉。"
	}
	res, err := mygo.Dialog.Message(mygo.MessageOptions{
		Parent:       c.opts.Win,
		Type:         mygo.MessageWarning,
		Title:        "清空缓存",
		Message:      "清空「" + ch.Name + "」的缓存？",
		Detail:       detail,
		Buttons:      []string{"只清缓存", "连登录一起清", "取消"},
		CancelButton: 2,
	})
	if err != nil || res.Button == 2 || res.Button < 0 {
		return
	}
	c.clearChatData(ch, res.Button == 1)
}

// clearChatData clears a chat's web data, and loads its page afresh so that
// what is gone is really gone.
func (c *Chatbox) clearChatData(ch *Chat, withLogin bool) {
	types := mygo.SiteDataCaches | mygo.SiteDataServiceWorkers
	if withLogin {
		types = mygo.SiteDataAll
	}
	// A chat that shares the app's session clears that one.
	s := c.sessions[ch.ID]
	if s == nil {
		s = mygo.DefaultSession()
	}
	if err := s.ClearData(types); err != nil {
		c.toast("清不掉缓存：" + err.Error())
		return
	}
	c.reloadChat(ch)
	if withLogin {
		c.toast("已清空 " + ch.Name + " 的缓存和登录状态")
		return
	}
	c.toast("已清空 " + ch.Name + " 的缓存")
}

// pinAction is the menu item that keeps a chat in the dock: it pins one
// that is loose, and lets a pinned one go.
func (c *Chatbox) pinAction(ch *Chat) chatAction {
	if ch.Pinned {
		return chatAction{
			label: "取消固定",
			run:   func() { c.store.Unpin(ch.ID); c.saveStore() },
		}
	}
	return chatAction{
		label: "固定到 Dock 栏",
		run: func() {
			c.store.Pin(ch.ID)
			c.saveStore()
			c.activate(ch.ID)
		},
	}
}

// tabRect is where a tab sat in the frame it was built: the drop looks at
// these to tell which tab the pointer let go over.
type tabRect struct {
	ID string
	ui.Rect
}

// dropTab moves the dragged tab to the place the pointer was let go over,
// and ends the drag.
func (c *Chatbox) dropTab(ctx *ui.Context, tab ui.Element) {
	moved := c.dragTab
	c.dragTab = ""
	if moved == "" {
		return
	}
	// 指针在窗口里的横坐标，用元素自己的局部坐标换算出来。
	localX, _, _ := tab.PointerPosition()
	at := tab.Bounds().X + localX
	to := -1
	for i, r := range c.tabRects {
		if at >= r.X && at <= r.X+r.W {
			to = i
			break
		}
	}
	if to < 0 {
		return
	}
	if c.store.MoveOpenTo(moved, to) {
		c.saveStore()
		c.invalidate()
	}
}

// saveStore writes the store, saying what went wrong if it did.
func (c *Chatbox) saveStore() {
	if err := c.store.Save(); err != nil {
		c.toast("保存失败：" + err.Error())
	}
}

// chatMenu builds the menu of a chat in the window's own menus, as a
// context menu and a menu button do.
func (c *Chatbox) chatMenu(m *ui.Menu, ch *Chat) {
	if ch == nil {
		return
	}
	for _, act := range c.chatActions(ch) {
		if act.label == "" {
			m.Separator()
			continue
		}
		if m.Item(act.label).Disabled(act.disabled).Chosen() {
			act.run()
		}
	}
}

// chatMenuNative is the same menu as one of the system's, which pops up at
// the pointer.
func (c *Chatbox) chatMenuNative(ch *Chat) *mygo.Menu {
	var items []*mygo.MenuItem
	for _, act := range c.chatActions(ch) {
		if act.label == "" {
			items = append(items, mygo.Separator())
			continue
		}
		run := act.run
		items = append(items, &mygo.MenuItem{
			Label:    act.label,
			Disabled: act.disabled,
			Click:    func(*mygo.MenuItem, *mygo.Window) { run() },
		})
	}
	return mygo.NewMenu(items)
}

// navigate loads what was typed in the address bar into the chat's page: a
// URL, with or without its scheme, or words to search for.
func (c *Chatbox) navigate(ch *Chat, typed string) {
	v := c.viewOf(ch)
	if v == nil {
		return
	}
	text := strings.TrimSpace(typed)
	if text == "" {
		return
	}
	target := c.addressTarget(text)
	if err := v.Page().LoadURL(target); err != nil {
		c.toast("打不开这个地址：" + err.Error())
		return
	}
	c.pageURL[ch.ID] = target
	c.addrText, c.addrFocused = target, false
}

// addressTarget turns what was typed in the address bar into what the page
// loads: a URL, with a scheme added when it came without one, or a search
// for words that are no URL.
func (c *Chatbox) addressTarget(text string) string {
	if u, err := parseURL(text); err == nil {
		return u.String()
	}
	if !strings.Contains(text, ".") {
		return c.searchURL(text)
	}
	return text
}

// moreButton is the toolbar's ⋯: three dots with no frame of their own,
// which pop up the chat's menu at the pointer.
func (c *Chatbox) moreButton(ctx *ui.Context, ch *Chat) {
	t := ctx.Theme()
	b := ui.Row(ctx).Width(30).Height(26).Radius(t.Radius + 4).
		AlignItems(ui.Center).Justify(ui.Center)
	b.Label("更多")
	b.Tooltip("更多")
	if b.Hovered() {
		b.Background(t.Surface)
	}
	if b.Clicked() {
		// The menu opens between frames, as the system's menus do.
		if w := c.opts.Win; w != nil {
			w.Update(func() { c.chatMenuNative(ch).Popup(w) })
		}
	}
	b.Children(func() {
		ui.Icon(ctx, moreIcon).Size(17, 17).TextColor(t.Text)
	})
}

// openEditor opens the editor on a chat, or on a new one.
func (c *Chatbox) openEditor(id string, tab int) {
	c.editingID = id
	c.editorTab = tab
	d := &c.draft
	*d = draft{Zoom: "100%", ID: newID()}
	d.ProxyMode = proxyModeOf("")
	if ch := c.store.Find(id); ch != nil {
		d.ID = ch.ID
		d.Name, d.URL = ch.Name, ch.URL
		d.CSS, d.JS = ch.CSS, ch.JS
		d.UserAgent = ch.UserAgent
		d.Zoom = zoomLabel(ch.Zoom)
		d.Isolated, d.AllFrames = ch.Isolated, ch.AllFrames
		d.IconName, d.IconPic = ch.Icon, c.icons.get(ch.Icon)
		d.ProxyMode = proxyModeOf(ch.Proxy)
		if d.ProxyMode == proxyModes[2] {
			d.ProxyURL = ch.Proxy
		}
		d.Bypass = strings.Join(ch.ProxyBypass, "\n")
	}
	c.detectSeq++
	c.library = false
	c.editor = true
}

// saveDraft saves the chat the editor edits.
func (c *Chatbox) saveDraft() {
	d := &c.draft
	u, err := parseURL(d.URL)
	if err != nil {
		d.Error, c.editorTab = err.Error(), tabBasic
		return
	}
	proxy := proxySpecOf(d.ProxyMode, d.ProxyURL)
	if err := validateProxy(proxy); err != nil {
		d.Error, c.editorTab = err.Error(), tabProxy
		return
	}
	bypass := parseBypass(d.Bypass)
	d.Error = ""
	name := strings.TrimSpace(d.Name)
	if name == "" {
		name = hostOf(u.String())
	}
	if d.ID == "" {
		d.ID = newID()
	}
	ch := c.store.Find(c.editingID)
	if ch == nil {
		ch = &Chat{ID: d.ID}
		c.store.Add(ch)
		ch.Builtin = false
	}
	old := *ch
	ch.Name, ch.URL = name, u.String()
	ch.CSS, ch.JS = d.CSS, d.JS
	ch.UserAgent = strings.TrimSpace(d.UserAgent)
	ch.Zoom = zoomValue(d.Zoom)
	ch.Isolated, ch.AllFrames = d.Isolated, d.AllFrames
	ch.Proxy, ch.ProxyBypass = proxy, bypass
	ch.Icon = d.IconName
	if ch.Icon != old.Icon && old.Icon != "" {
		c.icons.drop(old.Icon)
	}

	c.store.SetActive(ch.ID)
	if err := c.store.Save(); err != nil {
		log.Printf("toolBox: 保存聊天失败：%v", err)
	}
	c.syncTitle()
	c.editor = false
	c.toast("已保存「" + ch.Name + "」")

	// What changes how the page loads makes a new web view; CSS and JS
	// reach the page open as it is.
	rebuild := old.URL != ch.URL || old.UserAgent != ch.UserAgent ||
		old.Isolated != ch.Isolated || old.AllFrames != ch.AllFrames ||
		old.Proxy != ch.Proxy || !slices.Equal(old.ProxyBypass, ch.ProxyBypass)
	switch {
	case rebuild:
		if v, ok := c.views[ch.ID]; ok {
			v.Destroy()
			delete(c.views, ch.ID)
		}
		c.activate(ch.ID)
	case c.viewOf(ch) != nil:
		if old.Zoom != ch.Zoom {
			if v := c.viewOf(ch); v != nil {
				v.Page().SetZoomFactor(zoomOf(ch))
			}
		}
		c.applyInject(ch, true)
		c.invalidate()
	default:
		c.activate(ch.ID)
	}
}

// applyInject applies a chat's CSS, and runs its JS, on its page as the
// page is now.
func (c *Chatbox) applyInject(ch *Chat, runJS bool) {
	v := c.viewOf(ch)
	if v == nil {
		return
	}
	script := applyScript(ch, runJS)
	go func() {
		if _, err := v.Page().Eval(script); err != nil {
			log.Printf("toolBox: 注入失败：%v", err)
		}
	}()
}

// autoIcon reads the icon a chat's page links, once, and keeps it in the
// dock while the chat has none.
func (c *Chatbox) autoIcon(ch *Chat, v *mygo.WebView) {
	if ch.Icon != "" {
		return
	}
	c.iconMu.Lock()
	if c.iconTried[ch.ID] {
		c.iconMu.Unlock()
		return
	}
	c.iconTried[ch.ID] = true
	c.iconMu.Unlock()

	pageURL := v.Page().URL()
	if pageURL == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		data := iconFromPage(ctx, v, pageURL)
		if len(data) == 0 {
			return
		}
		if c.opts.Win == nil {
			return
		}
		c.opts.Win.Update(func() {
			current := c.store.Find(ch.ID)
			if current == nil || current.Icon != "" {
				return
			}
			name, _, err := c.icons.put(current.ID, data)
			if err != nil {
				return
			}
			current.Icon = name
			if err := c.store.Save(); err != nil {
				log.Printf("toolBox: 保存聊天失败：%v", err)
			}
			c.invalidate()
		})
	}()
}

// iconFromPage returns the icon of a page the plugin has open: the first of
// its links the plugin can read, or the favicon at the root of the site.
func iconFromPage(ctx context.Context, v *mygo.WebView, pageURL string) []byte {
	var hrefs []string
	val, err := v.Page().Eval(`Array.from(document.querySelectorAll('link[rel~="icon"], link[rel="apple-touch-icon"], link[rel="mask-icon"]')).map(function (l) { return l.href })`)
	if err == nil {
		if list, ok := val.([]any); ok {
			for _, item := range list {
				if href, ok := item.(string); ok && href != "" {
					hrefs = append(hrefs, href)
				}
			}
		}
	}
	sort.SliceStable(hrefs, func(i, j int) bool { return iconRank(hrefs[i]) > iconRank(hrefs[j]) })
	if u, err := url.Parse(pageURL); err == nil && u.Host != "" {
		hrefs = append(hrefs, u.Scheme+"://"+u.Host+"/favicon.ico")
	}
	for _, href := range hrefs {
		if data, _, err := fetchImage(ctx, href, pageURL); err == nil {
			return data
		}
	}
	return nil
}

// iconRank orders the links of a page: a vector icon first, then a bitmap,
// the favicon of a site last.
func iconRank(href string) int {
	switch {
	case strings.Contains(href, ".svg"):
		return 3
	case strings.Contains(href, ".png"), strings.Contains(href, ".webp"):
		return 2
	default:
		return 1
	}
}

// detectDraft recognizes the name and icon of the URL the editor holds.
func (c *Chatbox) detectDraft() {
	d := &c.draft
	if d.Detecting {
		return
	}
	if strings.TrimSpace(d.URL) == "" || d.URL == "https://" {
		d.Error = "先填写网址"
		return
	}
	c.detectSeq++
	seq := c.detectSeq
	d.Detecting, d.Error, d.Message = true, "", ""
	c.invalidate()
	raw := d.URL
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		meta, err := detectMeta(ctx, raw)
		if c.opts.Win == nil {
			return
		}
		c.opts.Win.Update(func() {
			if seq != c.detectSeq || !c.editor {
				return
			}
			d.Detecting = false
			if err != nil {
				d.Error = "识别失败：" + err.Error()
				return
			}
			if d.ID == "" {
				d.ID = newID()
			}
			if strings.TrimSpace(d.Name) == "" && meta.Title != "" {
				d.Name = meta.Title
			}
			msg := "已识别"
			if meta.Title != "" {
				msg += "：" + meta.Title
			}
			if len(meta.IconData) > 0 {
				if name, pic, err := c.icons.put(d.ID, meta.IconData); err == nil {
					d.IconName, d.IconPic = name, pic
					msg += "，图标已更新"
				} else {
					msg += "，图标读取失败"
				}
			} else {
				msg += "，没找到图标"
			}
			d.Message = msg
		})
	}()
}

// uploadIcon sets the chat's icon from a file the user chooses. The file
// dialog opens between frames, as deleteChat's does.
func (c *Chatbox) uploadIcon() {
	if c.opts.Win == nil {
		return
	}
	c.opts.Win.Update(c.pickIcon)
}

// pickIcon shows the file dialog and keeps the icon chosen.
func (c *Chatbox) pickIcon() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:            c.opts.Win,
		Title:             "选择图标",
		ButtonLabel:       "使用",
		Filters:           []mygo.FileFilter{{Name: "图片", Extensions: []string{"png", "jpg", "jpeg", "gif", "webp", "svg", "ico"}}},
		CreateDirectories: true,
	})
	if err != nil {
		c.toast("打开文件失败：" + err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	data, err := os.ReadFile(paths[0])
	if err != nil {
		c.toast("读取图片失败：" + err.Error())
		return
	}
	if c.opts.Win == nil {
		return
	}
	c.opts.Win.Update(func() {
		d := &c.draft
		if d.ID == "" {
			d.ID = newID()
		}
		name, pic, err := c.icons.put(d.ID, data)
		if err != nil {
			d.Error = "这个图片不能用：" + err.Error()
			return
		}
		if d.IconName != "" {
			c.icons.drop(d.IconName)
		}
		d.IconName, d.IconPic = name, pic
		d.Message, d.Error = "图标已更新", ""
	})
}

// clearIcon removes the chat's icon.
func (c *Chatbox) clearIcon() {
	d := &c.draft
	if d.IconName != "" {
		c.icons.drop(d.IconName)
	}
	d.IconName, d.IconPic = "", nil
}

// syncTitle names the chat open in the window's title bar.
func (c *Chatbox) syncTitle() {
	if c.opts.Win == nil {
		return
	}
	title := "toolBox"
	if ch := c.store.Find(c.store.Active); ch != nil {
		title = ch.Name + " — toolBox"
	}
	c.opts.Win.SetTitle(title)
}

// zoomOf returns the scale of a chat's pages, 1 when it has none.
func zoomOf(ch *Chat) float64 {
	if ch == nil || ch.Zoom <= 0 {
		return 1
	}
	return ch.Zoom
}

// zoomValue reads a zoom label, as "125%".
func zoomValue(label string) float64 {
	var n float64
	if _, err := fmt.Sscanf(strings.TrimSuffix(label, "%"), "%g", &n); err != nil || n <= 0 {
		return 1
	}
	return n / 100
}

// zoomLabel names a zoom scale, as "125%".
func zoomLabel(zoom float64) string {
	if zoom <= 0 {
		zoom = 1
	}
	return strconv.FormatFloat(zoom*100, 'f', -1, 64) + "%"
}
