package plugin

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// This file gives JS plugins a small, permission-gated window onto the host:
//
//   host.exec(program, args, opts)  run a process and collect its output
//   host.fs.exists(path)            does a file or directory exist
//   host.fs.read(path)              read a UTF-8 text file
//   host.fs.write(path, text)       write a UTF-8 text file atomically
//   host.fs.list(dir, kind)         list a directory's entries
//   host.fs.remove(path)            delete a file
//   host.dialog.openFile(opts)      native open-file dialog, returns a path
//   host.dialog.openDir(opts)       native directory chooser, returns a path
//   host.dialog.reveal(path)        show a path in the file manager
//
// Process execution is gated by the plugin's Permissions.Process allow-list:
// the program's base name must match an allowed entry (or "*"). File and dialog
// access are granted to plugins that declare any "process" permission, since a
// plugin that may run commands already needs to read what it edits.

// execResult is what host.exec returns to JS.
type execResult struct {
	Code   int    `json:"code"`
	Stdout string `json:"stdout"`
	Stderr string `json:"stderr"`
	Error  string `json:"error,omitempty"`
}

// processAllowed reports whether program is on the plugin's allow-list.
func (p *JSPlugin) processAllowed(program string) bool {
	base := filepath.Base(program)
	for _, allowed := range p.manifest.Permissions.Process {
		if allowed == "*" || allowed == base || allowed == program {
			return true
		}
	}
	return false
}

// fsAllowed reports whether the plugin may touch the filesystem at all.
func (p *JSPlugin) fsAllowed() bool {
	return len(p.manifest.Permissions.Process) > 0
}

// execMap builds the host.exec closure for a runtime. opts may carry:
//
//	dir     working directory
//	env     map of extra environment variables (merged over the process env)
//	stdin   text piped to the process
//	timeout milliseconds before the process is killed (default 120000)
func (p *JSPlugin) execMap() func(program string, argsArg any, opts map[string]any) execResult {
	return func(program string, argsArg any, opts map[string]any) execResult {
		res := execResult{Code: -1}
		if !p.processAllowed(program) {
			res.Error = "permission denied: " + filepath.Base(program) + " is not allowed (declare it in permissions.process)"
			return res
		}
		var args []string
		switch v := argsArg.(type) {
		case []any:
			for _, a := range v {
				args = append(args, toStr(a))
			}
		case []string:
			args = v
		case string:
			args = strings.Fields(v)
		}
		cmd := exec.Command(program, args...)
		if opts != nil {
			if d, ok := opts["dir"].(string); ok && d != "" {
				cmd.Dir = d
			}
			if env, ok := opts["env"].(map[string]any); ok {
				base := os.Environ()
				for k, val := range env {
					base = append(base, k+"="+toStr(val))
				}
				cmd.Env = base
			}
			if in, ok := opts["stdin"].(string); ok && in != "" {
				cmd.Stdin = strings.NewReader(in)
			}
		}
		var outBuf, errBuf strings.Builder
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf

		timeout := 120 * time.Second
		if opts != nil {
			if f, ok := toFloat(opts["timeout"]); ok && f > 0 {
				timeout = time.Duration(f) * time.Millisecond
			}
		}

		done := make(chan error, 1)
		if err := cmd.Start(); err != nil {
			res.Stdout = outBuf.String()
			res.Stderr = errBuf.String()
			res.Error = err.Error()
			return res
		}
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			res.Stdout = outBuf.String()
			res.Stderr = errBuf.String()
			if cmd.ProcessState != nil {
				res.Code = cmd.ProcessState.ExitCode()
			}
			if err != nil && res.Code == 0 {
				res.Code = -1
				res.Error = err.Error()
			}
		case <-time.After(timeout):
			_ = cmd.Process.Kill()
			<-done
			res.Stdout = outBuf.String()
			res.Stderr = errBuf.String()
			res.Error = "timeout"
		}
		return res
	}
}

// fsMap builds the host.fs object. All methods return safe zero values when
// the plugin has not declared filesystem permission.
func (p *JSPlugin) fsMap() map[string]any {
	return map[string]any{
		"exists": func(path string) bool {
			if !p.fsAllowed() {
				return false
			}
			_, err := os.Stat(path)
			return err == nil
		},
		"read": func(path string) string {
			if !p.fsAllowed() {
				return ""
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return ""
			}
			return string(b)
		},
		"write": func(path string, text string) bool {
			if !p.fsAllowed() {
				return false
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return false
			}
			tmp := path + ".tmp"
			if err := os.WriteFile(tmp, []byte(text), 0o644); err != nil {
				return false
			}
			return os.Rename(tmp, path) == nil
		},
		"list": func(dir string, kind string) []string {
			if !p.fsAllowed() {
				return nil
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				return nil
			}
			out := make([]string, 0, len(entries))
			for _, e := range entries {
				if kind == "dirs" && !e.IsDir() {
					continue
				}
				if kind == "files" && e.IsDir() {
					continue
				}
				out = append(out, e.Name())
			}
			return out
		},
		"remove": func(path string) bool {
			if !p.fsAllowed() {
				return false
			}
			return os.Remove(path) == nil
		},
	}
}

// dialogMap builds host.dialog: native choosers via the app, when running.
func (p *JSPlugin) dialogMap() map[string]any {
	pick := func(title, defaultPath string, dir bool, extensions []string) string {
		opts := mygo.OpenDialogOptions{
			Title:       title,
			DefaultPath: defaultPath,
			Directory:   dir,
		}
		if len(extensions) > 0 {
			opts.Filters = []mygo.FileFilter{{Name: "Files", Extensions: extensions}}
		}
		if p.curHost != nil && p.curHost.Win != nil {
			opts.Parent = p.curHost.Win
		}
		paths, err := mygo.Dialog.Open(opts)
		if err != nil || len(paths) == 0 {
			return ""
		}
		return paths[0]
	}
	return map[string]any{
		"openFile": func(opts map[string]any) string {
			title := "Open File"
			var exts []string
			def := ""
			if opts != nil {
				if t, ok := opts["title"].(string); ok && t != "" {
					title = t
				}
				if d, ok := opts["defaultPath"].(string); ok {
					def = d
				}
				if e, ok := opts["extensions"].([]any); ok {
					for _, x := range e {
						exts = append(exts, toStr(x))
					}
				}
			}
			return pick(title, def, false, exts)
		},
		"openDir": func(opts map[string]any) string {
			title := "Choose Folder"
			def := ""
			if opts != nil {
				if t, ok := opts["title"].(string); ok && t != "" {
					title = t
				}
				if d, ok := opts["defaultPath"].(string); ok {
					def = d
				}
			}
			return pick(title, def, true, nil)
		},
		"reveal": func(path string) bool {
			if path == "" {
				return false
			}
			return mygo.Shell.OpenPath(path) == nil
		},
	}
}

// toStr converts a JS-originated any to a string.
func toStr(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	if s, ok := v.(interface{ String() string }); ok {
		return s.String()
	}
	return ""
}

// toFloat converts a numeric-ish any to float64.
func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int64:
		return float64(n), true
	case int:
		return float64(n), true
	}
	return 0, false
}
