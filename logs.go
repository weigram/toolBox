package main

import (
	"fmt"
	"log"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

// logEntry is one logged line, with the source it came from: "平台" for the
// app itself, or a plugin's id.
type logEntry struct {
	Group string
	Time  string // the time prefix, e.g. "20:11:44"
	Text  string // the line after the time, still with its own prefix
	// Level is "", "info", "success", "warn" or "error". A plain log line has
	// "" (shown like info); the leveled helpers set the rest, colored in the
	// dialog.
	Level string
}

// logRing keeps the last lines logged, grouped by source, so the rail's log
// button can show the platform's log and each plugin's apart.
type logRing struct {
	mu    sync.Mutex
	lines []logEntry
	max   int
}

var appLogs = &logRing{max: 4000}

// pluginGroup matches "plugin <id>: …" and "plugin: <id>: …" log prefixes.
var pluginGroup = regexp.MustCompile(`^plugin(?::\s*|\s+)([A-Za-z0-9_.\-]+):`)

// platformPrefixes are the prefixes the app's own code logs with; those lines
// are the platform's.
var platformPrefixes = []string{"toolbox:", "toolBox:", "chatbox:", "chatBox:", "platform:", "launcher:", "debug:", "myChatBox:"}

// groupOf decides which source a raw log line belongs to.
func groupOf(line string) string {
	if m := pluginGroup.FindStringSubmatch(line); m != nil {
		return "插件 " + m[1]
	}
	low := strings.ToLower(line)
	for _, p := range platformPrefixes {
		if strings.HasPrefix(low, strings.ToLower(p)) {
			return "平台"
		}
	}
	return "平台"
}

// writeLine records one raw log line (time already prefixed by the log package
// thanks to log.Ltime). It splits the standard "HH:MM:SS " time prefix off for
// a tidier display and to group the rest.
func (l *logRing) writeLine(line string) {
	line = strings.TrimRight(line, "\n")
	if line == "" {
		return
	}
	tm, rest := splitLogTime(line)
	e := logEntry{Group: groupOf(rest), Time: tm, Text: rest}
	l.mu.Lock()
	l.lines = append(l.lines, e)
	if len(l.lines) > l.max {
		l.lines = append([]logEntry(nil), l.lines[len(l.lines)-l.max:]...)
	}
	l.mu.Unlock()
}

// splitLogTime splits a leading "HH:MM:SS " (log.Ltime) from a line.
func splitLogTime(line string) (tm, rest string) {
	// "15:04:05 " is 9 bytes.
	if len(line) > 9 && line[2] == ':' && line[5] == ':' && line[8] == ' ' {
		return line[:8], line[9:]
	}
	return "", line
}

// Write implements io.Writer for the log package.
func (l *logRing) Write(p []byte) (int, error) {
	for _, line := range strings.Split(string(p), "\n") {
		l.writeLine(line)
	}
	return len(p), nil
}

// snapshot returns entries oldest first.
func (l *logRing) snapshot() []logEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]logEntry(nil), l.lines...)
}

// clear empties the log.
func (l *logRing) clear() {
	l.mu.Lock()
	l.lines = nil
	l.mu.Unlock()
}

// add appends one entry of a given level and source.
func (l *logRing) add(group, level, text string) {
	e := logEntry{Group: group, Time: nowClock(), Text: text, Level: level}
	l.mu.Lock()
	l.lines = append(l.lines, e)
	if len(l.lines) > l.max {
		l.lines = append([]logEntry(nil), l.lines[len(l.lines)-l.max:]...)
	}
	l.mu.Unlock()
}

// nowClock is the "HH:MM:SS" the entries are time-stamped with.
func nowClock() string { return time.Now().Format("15:04:05") }

// installLogSink makes the standard logger (used by the app and its plugins)
// write into appLogs, time-stamped.
func installLogSink() {
	log.SetFlags(log.Ltime)
	log.SetPrefix("")
	log.SetOutput(appLogs)
}

