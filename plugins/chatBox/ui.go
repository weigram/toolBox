package chatbox

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// dock builds the chats open, in a column at the left of the plugin's
// content area.
func (c *Chatbox) dock(ctx *ui.Context) {
	t := ctx.Theme()
	dock := ui.Column(ctx).Width(dockWidth).FillHeight().Padding(0, 4).Gap(4).
		AlignItems(ui.Center).Background(dockSurface(t))
	// A hairline on the right edge marks where the dock ends and the page
	// begins; the rail's own edge is the left one.
	dock.Border(0, t.Border)
	dock.Children(func() {
		ui.Scroll(ctx).Grow(1).Children(func() {
			ui.Column(ctx).Gap(4).AlignItems(ui.Center).Children(func() {
				// 固定的聊天在上面，一直显示；其余的是当前打开的，
				// 和固定的一组之间有一条细线分开。
				pinned, rest := c.store.DockChats()
				for _, ch := range pinned {
					c.dockItem(ctx, ch)
				}
				if len(pinned) > 0 && len(rest) > 0 {
					ui.Row(ctx).Width(dockRing-8).Height(1).Margin(0, 2).
						Background(t.Border)
				}
				for _, ch := range rest {
					c.dockItem(ctx, ch)
				}
				// New chats come from the + in the plugin's own bottom row.
				c.newChatButton(ctx, t)
			})
		})
	})
}

// newChatButton opens the chat library to add a chat; it sits at the dock's
// foot where the platform's gear used to be.
func (c *Chatbox) newChatButton(ctx *ui.Context, t *ui.Theme) {
	b := ui.Row(ctx).Size(railItem, railItem).Radius(12).
		AlignItems(ui.Center).Justify(ui.Center)
	b.Label("新增聊天")
	b.Tooltip("新增聊天")
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	if b.Clicked() {
		c.library = true
	}
	b.Children(func() {
		ui.Icon(ctx, plusIcon).Size(18, 18).TextColor(t.TextMuted)
	})
}

// railItem is the size of the dock's square buttons.
const railItem = float32(40)

// dockItem builds one chat of the dock. The row it takes up is roomy and
// stays unpainted, so that a click anywhere on it works: what a chat is
// the one shown is told by the ring around its icon, not by a block of
// color across the row, as Cherry Studio draws it.
func (c *Chatbox) dockItem(ctx *ui.Context, ch *Chat) {
	t := ctx.Theme()
	active := ch.ID == c.store.Active
	row := ui.Row(ctx).Key("dock:" + ch.ID).Width(40).Height(dockItemHeight).
		AlignItems(ui.Center).Justify(ui.Center)
	if row.Clicked() {
		c.activate(ch.ID)
	}
	// 固定的聊天可以上下拖着换位置：拖的时候跟手，松手后按拖了几格插回去。
	// 没固定的那些顺序就是打开顺序，不给拖。
	// Dragged 报的是“这一帧挪了多少”，所以要自己累加。
	if ch.Pinned {
		_, dy, dragging := row.Dragged()
		_, _, ended := row.DragEnded()
		switch {
		case dragging:
			if c.dragChat != ch.ID {
				c.dragChat, c.dragDY = ch.ID, 0
			}
			c.dragDY += dy
			row.Translate(0, c.dragDY)
			row.Cursor(ui.CursorGrabbing)
		case ended && c.dragChat == ch.ID:
			steps := int(c.dragDY/(dockItemHeight+dockGap) + sign(c.dragDY)*0.5)
			c.dragChat, c.dragDY = "", 0
			if c.store.MovePinned(ch.ID, steps) {
				c.saveStore()
				c.invalidate()
			}
		case !row.Pressed() && c.dragChat == ch.ID:
			// 松手发生在别处，没算成一次拖拽：把累积清掉。
			c.dragChat, c.dragDY = "", 0
			row.Cursor(ui.CursorGrab)
		default:
			row.Cursor(ui.CursorGrab)
		}
	}
	row.Label("打开 " + ch.Name)
	row.Tooltip(ch.Name)
	row.ContextMenu(func(m *ui.Menu) { c.chatMenu(m, ch) })
	row.Children(func() {
		// 每个图标都坐一个同样大小的白圆片；选中的那个是纯白并带一点投影，
		// 其余是半透明的白，指针停上去时更白一些。选中不放大，大小始终一致。
		ring := ui.Row(ctx).Size(dockRing, dockRing).Radius(dockRing / 2).
			AlignItems(ui.Center).Justify(ui.Center)
		ring.Background(iconChip(t, active, row.Hovered()))
		if active {
			ring.Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.12))
		}
		ring.Children(func() {
			c.avatar(ctx, ch, dockIcon)
		})
	})
}

