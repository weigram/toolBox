package plugin

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// RenderPage 把一个 Page 渲染成 ui 元素。它保证所有数据驱动页（尤其是 JS 插件
// 返回的 Page）视觉一致：头部 + 每一节的卡片流 / 列表 / 外链。
//
// 用法：插件（内置或 JS）在 View 里把 Page 交给它，再从 Host 里取导航回调。
// 若 p.Custom 非 nil（内置插件的自绘钩子），直接返回它，Sections 被忽略。
func RenderPage(c *ui.Context, h *Host, p *Page) ui.Element {
	if p == nil {
		return renderEmpty(c, h, "页面为空")
	}
	if p.Custom.Valid() {
		return p.Custom
	}
	t := c.Theme()
	// navigate 统一处理"点击后去哪"：有 Page 就交给 Host 导航，没有就什么也不做。
	navigate := func(page string) func() {
		if page == "" || h == nil || h.Navigate == nil {
			return nil
		}
		return func() { h.Navigate(page, nil) }
	}

	root := ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Gap(18).Padding(20, 24).AlignItems(ui.Stretch).Children(func() {
			renderHeader(c, p)
			for _, sec := range p.Sections {
				renderSection(c, sec, navigate)
			}
		})
	})
	_ = t
	return root
}

// renderHeader 画页头：可选圆形大图、大标题、副标题与描述。
func renderHeader(c *ui.Context, p *Page) {
	t := c.Theme()
	if p.Title == "" && p.Subtitle == "" && p.Description == "" && p.ImageURL == "" {
		return
	}
	ui.Column(c).Gap(6).Children(func() {
		if p.ImageURL != "" {
			// 骨架阶段不下载网络图片：有图就先画一个名字首字母的占位圆片。
			// 后续版本会把 ImageURL 解码成 *ui.Bitmap 再交给 ui.Image 显示。
			renderAvatar(c, "", p.Title, 72)
		}
		if p.Title != "" {
			ui.Text(c, p.Title).FontSize(24).Bold()
		}
		if p.Subtitle != "" {
			ui.Text(c, p.Subtitle).FontSize(14).TextColor(t.TextMuted)
		}
		if p.Description != "" {
			ui.Text(c, p.Description).FontSize(13).TextColor(t.TextMuted)
		}
	})
}

// renderSection 画一节：标题 + 卡片流 + 列表 + 外链；都没有则显示空态文案。
func renderSection(c *ui.Context, sec Section, navigate func(string) func()) {
	t := c.Theme()
	if sec.Title == "" && len(sec.Cards) == 0 && len(sec.List) == 0 &&
		len(sec.Links) == 0 && sec.Empty == "" {
		return
	}
	ui.Column(c).Gap(10).AlignItems(ui.Stretch).Children(func() {
		if sec.Title != "" {
			ui.Text(c, sec.Title).FontSize(16).Bold()
		}
		if len(sec.Cards) > 0 {
			renderCards(c, sec.Cards, navigate)
		}
		if len(sec.List) > 0 {
			ui.Column(c).Gap(2).Children(func() {
				for _, item := range sec.List {
					renderListItem(c, item, navigate)
				}
			})
		}
		if len(sec.Links) > 0 {
			ui.Column(c).Gap(2).Children(func() {
				for _, link := range sec.Links {
					renderLink(c, link, navigate)
				}
			})
		}
		if len(sec.Cards) == 0 && len(sec.List) == 0 && len(sec.Links) == 0 && sec.Empty != "" {
			ui.Text(c, sec.Empty).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// renderCards 把卡片排成流式的一行行：用外层 Column + 内层 Row 横向排列，
// 超过容器的部分交给横向滚动；无图时用名字首字母的彩色圆片当头像。
func renderCards(c *ui.Context, cards []Card, navigate func(string) func()) {
	ui.ScrollHorizontal(c).Children(func() {
		ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
			for _, card := range cards {
				renderCard(c, card, navigate)
			}
		})
	})
}

// renderCard 画一张卡：圆角面板、头像/图片、标题与副标题，整卡可点。
func renderCard(c *ui.Context, card Card, navigate func(string) func()) {
	t := c.Theme()
	box := ui.Column(c).Width(160).Padding(12).Gap(8).Radius(t.Radius + 6).
		Background(t.Surface)
	if card.Page != "" {
		box.Cursor(ui.CursorPointer)
		if box.Hovered() {
			box.Background(t.SurfaceHover)
		}
		if click := navigate(card.Page); click != nil && box.Clicked() {
			click()
		}
	}
	box.Children(func() {
		renderAvatar(c, card.ImageURL, card.Title, 48)
		if card.Title != "" {
			ui.Text(c, card.Title).FontSize(13).Bold()
		}
		if card.Subtitle != "" {
			ui.Text(c, card.Subtitle).FontSize(11).TextColor(t.TextMuted)
		}
	})
}

// renderListItem 画列表的一行：标题 + 副标题，可点。
func renderListItem(c *ui.Context, item ListItem, navigate func(string) func()) {
	t := c.Theme()
	row := ui.Row(c).Padding(8, 10).Gap(10).Radius(t.Radius + 2).AlignItems(ui.Center)
	if item.Page != "" {
		row.Cursor(ui.CursorPointer)
		if row.Hovered() {
			row.Background(t.SurfaceHover)
		}
		if click := navigate(item.Page); click != nil && row.Clicked() {
			click()
		}
	}
	row.Children(func() {
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			if item.Title != "" {
				ui.Text(c, item.Title).FontSize(13)
			}
			if item.Subtitle != "" {
				ui.Text(c, item.Subtitle).FontSize(11).TextColor(t.TextMuted)
			}
		})
	})
}

