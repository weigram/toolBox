package terminal

import (
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

// A scheme is a terminal color scheme, the way Motty keeps them: sixteen ANSI
// colors, a default background and foreground, a cursor and a selection color.
// The built-ins below are written in the Xresources form Motty's community
// schemes use, so a scheme the user drops into <dataDir>/schemes as a text file
// loads through exactly the same parser and shows up in the settings list
// beside these.
type scheme struct {
	Name       string
	Dark       bool
	Background [3]uint8
	Foreground [3]uint8
	Cursor     [3]uint8
	Selection  [3]uint8
	ANSI       [16][3]uint8
}

// builtinScheme pairs a scheme's file text with the label it lists under.
type builtinScheme struct {
	Name string
	Dark bool
	Text string
}

// builtinSchemes are the schemes the settings offer without any file on disk.
// "windows-terminal" is the default Motty picks for its dark slot.
var builtinSchemes = []builtinScheme{
	{"windows-terminal", true, windowsTerminalDark},
	{"windows-terminal-light", false, windowsTerminalLight},
	{"dracula", true, draculaScheme},
	{"one-dark", true, oneDarkScheme},
	{"nord", true, nordScheme},
	{"gruvbox-dark", true, gruvboxDarkScheme},
	{"tokyo-night", true, tokyoNightScheme},
	{"catppuccin-mocha", true, catppuccinScheme},
	{"solarized-dark", true, solarizedDarkScheme},
	{"solarized-light", false, solarizedLightScheme},
	{"github-light", false, githubLightScheme},
}

// windows-terminal is Motty's default dark scheme (Campbell).
const windowsTerminalDark = `
*.background: #0c0c0c
*.foreground: #cccccc
*.cursorColor: #ffffff
*.selectionBackground: #264f78
*.color0: #0c0c0c
*.color1: #c50f1f
*.color2: #13a10e
*.color3: #c19c00
*.color4: #0037da
*.color5: #881798
*.color6: #3a96dd
*.color7: #cccccc
*.color8: #767676
*.color9: #e74856
*.color10: #16c60c
*.color11: #f9f1a5
*.color12: #3b78ff
*.color13: #b4009e
*.color14: #61d6d6
*.color15: #f2f2f2
`

const windowsTerminalLight = `
*.background: #ffffff
*.foreground: #1f1f1f
*.cursorColor: #1f1f1f
*.selectionBackground: #add6ff
*.color0: #000000
*.color1: #c41a16
*.color2: #007400
*.color3: #826b28
*.color4: #0000ff
*.color5: #a90d91
*.color6: #318495
*.color7: #cccccc
*.color8: #767676
*.color9: #e74856
*.color10: #16c60c
*.color11: #b58900
*.color12: #3b78ff
*.color13: #b4009e
*.color14: #61d6d6
*.color15: #f2f2f2
`

const draculaScheme = `
*.background: #282a36
*.foreground: #f8f8f2
*.cursorColor: #f8f8f2
*.selectionBackground: #44475a
*.color0: #21222c
*.color1: #ff5555
*.color2: #50fa7b
*.color3: #f1fa8c
*.color4: #bd93f9
*.color5: #ff79c6
*.color6: #8be9fd
*.color7: #f8f8f2
*.color8: #6272a4
*.color9: #ff6e6e
*.color10: #69ff94
*.color11: #ffffa5
*.color12: #d6acff
*.color13: #ff92df
*.color14: #a4ffff
*.color15: #ffffff
`

const oneDarkScheme = `
*.background: #282c34
*.foreground: #abb2bf
*.cursorColor: #528bff
*.selectionBackground: #3e4451
*.color0: #1e2127
*.color1: #e06c75
*.color2: #98c379
*.color3: #d19a66
*.color4: #61afef
*.color5: #c678dd
*.color6: #56b6c2
*.color7: #abb2bf
*.color8: #5c6370
*.color9: #e06c75
*.color10: #98c379
*.color11: #d19a66
*.color12: #61afef
*.color13: #c678dd
*.color14: #56b6c2
*.color15: #ffffff
`

const nordScheme = `
*.background: #2e3440
*.foreground: #d8dee9
*.cursorColor: #d8dee9
*.selectionBackground: #434c5e
*.color0: #3b4252
*.color1: #bf616a
*.color2: #a3be8c
*.color3: #ebcb8b
*.color4: #81a1c1
*.color5: #b48ead
*.color6: #88c0d0
*.color7: #e5e9f0
*.color8: #4c566a
*.color9: #bf616a
*.color10: #a3be8c
*.color11: #ebcb8b
*.color12: #81a1c1
*.color13: #b48ead
*.color14: #8fbcbb
*.color15: #eceff4
`

const gruvboxDarkScheme = `
*.background: #282828
*.foreground: #ebdbb2
*.cursorColor: #ebdbb2
*.selectionBackground: #504945
*.color0: #282828
*.color1: #cc241d
*.color2: #98971a
*.color3: #d79921
*.color4: #458588
*.color5: #b16286
*.color6: #689d6a
*.color7: #a89984
*.color8: #928374
*.color9: #fb4934
*.color10: #b8bb26
*.color11: #fabd2f
*.color12: #83a598
*.color13: #d3869b
*.color14: #8ec07c
*.color15: #ebdbb2
`

const tokyoNightScheme = `
*.background: #1a1b26
*.foreground: #c0caf5
*.cursorColor: #c0caf5
*.selectionBackground: #283457
*.color0: #15161e
*.color1: #f7768e
*.color2: #9ece6a
*.color3: #e0af68
*.color4: #7aa2f7
*.color5: #bb9af7
*.color6: #7dcfff
*.color7: #a9b1d6
*.color8: #414868
*.color9: #f7768e
*.color10: #9ece6a
*.color11: #e0af68
*.color12: #7aa2f7
*.color13: #bb9af7
*.color14: #7dcfff
*.color15: #c0caf5
`

const catppuccinScheme = `
*.background: #1e1e2e
*.foreground: #cdd6f4
*.cursorColor: #f5e0dc
*.selectionBackground: #45475a
*.color0: #45475a
*.color1: #f38ba8
*.color2: #a6e3a1
*.color3: #f9e2af
*.color4: #89b4fa
*.color5: #f5c2e7
*.color6: #94e2d5
*.color7: #bac2de
*.color8: #585b70
*.color9: #f38ba8
*.color10: #a6e3a1
*.color11: #f9e2af
*.color12: #89b4fa
*.color13: #f5c2e7
*.color14: #94e2d5
*.color15: #a6adc8
`

const solarizedDarkScheme = `
*.background: #002b36
*.foreground: #839496
*.cursorColor: #839496
*.selectionBackground: #073642
*.color0: #073642
*.color1: #dc322f
*.color2: #859900
*.color3: #b58900
*.color4: #268bd2
*.color5: #d33682
*.color6: #2aa198
*.color7: #eee8d5
*.color8: #002b36
*.color9: #cb4b16
*.color10: #586e75
*.color11: #657b83
*.color12: #839496
*.color13: #6c71c4
*.color14: #93a1a1
*.color15: #fdf6e3
`

const solarizedLightScheme = `
*.background: #fdf6e3
*.foreground: #657b83
*.cursorColor: #657b83
*.selectionBackground: #eee8d5
*.color0: #073642
*.color1: #dc322f
*.color2: #859900
*.color3: #b58900
*.color4: #268bd2
*.color5: #d33682
*.color6: #2aa198
*.color7: #eee8d5
*.color8: #93a1a1
*.color9: #cb4b16
*.color10: #586e75
*.color11: #657b83
*.color12: #839496
*.color13: #6c71c4
*.color14: #93a1a1
*.color15: #fdf6f3
`

const githubLightScheme = `
*.background: #ffffff
*.foreground: #24292f
*.cursorColor: #24292f
*.selectionBackground: #b6d9fd
*.color0: #24292f
*.color1: #cf222e
*.color2: #116329
*.color3: #4d2d00
*.color4: #0969da
*.color5: #8250df
*.color6: #1b7c83
*.color7: #6e7781
*.color8: #57606a
*.color9: #a40e26
*.color10: #1a7f37
*.color11: #633c01
*.color12: #218bff
*.color13: #a475f9
*.color14: #3192aa
*.color15: #8c959f
`

// parseScheme reads one scheme in the Xresources form above. The label is the
// caller's (a built-in's name, or a file's base name); darkness follows the
// background's luminance, so a dark file listed among the light ones still
// reads as dark.
func parseScheme(label, text string) (scheme, bool) {
	s := scheme{Name: label}
	got := 0
	var colors [16][3]uint8
	var filled [16]bool
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, ok := splitSchemeLine(line)
		if !ok {
			continue
		}
		rgb, ok := parseHexColor(value)
		if !ok {
			continue
		}
		switch {
		case strings.HasSuffix(key, "background") && !strings.Contains(key, "selection"):
			s.Background, got = rgb, got+1
		case strings.HasSuffix(key, "foreground"):
			s.Foreground, got = rgb, got+1
		case strings.HasSuffix(key, "cursorcolor"), key == "cursor":
			s.Cursor, got = rgb, got+1
		case strings.Contains(key, "selection"):
			s.Selection, got = rgb, got+1
		default:
			if n, ok := schemeColorIndex(key); ok {
				colors[n], filled[n], got = rgb, true, got+1
			}
		}
	}
	if got < 4 {
		return scheme{}, false
	}
	for i := range colors {
		if !filled[i] {
			// A file may set only some of the sixteen: fill the rest from the
			// foreground and background so a printed color is never invisible.
			if i < 8 {
				colors[i] = s.Foreground
			} else {
				colors[i] = s.Background
			}
		}
	}
	s.ANSI = colors
	if s.Cursor == ([3]uint8{}) {
		s.Cursor = s.Foreground
	}
	if s.Selection == ([3]uint8{}) {
		s.Selection = blend(s.Background, s.Foreground, 0.25)
	}
	s.Dark = luminance(s.Background) < 0.5
	return s, true
}