// The dock's sizes: the ring around the icon of the chat shown is bigger,
// its icon with it, and that is what tells the chat is the one showing.
// One size for every chat's circle, the chosen one's included: it is the
// white of it that says which chat shows, not its size. The sizes leave the
// circle 4 DIPs in from the dock's edges, which is what the column's
// padding gives it: a circle wider than that is cut.
const (
	dockWidth = float32(48)
	dockRing  = float32(32)
	dockIcon  = float32(22)
	// dockItemHeight and dockGap make the pitch a drag is measured in.
	dockItemHeight = float32(40)
	dockGap        = float32(4)
)

// titleBar builds the plugin's top row: the chats open as a browser's
// tabs, in the room the hidden title bar leaves. The traffic lights show
// over its left edge, which the tabs keep clear of, and the row itself
// drags the window where no tab takes the pointer.
// TabBar draws the chat tab strip: the chats open, as a browser's tabs. It
// is the plugin's own tab bar (plugin.TabbedPlugin), shown only while chatBox
// is the active plugin, so other plugins never see these tabs.
func (c *Chatbox) TabBar(ctx *ui.Context) { c.titleBar(ctx) }

// TitleBar is TabBar under its old name, kept for the tests that draw it.
func (c *Chatbox) TitleBar(ctx *ui.Context) { c.TabBar(ctx) }

func (c *Chatbox) titleBar(ctx *ui.Context) {
	t := ctx.Theme()
	bar := ctx.TitleBar()
	// As tall as the band the window controls take, so that they sit in
	// the middle of the row, and never shorter than a tab.
	height := bar.Height
	if height < 30 {
		height = 30
	}
	// 窗口自己的按钮占哪一侧，置顶就放另一侧：macOS 的交通灯在左，
	// Windows 的最小化 / 最大化 / 关闭在右。两侧都留出它们占的宽度。
	pin := func() {
		circleIconButton(ctx, "窗口固定在最前（置顶）", pinIcon, c.store.AlwaysOnTop,
			22, 12, func() {
				c.store.AlwaysOnTop = !c.store.AlwaysOnTop
				c.applyAlwaysOnTop()
			})
	}
	tabs := func() {
		ui.ScrollHorizontal(ctx).Grow(1).Children(func() {
			ui.Row(ctx).Gap(3).AlignItems(ui.Center).Children(func() {
				c.nextRects = c.nextRects[:0]
				for _, ch := range c.store.OpenChats() {
					c.tabItem(ctx, ch)
				}
				c.tabRects = append(c.tabRects[:0], c.nextRects...)
				plus := ui.Row(ctx).Size(26, 26).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
				plus.Label("新增聊天")
				plus.Tooltip("新增聊天")
				if plus.Hovered() {
					plus.Background(t.SurfaceHover)
				}
				if plus.Clicked() {
					c.library = true
				}
				plus.Children(func() {
					ui.Icon(ctx, plusIcon).Size(15, 15).TextColor(t.TextMuted)
				})
			})
		})
	}
	// 整条底是浅灰（与 Dock 同色），选中的标签是它上面的一块白，像
	// Cherry Studio 那样：白块从灰底上浮起来，而不是反过来。
	// The same grey as the plugin rail, so the window's top and the rail read
	// as one strip; a hairline marks where it ends.
	row := ui.Row(ctx).Height(height).
		Padding(0, bar.Right+6, 0, bar.Left+6).
		Gap(6).AlignItems(ui.Center).
		Background(t.Surface).Border(0, t.Border)
	row.DragWindow()
	row.Children(func() {
		if pinLeads(bar) {
			pin()
		}
		tabs()
		if !pinLeads(bar) {
			pin()
		}
	})
}

