package composeManage

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
)

// Small filesystem/path helpers used by the UI.

func osReadDir(dir string) ([]os.DirEntry, error) { return os.ReadDir(dir) }
func fileExists(path string) bool                 { _, err := os.Stat(path); return err == nil }
func lastComponent(p string) string               { return filepath.Base(p) }
func dirOf(p string) string                       { return filepath.Dir(p) }
func extOf(p string) string                       { return filepath.Ext(p) }

// dialogOpen shows a native open-file dialog for a compose file.
func dialogOpen(win *mygo.Window, title, dir string) ([]string, error) {
	opts := mygo.OpenDialogOptions{
		Title:       title,
		DefaultPath: dir,
		Filters: []mygo.FileFilter{
			{Name: "Compose", Extensions: []string{"yml", "yaml"}},
			{Name: "All Files", Extensions: []string{"*"}},
		},
	}
	if win != nil {
		opts.Parent = win
	}
	return mygo.Dialog.Open(opts)
}

// foldlower is a tiny helper for case-insensitive comparison.
func foldlower(s string) string { return strings.ToLower(s) }

// dialogOpenDir shows a native directory chooser. The prompt says what the
// button does ("选择此文件夹"), so a highlighted folder is chosen rather than
// mistaken for "enter it".
func dialogOpenDir(win *mygo.Window, title, dir string) ([]string, error) {
	opts := mygo.OpenDialogOptions{
		Title:       title,
		DefaultPath: dir,
		ButtonLabel: "选择此文件夹",
		Message:     "选中一个文件夹，点「选择此文件夹」导入其下的 Compose 项目",
		Directory:   true,
	}
	if win != nil {
		opts.Parent = win
	}
	return mygo.Dialog.Open(opts)
}

// askChoice asks a small question with buttons and returns the chosen index,
// or -1 when dismissed.
func askChoice(win *mygo.Window, title, msg string, buttons ...string) int {
	opts := mygo.MessageOptions{
		Type:    mygo.MessageQuestion,
		Title:   title,
		Message: msg,
		Buttons: buttons,
	}
	if win != nil {
		opts.Parent = win
	}
	res, err := mygo.Dialog.Message(opts)
	if err != nil {
		return -1
	}
	return res.Button
}

// shortPathTail shortens a path for one line while keeping whole trailing
// segments: the compose file's own folder stays complete, with as many of its
// parents as the budget allows ("…/soft/docker/hndt-mysql"), and the cut is
// marked with a leading "…".
func shortPathTail(path string, max int) string {
	path = strings.TrimRight(path, "/")
	if len([]rune(path)) <= max {
		return path
	}
	segments := strings.Split(path, "/")
	if len(segments) > 0 && segments[0] == "" {
		segments = segments[1:] // an absolute path's empty first part
	}
	budget := max - 1 // leave room for the "…"
	var kept []string
	used := 0
	for i := len(segments) - 1; i >= 0; i-- {
		seg := segments[i]
		cost := len([]rune(seg))
		if len(kept) > 0 {
			cost++ // its slash
		}
		if used+cost > budget {
			break
		}
		kept = append([]string{seg}, kept...)
		used += cost
	}
	if len(kept) == 0 {
		// One segment longer than the budget: cut that one from the left.
		last := []rune(segments[len(segments)-1])
		if len(last) > budget {
			last = last[len(last)-budget:]
		}
		return "…" + string(last)
	}
	return "…/" + strings.Join(kept, "/")
}

// revealDir opens the project's compose folder in the Finder / file manager.
func (m *ComposeManage) revealDir(p *Project) {
	if p == nil {
		return
	}
	if err := mygo.Shell.OpenPath(p.Dir()); err != nil {
		m.toast("打开目录失败：" + err.Error())
	}
}