// splitSchemeLine splits "*.color1: #ffffff" (or something separated by "="
// or a tab) into its key and value.
func splitSchemeLine(line string) (key, value string, ok bool) {
	for _, sep := range []string{":", "=", "\t"} {
		if at := strings.Index(line, sep); at > 0 {
			return strings.ToLower(strings.TrimSpace(line[:at])),
				strings.TrimSpace(line[at+len(sep):]), true
		}
	}
	return "", "", false
}

// schemeColorIndex finds the ANSI index in a key such as "*.color12".
func schemeColorIndex(key string) (int, bool) {
	at := strings.LastIndex(key, "color")
	if at < 0 {
		return 0, false
	}
	rest := key[at+len("color"):]
	if rest == "" || len(rest) > 2 {
		return 0, false
	}
	n := 0
	for _, r := range rest {
		if r < '0' || r > '9' {
			return 0, false
		}
		n = n*10 + int(r-'0')
	}
	if n > 15 {
		return 0, false
	}
	return n, true
}

// parseHexColor parses "#rgb" or "#rrggbb" (the "#" optional) into RGB.
func parseHexColor(s string) ([3]uint8, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), ";")), "#")
	digit := func(c byte) (uint8, bool) {
		switch {
		case c >= '0' && c <= '9':
			return c - '0', true
		case c >= 'a' && c <= 'f':
			return c - 'a' + 10, true
		case c >= 'A' && c <= 'F':
			return c - 'A' + 10, true
		}
		return 0, false
	}
	switch len(s) {
	case 3:
		var out [3]uint8
		for i := 0; i < 3; i++ {
			v, ok := digit(s[i])
			if !ok {
				return [3]uint8{}, false
			}
			out[i] = v * 17
		}
		return out, true
	case 6:
		var out [3]uint8
		for i := 0; i < 3; i++ {
			hi, ok1 := digit(s[i*2])
			lo, ok2 := digit(s[i*2+1])
			if !ok1 || !ok2 {
				return [3]uint8{}, false
			}
			out[i] = hi*16 + lo
		}
		return out, true
	}
	return [3]uint8{}, false
}

