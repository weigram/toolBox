package terminal

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	"toolbox/vt"
)

// stringList is a list of names in the state file. It reads the comma-separated
// string older files wrote for the font fallbacks, and writes an array.
type stringList []string

func (l *stringList) UnmarshalJSON(b []byte) error {
	var arr []string
	if err := json.Unmarshal(b, &arr); err == nil {
		*l = arr
		return nil
	}
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		var out []string
		for _, name := range strings.Split(one, ",") {
			if name = strings.TrimSpace(name); name != "" {
				out = append(out, name)
			}
		}
		*l = out
		return nil
	}
	return fmt.Errorf("terminal: 字体回退不是字符串或数组")
}

// settings is the plugin's own configuration: the settings Motty offers for a
// local terminal, in one JSON object kept with the tabs in state.json. Every
// field has a zero value that means "the default", so a state file written by
// an older version keeps working after a field is added.
type settings struct {
	// 外观
	Theme           string     `json:"theme"`           // 终端外观："" = 跟随系统；light | dark
	FontFamily      string     `json:"fontFamily"`      // "" = the platform's monospace
	FontFallbacks   stringList `json:"fontFallbacks"`   // 从已安装字体里挑的回退，补主字体缺的字形
	FontSize        float64    `json:"fontSize"`        // 9..28, default 13
	LineHeight      string     `json:"lineHeight"`      // compact | normal | roomy
	CursorShape     string     `json:"cursorShape"`     // block | bar | underline
	CursorBlink     bool       `json:"cursorBlink"`     // false = steady (Motty cursor_steady)
	CursorThickness string     `json:"cursorThickness"` // thin | medium | thick (bar/underline)
	SchemeDark      string     `json:"schemeDark"`      // Motty terminal_scheme_dark
	SchemeLight     string     `json:"schemeLight"`     // Motty terminal_scheme_light
	Padding         int        `json:"padding"`         // 0..24 DIPs inside the canvas
	Transparency    int        `json:"transparency"`    // 0..90: how much of the canvas's opacity to drop
	Scrollbar       bool       `json:"scrollbar"`       // false = no scrollbar
	Gutter          string     `json:"gutter"`          // off | time | numbers | both
	GutterChar      string     `json:"gutterChar"`      // the column's rule character
	FontMainWeight  int        `json:"fontMainWeight"`  // 100..900, default 400
	FontBoldWeight  int        `json:"fontBoldWeight"`  // 100..900, default 700

	// 行为
	Scrollback      int    `json:"scrollback"`      // history lines, default 5000
	CopyOnSelect    bool   `json:"copyOnSelect"`    // copy a selection as soon as it is made
	RightClickPaste bool   `json:"rightClickPaste"` // a right click pastes instead of opening the menu
	LinkPlainClick  bool   `json:"linkPlainClick"`  // a plain click opens a link, no ⌘ needed
	Bell            string `json:"bell"`            // off | system | visual
	Notifications   bool   `json:"notifications"`   // show the program's OSC 9/99 notifications
	ClipboardAccess string `json:"clipboardAccess"` // allow | ask | block (OSC 52)
	WordSeparators  string `json:"wordSeparators"`  // punctuation ending a word, "" = Unicode
	IntenseBold     bool   `json:"intenseBold"`     // bold text turns colors 1-7 bright
	PasteConfirm    bool   `json:"pasteConfirm"`    // ask before pasting text with line breaks

	// 启动
	ShellPath       string `json:"shellPath"`       // "" = $SHELL (PowerShell on Windows)
	StartDir        string `json:"startDir"`        // remember | home | custom
	StartDirPath    string `json:"startDirPath"`    // the directory a custom start uses
	StartupCommands string `json:"startupCommands"` // one command per line, typed into a new shell

	// 标签
	TabTitle       string `json:"tabTitle"`       // auto | directory | title
	TabNumbers     bool   `json:"tabNumbers"`     // show each tab's number before its name
	TabRename      bool   `json:"tabRename"`      // a double click on a tab renames it (Motty tab_double_click)
	TabConfirm     bool   `json:"tabConfirm"`     // ask before closing a tab whose shell still runs
	TabCloseButton bool   `json:"tabCloseButton"` // draw the ✕ on every tab, not just the chosen one
}