// logsView builds the log dialog: a segmented switch picks the source (the
// platform, or a plugin), and that source's lines are shown below.
func (a *app) logsView(c *ui.Context) {
	if !a.logsOpen {
		return
	}
	entries := appLogs.snapshot()
	// Bucket by group, keeping first-appearance order, platform first.
	order := []string{"平台"}
	byGroup := map[string][]logEntry{}
	for _, e := range entries {
		if _, ok := byGroup[e.Group]; !ok {
			byGroup[e.Group] = nil
			if e.Group != "平台" {
				order = append(order, e.Group)
			}
		}
		byGroup[e.Group] = append(byGroup[e.Group], e)
	}
	sort.SliceStable(order[1:], func(i, j int) bool { return order[1+i] < order[1+j] })

	// Keep the tab in range as groups come and go.
	if a.logsTab < 0 || a.logsTab >= len(order) {
		a.logsTab = 0
	}

	ui.Modal(c, &a.logsOpen, func() {
		ui.Column(c).Width(820).Gap(10).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, "日志").FontSize(18).Bold()
				ui.Row(c).Gap(8).Children(func() {
					if ui.Button(c, "清空").Clicked() {
						appLogs.clear()
					}
					if ui.Button(c, "关闭").Clicked() {
						a.logsOpen = false
					}
				})
			})
			// The source switch: the platform, then each plugin.
			labels := make([]string, len(order))
			for i, g := range order {
				labels[i] = g + " (" + itoaLog(len(byGroup[g])) + ")"
			}
			ui.Segmented(c, &a.logsTab, labels...)
			// The chosen source's lines, each drawn in its level's colour.
			g := order[a.logsTab]
			lines := byGroup[g]
			ui.Scroll(c).Height(470).Padding(12, 14).Radius(8).
				Background(ui.RGB(0x1e, 0x1e, 0x20)).Children(func() {
				ui.Column(c).Gap(2).AlignItems(ui.Stretch).Children(func() {
					if len(lines) == 0 {
						ui.Text(c, "（还没有日志）").FontSize(12).Font("monospace").
							TextColor(ui.RGB(0x9a, 0x9a, 0xa0))
						return
					}
					for _, e := range lines {
						line := e.Text
						if e.Time != "" {
							line = e.Time + "  " + e.Text
						}
						ui.Text(c, line).FontSize(12).Font("monospace").
							TextColor(levelColor(e.Level))
					}
				})
			})
		})
	})
}

// logGroup draws one source's section: a heading with its count, then its
// lines monospaced in a dark pane.
func (a *app) logGroup(c *ui.Context, t *ui.Theme, group string, lines []logEntry) {
	ui.Column(c).Gap(4).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, group).FontSize(13).Bold()
			ui.Text(c, "("+itoaLog(len(lines))+")").FontSize(11).TextColor(t.TextMuted)
		})
		var b strings.Builder
		for _, e := range lines {
			if e.Time != "" {
				b.WriteString(e.Time)
				b.WriteString("  ")
			}
			b.WriteString(e.Text)
			b.WriteString("\n")
		}
		ui.Row(c).Padding(10, 12).Radius(8).
			Background(ui.RGB(0x1e, 0x1e, 0x20)).Children(func() {
			ui.Text(c, strings.TrimRight(b.String(), "\n")).FontSize(12).
				Font("monospace").TextColor(ui.RGB(0xd6, 0xd6, 0xdc))
		})
	})
}

// itoaLog formats a count for the log headings.
func itoaLog(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

// --- leveled logging API (what plugins / the platform call) ---------------
//
// These write into the in-app log the rail's log button shows, grouped by
// source and colored by level. `group` is the source name ("平台" for the
// platform, or a plugin's id); `format`/`args` are like fmt.Printf.

// Logf logs one line at a level ("", "info", "success", "warn", "error").
func Logf(group, level, format string, args ...any) {
	appLogs.add(group, level, fmt.Sprintf(format, args...))
}

// LogInfo logs an informational line (default colour).
func LogInfo(group, format string, args ...any) { Logf(group, "info", format, args...) }

// LogSuccess logs a success line (green).
func LogSuccess(group, format string, args ...any) { Logf(group, "success", format, args...) }

// LogWarn logs a warning line (orange).
func LogWarn(group, format string, args ...any) { Logf(group, "warn", format, args...) }

// LogError logs an error line (red).
func LogError(group, format string, args ...any) { Logf(group, "error", format, args...) }

// levelColor is the colour a level's line is drawn in, on the dark pane.
func levelColor(level string) ui.Color {
	switch level {
	case "success":
		return ui.RGB(0x5d, 0xc6, 0x7a)
	case "warn":
		return ui.RGB(0xe0, 0xa8, 0x3e)
	case "error":
		return ui.RGB(0xe5, 0x6b, 0x6b)
	default: // info / plain
		return ui.RGB(0xd6, 0xd6, 0xdc)
	}
}