// luminance is the perceptual lightness of a color, 0 (black) to 1 (white).
func luminance(c [3]uint8) float32 {
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return float32(0.2126*f(c[0]) + 0.7152*f(c[1]) + 0.0722*f(c[2]))
}

// blend mixes a toward b by weight w (0 keeps a, 1 gives b).
func blend(a, b [3]uint8, w float32) [3]uint8 {
	mix := func(x, y uint8) uint8 {
		v := float32(x)*(1-w) + float32(y)*w + 0.5
		if v < 0 {
			v = 0
		}
		if v > 255 {
			v = 255
		}
		return uint8(v)
	}
	return [3]uint8{mix(a[0], b[0]), mix(a[1], b[1]), mix(a[2], b[2])}
}

func rgbColor(c [3]uint8) ui.Color { return ui.RGBA(c[0], c[1], c[2], 255) }

// withAlpha is the color at an alpha, for a translucent terminal background.
func withAlpha(c [3]uint8, a float32) ui.Color { return ui.RGBA(c[0], c[1], c[2], a) }

// schemeLibrary holds the built-ins and whatever the user put in the schemes
// folder, by name.
type schemeLibrary struct {
	order  []string
	byName map[string]scheme
	dir    string
}

// loadSchemes builds the library: built-ins first, then the files of dir.
func loadSchemes(dir string) *schemeLibrary {
	lib := &schemeLibrary{byName: map[string]scheme{}, dir: dir}
	for _, b := range builtinSchemes {
		if s, ok := parseScheme(b.Name, b.Text); ok {
			lib.add(s)
		}
	}
	lib.loadDir()
	return lib
}