// defaultSettings returns Motty's defaults for a local terminal.
func defaultSettings() settings {
	return settings{
		Theme:           "",
		FontFamily:      "",
		FontSize:        13,
		LineHeight:      "normal",
		CursorShape:     "block",
		CursorBlink:     true,
		CursorThickness: "medium",
		SchemeDark:      "windows-terminal",
		SchemeLight:     "windows-terminal-light",
		Padding:         6,
		Transparency:    0,
		Scrollbar:       true,
		Gutter:          "off",
		GutterChar:      "│",
		FontMainWeight:  400,
		FontBoldWeight:  700,
		Scrollback:      5000,
		CopyOnSelect:    false,
		RightClickPaste: false,
		LinkPlainClick:  false,
		Bell:            "visual",
		Notifications:   true,
		ClipboardAccess: "ask",
		WordSeparators:  "",
		IntenseBold:     true,
		PasteConfirm:    true,
		ShellPath:       "",
		StartDir:        "remember",
		StartupCommands: "",
		TabTitle:        "auto",
		TabNumbers:      false,
		TabRename:       true,
		TabConfirm:      true,
		TabCloseButton:  false,
	}
}

// normalizeDefaults fills what a state file from an older version left out:
// that version wrote zero values away (omitempty), so a missing field is the
// same as a zero one there.
func (s *settings) normalizeDefaults() {
	d := defaultSettings()
	if strings.TrimSpace(s.FontFamily) == "" {
		s.FontFamily = d.FontFamily
	}
	if s.FontSize == 0 {
		s.FontSize = d.FontSize
	}
	s.FontSize = float64(clampF(float32(s.FontSize), 9, 28))
	if s.LineHeight == "" {
		s.LineHeight = d.LineHeight
	}
	if s.CursorShape == "" {
		s.CursorShape = d.CursorShape
	}
	if s.CursorThickness == "" {
		s.CursorThickness = d.CursorThickness
	}
	if s.SchemeDark == "" {
		s.SchemeDark = d.SchemeDark
	}
	if s.SchemeLight == "" {
		s.SchemeLight = d.SchemeLight
	}
	if s.Padding == 0 {
		s.Padding = d.Padding
	}
	s.Padding = clampInt(s.Padding, 0, 24)
	s.Transparency = clampInt(s.Transparency, 0, 90)
	if s.Gutter == "" {
		s.Gutter = d.Gutter
	}
	if strings.TrimSpace(s.GutterChar) == "" {
		s.GutterChar = d.GutterChar
	}
	if s.FontMainWeight == 0 {
		s.FontMainWeight = d.FontMainWeight
	}
	if s.FontBoldWeight == 0 {
		s.FontBoldWeight = d.FontBoldWeight
	}
	s.FontMainWeight = clampInt(s.FontMainWeight, 100, 900)
	s.FontBoldWeight = clampInt(s.FontBoldWeight, 100, 900)
	if s.Scrollback == 0 {
		s.Scrollback = d.Scrollback
	}
	if s.Bell == "" {
		s.Bell = d.Bell
	}
	if s.ClipboardAccess == "" {
		s.ClipboardAccess = d.ClipboardAccess
	}
	if s.StartDir == "" {
		s.StartDir = d.StartDir
	}
	if s.TabTitle == "" {
		s.TabTitle = d.TabTitle
	}
	// The switches an older file could only write as "true" (a false was
	// dropped) take their defaults: their off state was never stored there.
	s.CursorBlink = d.CursorBlink
	s.Scrollbar = d.Scrollbar
	s.Notifications = d.Notifications
	s.IntenseBold = d.IntenseBold
	s.PasteConfirm = d.PasteConfirm
	s.TabRename = d.TabRename
	s.TabConfirm = d.TabConfirm
	s.clamp()
}