// renderLink 画外链的一行：左侧小图标，右侧标题与副标题。
func renderLink(c *ui.Context, link Link, navigate func(string) func()) {
	t := c.Theme()
	row := ui.Row(c).Padding(8, 10).Gap(10).Radius(t.Radius + 2).AlignItems(ui.Center)
	if link.Page != "" {
		row.Cursor(ui.CursorPointer)
		if row.Hovered() {
			row.Background(t.SurfaceHover)
		}
		if click := navigate(link.Page); click != nil && row.Clicked() {
			click()
		}
	}
	row.Children(func() {
		renderAvatar(c, link.ImageURL, link.Title, 28)
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			if link.Title != "" {
				ui.Text(c, link.Title).FontSize(13)
			}
			if link.Subtitle != "" {
				ui.Text(c, link.Subtitle).FontSize(11).TextColor(t.TextMuted)
			}
		})
	})
}

// renderAvatar 画一个头像：有图用图，否则用名字首字母的彩色圆片。
func renderAvatar(c *ui.Context, imageURL, name string, size float32) {
	// 骨架阶段没有预先解码的 *ui.Bitmap，网络图片一律退回首字母圆片。
	// 若要显示真图，调用方应先 ui.DecodeImage 再把 *Bitmap 交给 ui.Image。
	_ = imageURL
	ui.Row(c).Size(size, size).Radius(size / 2).
		Justify(ui.Center).AlignItems(ui.Center).
		Background(initialColor(name)).Children(func() {
		ui.Text(c, initialOf(name)).FontSize(size * 0.42).Bold().
			TextColor(ui.RGBA(255, 255, 255, 1))
	})
}

// renderEmpty 画一个简单的空态：标题 + 一行说明，居中显示。
func renderEmpty(c *ui.Context, h *Host, msg string) ui.Element {
	t := c.Theme()
	title := "没有内容"
	if h != nil && h.T != nil {
		if v := h.T("plugin.empty"); v != "" && v != "plugin.empty" {
			title = v
		}
	}
	return ui.Column(c).Grow(1).Center().Gap(8).Children(func() {
		ui.Text(c, title).FontSize(16).Bold()
		if msg != "" {
			ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted)
		}
	})
}

// initialOf 取名字的第一个非空字符并大写，没有则返回 "?"。
func initialOf(name string) string {
	for _, r := range strings.TrimSpace(name) {
		return strings.ToUpper(string(r))
	}
	return "?"
}

// avatarColors 是没有图片的头像从名字散列出来的配色。
var avatarColors = []ui.Color{
	ui.RGBA(0x5b, 0x8d, 0xef, 1),
	ui.RGBA(0x8a, 0x63, 0xe8, 1),
	ui.RGBA(0xd9, 0x6b, 0x9a, 1),
	ui.RGBA(0xe0, 0x8a, 0x3e, 1),
	ui.RGBA(0x2f, 0xa8, 0x7a, 1),
	ui.RGBA(0x35, 0x9c, 0xc4, 1),
	ui.RGBA(0x8d, 0x6e, 0x4f, 1),
	ui.RGBA(0x6b, 0x7a, 0x95, 1),
}

// initialColor 按名字的 FNV 散列挑一种头像颜色，同一个名字总得到同一种颜色。
func initialColor(name string) ui.Color {
	var h uint32 = 2166136261
	for _, r := range name {
		h ^= uint32(r)
		h *= 16777619
	}
	return avatarColors[h%uint32(len(avatarColors))]
}