func (l *schemeLibrary) add(s scheme) {
	if s.Name == "" {
		return
	}
	if _, ok := l.byName[s.Name]; !ok {
		l.order = append(l.order, s.Name)
	}
	l.byName[s.Name] = s
}

// loadDir re-reads the schemes folder: a scheme deleted from disk disappears
// from the list, and a file that clashes with a built-in lists as "custom:".
func (l *schemeLibrary) loadDir() {
	if l.dir == "" {
		return
	}
	var builtin []string
	for _, b := range builtinSchemes {
		builtin = append(builtin, b.Name)
	}
	l.order = builtin
	for name := range l.byName {
		if !containsString(builtin, name) {
			delete(l.byName, name)
		}
	}
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		files = append(files, e.Name())
	}
	sort.Strings(files)
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join(l.dir, name))
		if err != nil || len(data) > 256<<10 {
			continue
		}
		label := strings.TrimSuffix(name, filepath.Ext(name))
		if label == "" {
			continue
		}
		if _, clash := l.byName[label]; clash {
			label = "custom:" + label
		}
		if s, ok := parseScheme(label, string(data)); ok {
			l.add(s)
		}
	}
}

// get returns the scheme by name, or the default when it is missing.
func (l *schemeLibrary) get(name string) scheme {
	if s, ok := l.byName[name]; ok {
		return s
	}
	if s, ok := l.byName["windows-terminal"]; ok {
		return s
	}
	s, _ := parseScheme("windows-terminal", windowsTerminalDark)
	return s
}

// names lists the schemes for one slot of the settings, dark ones for the dark
// slot and light ones for the light slot.
func (l *schemeLibrary) names(dark bool) []string {
	var out []string
	for _, name := range l.order {
		if s, ok := l.byName[name]; ok && s.Dark == dark {
			out = append(out, name)
		}
	}
	return out
}

func containsString(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// xterm256 maps an indexed color >= 16 to RGB (6x6x6 cube + grayscale ramp).
func xterm256(n uint8) [3]uint8 {
	if n >= 232 {
		v := uint8(8 + (int(n)-232)*10)
		return [3]uint8{v, v, v}
	}
	n -= 16
	r := n / 36
	g := (n % 36) / 6
	b := n % 6
	step := func(v uint8) uint8 { return uint8(55 + int(v)*40) }
	return [3]uint8{step(r), step(g), step(b)}
}