// applyAlwaysOnTop keeps the window above the other applications', and
// remembers the choice.
func (c *Chatbox) applyAlwaysOnTop() {
	if c.opts.Win != nil {
		c.opts.Win.SetAlwaysOnTop(c.store.AlwaysOnTop)
	}
	if err := c.store.Save(); err != nil {
		log.Printf("toolBox: 保存设置失败：%v", err)
	}
	if c.store.AlwaysOnTop {
		c.toast("窗口已固定在最前")
	} else {
		c.toast("窗口不再固定在最前")
	}
}

// pinLeads reports whether the always-on-top button belongs at the start of
// the title bar: the window's own buttons take the right side on Windows, and
// the left side on macOS, and the pin goes where they are not.
func pinLeads(bar ui.TitleBar) bool {
	return bar.Right > bar.Left
}

// tabItem builds one tab: the chat's icon and name, which a click shows,
// and the close button beside them.
func (c *Chatbox) tabItem(ctx *ui.Context, ch *Chat) {
	t := ctx.Theme()
	active := ch.ID == c.store.Active
	tab := ui.Row(ctx).Key("tab:"+ch.ID).Height(26).Radius(7).Padding(3, 7).Gap(6).
		AlignItems(ui.Center)
	switch {
	case active:
		tab.Background(chip(t))
		tab.Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.10))
	case tab.Hovered():
		tab.Background(hoverWash(t))
	}
	tab.Tooltip(ch.Name + "\n" + describeProxyFully(ch.Proxy))
	tab.ContextMenu(func(m *ui.Menu) { c.chatMenu(m, ch) })
	if tab.Clicked() {
		c.activate(ch.ID)
	}
	if r := tab.Bounds(); r.W > 0 {
		c.nextRects = append(c.nextRects, tabRect{ID: ch.ID, Rect: r})
	}
	// 标签可以左右拖着排序：拖的时候跟手，松手落到指针下面那个位置。
	// 位移取自指针在标签里的位置（Dragged 报的是一帧的位移，横着会被
	// 滚动容器吃掉，一直是 0），所以记下按下时的位置做参照。
	// Dragged 的一帧位移在横向会被滚动容器吃掉（一直是 0），但它还有一个
	// 必要作用：把标签标成可拖，否则按下后指针会被“转交”给下面的元素，
	// 松手就不算这次拖拽了。真正的位移改用 PointerPosition 算。
	_, _, dragging := tab.Dragged()
	_, _, ended := tab.DragEnded()
	switch {
	case ended && c.dragTab == ch.ID:
		c.dropTab(ctx, tab)
	case dragging:
		// 不挪动标签本身：位置一动，落点的坐标就跟着漂。拖动时把它压暗，
		// 松手再落到指针下面那一格。
		x, _, _ := tab.PointerPosition()
		if c.dragTab != ch.ID {
			c.dragTab, c.dragTabFrom = ch.ID, x
		}
		if x-c.dragTabFrom != 0 {
			tab.Opacity(0.55)
			tab.Cursor(ui.CursorGrabbing)
		}
	case c.dragTab == ch.ID:
		c.dragTab = ""
	}
	tab.Children(func() {
		c.avatar(ctx, ch, 16)
		name := ui.Text(ctx, shorten(ch.Name, 16)).FontSize(12)
		if active {
			name.Bold()
		}
		close := ui.Row(ctx).Size(17, 17).Radius(4).AlignItems(ui.Center).Justify(ui.Center)
		close.Label("关闭 " + ch.Name)
		close.Tooltip("关闭 " + ch.Name)
		if close.Hovered() {
			close.Background(t.SurfacePressed)
		}
		if close.Clicked() {
			c.closeChat(ch.ID)
		}
		close.Children(func() {
			ui.Icon(ctx, closeIcon).Size(11, 11).TextColor(t.TextMuted)
		})
	})
}

