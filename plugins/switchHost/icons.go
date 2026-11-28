package switchHost

import "github.com/egoist/mygo/ui"

// newFolderIcon is the "+ folder" glyph used by the sidebar's "new folder"
// icon button. It is drawn in the surrounding text color (currentColor).
var newFolderIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 1024 1024" xmlns="http://www.w3.org/2000/svg">
  <path fill="currentColor" d="M703.8 547.8h-167v-167c0-13.8-11.2-25-25-25s-25 11.2-25 25v167h-167c-13.8 0-25 11.2-25 25s11.2 25 25 25h167v167c0 13.8 11.2 25 25 25s25-11.2 25-25v-167h167c13.8 0 25-11.2 25-25s-11.2-25-25-25z"/>
  <path fill="currentColor" d="M833.3 234.1H530.8l-29.6-58.5c-10.4-20.6-26.4-37.9-46.1-50.1-19.7-12.1-42.3-18.5-65.5-18.5H188.7c-68.9 0-125 56.1-125 125v513.5c0 96.5 78.5 175 175 175h544.7c96.5 0 175-78.5 175-175V359.1c-0.1-68.9-56.1-125-125.1-125z m75 511.5c0 68.9-56.1 125-125 125H238.7c-68.9 0-125-56.1-125-125V232c0-41.4 33.6-75 75-75h200.9c28.4 0 54.1 15.8 66.9 41.1l36.6 72.2c4.3 8.4 12.9 13.7 22.3 13.7h317.9c41.4 0 75 33.6 75 75v386.6z"/>
</svg>`))

// newEntryIcon is the "+ document" glyph used by the sidebar's "new entry"
// icon button, drawn in the surrounding text color.
var newEntryIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 1024 1024" xmlns="http://www.w3.org/2000/svg">
  <path fill="currentColor" d="M116 170.036A107.964 107.964 0 0 1 224 62h468a36 36 0 0 1 25.452 10.548l180 180A36 36 0 0 1 908 278v576.18c0 59.544-48.438 107.82-108 107.82H224a108 108 0 0 1-108-108.036V170.036z m720 122.868L677.096 134H223.982C204.074 134 188 150.092 188 170.036v683.928A36 36 0 0 0 224 890h576c19.836 0 36-16.092 36-35.82V292.904zM332 512a36 36 0 0 1 35.82-36h288.36c19.782 0 35.82 15.984 35.82 36a36 36 0 0 1-35.82 36H367.82A35.82 35.82 0 0 1 332 512z m180-180a36 36 0 0 1 36 35.82v288.36c0 19.782-15.984 35.82-36 35.82a36 36 0 0 1-36-35.82V367.82c0-19.782 15.984-35.82 36-35.82z"/>
</svg>`))

// iconButton draws a compact square icon button: the icon in the surrounding
// text color, a hover wash, a tooltip and an accessibility label.
func (a *App) iconButton(c *ui.Context, t *ui.Theme, icon *ui.SVG, label, tip string, onClick func()) {
	btn := ui.ButtonBase(c).Size(28, 28).Radius(6).AlignItems(ui.Center).Justify(ui.Center)
	btn.Label(label).Tooltip(tip)
	if btn.Hovered() {
		btn.Background(t.SurfaceHover)
	}
	if btn.Clicked() {
		onClick()
	}
	btn.Children(func() {
		ui.Icon(c, icon).Size(16, 16).TextColor(t.Text)
	})
}

// fileIcon is a small "document" glyph for the entry-content path row.
var fileIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
  <path fill="none" stroke="currentColor" stroke-width="1.5" d="M6 2.5h8l4 4v15H6z"/>
  <path fill="none" stroke="currentColor" stroke-width="1.5" d="M14 2.5v4h4"/>
  <path stroke="currentColor" stroke-width="1.4" stroke-linecap="round" d="M9 12h6M9 15h6M9 18h4"/>
</svg>`))

// infoIcon is a circled "i" used beside a status line whose longer
// explanation lives in a tooltip.
var infoIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
  <circle cx="12" cy="12" r="9" fill="none" stroke="currentColor" stroke-width="1.6"/>
  <circle cx="12" cy="7.6" r="1.15" fill="currentColor"/>
  <path stroke="currentColor" stroke-width="1.7" stroke-linecap="round" d="M12 11v6"/>
</svg>`))

// settingsIcon is the gear that opens Preferences from the toolbar.
var settingsIcon = ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24">
  <path fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"
        d="M 12.00 4.40 L 13.66 4.58 L 14.79 2.40 L 16.82 3.24 L 16.07 5.58 L 17.37 6.63 L 18.42 7.93 L 20.76 7.18 L 21.60 9.21 L 19.42 10.34 L 19.60 12.00 L 19.42 13.66 L 21.60 14.79 L 20.76 16.82 L 18.42 16.07 L 17.37 17.37 L 16.07 18.42 L 16.82 20.76 L 14.79 21.60 L 13.66 19.42 L 12.00 19.60 L 10.34 19.42 L 9.21 21.60 L 7.18 20.76 L 7.93 18.42 L 6.63 17.37 L 5.58 16.07 L 3.24 16.82 L 2.40 14.79 L 4.58 13.66 L 4.40 12.00 L 4.58 10.34 L 2.40 9.21 L 3.24 7.18 L 5.58 7.93 L 6.63 6.63 L 7.93 5.58 L 7.18 3.24 L 9.21 2.40 L 10.34 4.58 Z"/>
  <circle cx="12" cy="12" r="3.1" fill="none" stroke="currentColor" stroke-width="1.5"/>
</svg>`))