// clamp keeps every value inside what the code can draw: an edited state file
// may hold anything, and the view never guards against it.
func (s *settings) clamp() {
	d := defaultSettings()
	s.FontSize = float64(clampF(float32(s.FontSize), 9, 28))
	if s.FontSize == 0 {
		s.FontSize = d.FontSize
	}
	if !containsString([]string{"compact", "normal", "roomy"}, s.LineHeight) {
		s.LineHeight = d.LineHeight
	}
	if !containsString([]string{"block", "bar", "underline"}, s.CursorShape) {
		s.CursorShape = d.CursorShape
	}
	if !containsString([]string{"thin", "medium", "thick"}, s.CursorThickness) {
		s.CursorThickness = d.CursorThickness
	}
	if !containsString([]string{"off", "system", "visual"}, s.Bell) {
		s.Bell = d.Bell
	}
	if !containsString([]string{"allow", "ask", "block"}, s.ClipboardAccess) {
		s.ClipboardAccess = d.ClipboardAccess
	}
	if !containsString([]string{"remember", "home", "custom"}, s.StartDir) {
		s.StartDir = d.StartDir
	}
	if !containsString([]string{"auto", "directory", "title"}, s.TabTitle) {
		s.TabTitle = d.TabTitle
	}
	if !containsString([]string{"off", "time", "numbers", "both"}, s.Gutter) {
		s.Gutter = d.Gutter
	}
	if !containsString([]string{"", "light", "dark"}, s.Theme) {
		s.Theme = d.Theme
	}
	s.Padding = clampInt(s.Padding, 0, 24)
	s.Transparency = clampInt(s.Transparency, 0, 90)
	s.FontMainWeight = clampInt(s.FontMainWeight, 100, 900)
	s.FontBoldWeight = clampInt(s.FontBoldWeight, 100, 900)
	s.Scrollback = clampInt(s.Scrollback, 0, 200000)
}

// LineHeightFactor is the row height as a multiple of the font's own line box:
// 1 keeps the font's natural spacing, compact tightens it, roomy opens it.
func (s settings) LineHeightFactor() float32 {
	switch s.LineHeight {
	case "compact":
		return 0.9
	case "roomy":
		return 1.2
	}
	return 1
}

// CursorStyle is the shape a program has not overridden with DECSCUSR gets.
func (s settings) CursorStyle() vt.CursorStyle {
	switch s.CursorShape {
	case "bar":
		return vt.CursorBar
	case "underline":
		return vt.CursorUnderline
	}
	return vt.CursorBlock
}

// CursorWidth is the thickness of a bar or underline cursor, in DIPs at the
// default font size; it scales with the font.
func (s settings) CursorWidth(size float32) float32 {
	w := size / 7
	switch s.CursorThickness {
	case "thin":
		w = size / 10
	case "thick":
		w = size / 4.5
	}
	return maxF(w, 1)
}

// builtinFallbacks are the families tried for the glyphs the primary font
// lacks: every Nerd Font name in common use (a terminal prompt and ls --icons
// draw their marks from those), then Apple's symbol font, then Menlo. A family
// this machine does not have is skipped by the text engine, so listing them
// costs nothing and a freshly installed Nerd Font starts working at once.
var builtinFallbacks = []string{
	"Symbols Nerd Font Mono", "Symbols Nerd Font", "Nerd Font Symbols",
	"MesloLGS NF", "MesloLGM Nerd Font", "MesloLGS Nerd Font", "MesloLGS Nerd Font Mono",
	"JetBrainsMono Nerd Font", "JetBrainsMono Nerd Font Mono", "JetBrainsMonoNL Nerd Font",
	"Hack Nerd Font", "Hack Nerd Font Mono",
	"FiraCode Nerd Font", "FiraCode Nerd Font Mono", "FiraCode NF",
	"SauceCodePro Nerd Font", "Iosevka Nerd Font", "CaskaydiaCove Nerd Font",
	"DroidSansMono Nerd Font", "UbuntuMono Nerd Font", "RobotoMono Nerd Font",
	"Apple Symbols", "Menlo",
}