// toolbar builds the row of a page's own controls: going back and forward
// in it, reloading it, its address, and the chat's buttons.
func (c *Chatbox) toolbar(ctx *ui.Context) {
	t := ctx.Theme()
	ch := c.store.Find(c.store.Active)
	ui.Row(ctx).Height(40).Padding(4, 10).Gap(4).AlignItems(ui.Center).
		Background(t.Background).Border(0, t.Border).Children(func() {
		if ch != nil {
			var page *mygo.Page
			if v := c.viewOf(ch); v != nil {
				page = v.Page()
			}
			pageButton(ctx, "后退", backIcon, page != nil && page.CanGoBack(), func() {
				page.GoBack()
			})
			pageButton(ctx, "前进", forwardIcon, page != nil && page.CanGoForward(), func() {
				page.GoForward()
			})
			pageButton(ctx, "重新载入", reloadIcon, page != nil, func() {
				page.Reload()
			})
		}
		// The address bar, as a browser's: the page's own address, which a
		// click copies. The name of the chat is on its tab above.
		address := "toolBox"
		if ch != nil {
			address = ch.URL
			if at := c.pageURL[ch.ID]; at != "" {
				address = at
			}
		}
		// 地址栏只显示当前地址；点进去就能改，回车前往（和浏览器一样）。
		// 编辑中不跟着页面跳转改内容，免得打字打到一半被覆盖。
		if !c.addrFocused {
			c.addrText = address
		}
		// 地址栏只有一圈框线，没有底色：文字直接落在工具栏的白上，
		// 和 Cherry Studio 的一样。指针停上去才浮一层极浅的灰。
		field := ui.TextInputBase(ctx, &c.addrText).Grow(1).MinWidth(0).Height(28).
			Radius(t.Radius+2).Border(1, t.Border).Padding(2, 10)
		field.Label("地址")
		field.Tooltip("输入网址后回车前往")
		switch {
		case field.Focused():
			field.Background(t.Background)
			field.Border(2, t.Accent)
		case field.Hovered():
			field.Background(t.Surface)
		default:
			field.Background(t.Background)
		}
		if field.Submitted() && ch != nil {
			c.navigate(ch, c.addrText)
		}
		c.addrFocused = field.Focused()
		if ch != nil && ch.Proxy != "" {
			// 走代理或直连的聊天挂一个图标，具体是什么写在 tooltip 里：
			// 工具栏上不再用文字占地方。
			mark := ui.Row(ctx).Size(24, 24).Radius(t.Radius + 2).
				AlignItems(ui.Center).Justify(ui.Center)
			mark.Label(describeProxyFully(ch.Proxy))
			mark.Tooltip(describeProxyFully(ch.Proxy) + "（点击修改）")
			if mark.Hovered() {
				mark.Background(t.Surface)
			}
			if mark.Clicked() {
				c.openEditor(ch.ID, tabProxy)
			}
			mark.Children(func() {
				ui.Icon(ctx, proxyIcon).Size(16, 16).TextColor(t.TextMuted)
			})
		}
		if ch != nil {
			// 注入 CSS / JS 在编辑器的「CSS」「JS」页签里，菜单里不再单列一项。
			c.moreButton(ctx, ch)
		} else {
			if ui.Button(ctx, "新增聊天").Clicked() {
				c.library = true
			}
		}
	})
}

// content builds the page of the chat open, or what shows in its place.
func (c *Chatbox) content(ctx *ui.Context) {
	t := ctx.Theme()
	ch := c.store.Find(c.store.Active)
	if ch == nil {
		ui.Column(ctx).Grow(1).Center().Gap(14).Children(func() {
			ui.Text(ctx, "toolBox").FontSize(28).Bold()
			ui.Text(ctx, "把常用的网页版 AI 聊天聚合在一个窗口里").TextColor(t.TextMuted)
			if ui.PrimaryButton(ctx, "选择一个聊天").Clicked() {
				c.library = true
			}
		})
		return
	}
	v := c.viewOf(ch)
	if v == nil {
		ui.Column(ctx).Grow(1).Center().Gap(10).Children(func() {
			ui.Spinner(ctx)
			ui.Text(ctx, "正在打开…").TextColor(t.TextMuted)
		})
		return
	}
	ui.WebView(ctx, v).Grow(1)
}

// viewOf returns the chat's web view, nil before the plugin opens it.
func (c *Chatbox) viewOf(ch *Chat) *mygo.WebView {
	if ch == nil {
		return nil
	}
	if v, ok := c.views[ch.ID]; ok && !v.IsDestroyed() {
		return v
	}
	return nil
}

// sign is 1 for a positive number, -1 for a negative one, 0 for zero: the
// half of a step a drag rounds by.
func sign(v float32) float32 {
	switch {
	case v > 0:
		return 1
	case v < 0:
		return -1
	}
	return 0
}