// primaryFamily is the concrete family the grid is drawn in: the user's choice,
// or the platform's own monospace (a named font, so the fallbacks apply).
func (s settings) primaryFamily() string {
	if f := strings.TrimSpace(s.FontFamily); f != "" {
		return f
	}
	return defaultPrimaryFamily()
}

// defaultPrimaryFamily is the monospaced family a platform always has.
func defaultPrimaryFamily() string {
	switch runtime.GOOS {
	case "darwin":
		return "Menlo"
	case "windows":
		return "Consolas"
	}
	return "DejaVu Sans Mono"
}

// fontList is the font family list spans are drawn in, in CSS form: the user's
// primary font, the fallbacks they picked from the installed fonts, the
// built-in symbol/Nerd families, and the generic monospace. The text engine
// makes every family after the first a Core Text fallback list, so an icon the
// primary font lacks comes from the first installed family that has it — the
// way Ghostty shows Nerd Font icons without the shell changing anything.
func (s settings) fontList(extra []string) string {
	var parts []string
	add := func(name string) {
		name = strings.TrimSpace(strings.Trim(name, `""`))
		if name == "" {
			return
		}
		for _, have := range parts {
			if strings.EqualFold(have, name) {
				return
			}
		}
		parts = append(parts, name)
	}
	// The primary comes first, and the generic monospace right after it: the
	// text engine takes the first family it can resolve as the primary, so a
	// fallback name (Apple Symbols is always installed) must never get there.
	// The primary is a concrete family even when nothing is chosen: Core Text
	// applies a cascade list only after a named font, and a generic "monospace"
	// is why an installed Nerd Font used to leave the icons as "?".
	add(s.primaryFamily())
	add("monospace")
	for _, name := range s.FontFallbacks {
		add(name)
	}
	for _, name := range extra {
		add(name)
	}
	for _, name := range builtinFallbacks {
		add(name)
	}
	return strings.Join(parts, ", ")
}

// schemeFor picks the dark or light scheme of the settings by the app's theme.
func (s settings) schemeFor(dark bool) string {
	if dark {
		return s.SchemeDark
	}
	return s.SchemeLight
}

// shellArgv is the program a new tab runs: the user's shell, $SHELL, or the
// platform's default interactive shell.
func (s settings) shellArgv() []string {
	if custom := strings.TrimSpace(s.ShellPath); custom != "" {
		if isPowerShell(custom) {
			return []string{custom, "-Login"}
		}
		// A login interactive shell, as Motty starts the configured one.
		return []string{custom, "-l", "-i"}
	}
	if runtime.GOOS == "windows" {
		return []string{"powershell.exe", "-NoLogo"}
	}
	shell := strings.TrimSpace(os.Getenv("SHELL"))
	if shell == "" {
		shell = "/bin/zsh"
	}
	return []string{shell, "-l", "-i"}
}

// isPowerShell reports whether a shell path is PowerShell, whose login flag
// differs from the POSIX shells'.
func isPowerShell(path string) bool {
	name := strings.ToLower(path)
	return strings.Contains(name, "pwsh") || strings.Contains(name, "powershell")
}

// startupLines splits the startup commands into the lines typed into a new
// shell.
func (s settings) startupLines() []string {
	var out []string
	for _, line := range strings.Split(s.StartupCommands, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			out = append(out, line)
		}
	}
	return out
}

// fontSizes are the sizes the settings stepper steps through.
func (s settings) zoomedSize(zoom float32) float32 {
	return clampF(float32(s.FontSize)*zoom, 7, 48)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampF(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxF(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func minF(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

// itoa is strconv.Itoa under a short name for the row-building code.
func itoa(n int) string { return strconv.Itoa(n) }
