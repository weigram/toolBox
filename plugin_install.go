package main

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// Installing plugins, the ways mygo-music offers: from a GitHub repository, a
// folder, or a zip on this computer, plus showing the plugins folder. A plugin
// is a folder with plugin.json + index.js; installing copies it into the
// platform's plugins directory and loads it, so it joins the rail at once.

// pluginsDir is the platform's plugins folder, in the data directory.
func (p *platform) pluginsDir() string {
	return filepath.Join(p.app.dataDir, "plugins")
}

// showPluginsFolder opens the plugins folder in the file manager, so a user
// can drop a plugin in by hand.
func (p *platform) showPluginsFolder() {
	dir := p.pluginsDir()
	_ = os.MkdirAll(dir, 0o755)
	if err := mygo.Shell.OpenPath(dir); err != nil {
		p.app.toast("打不开插件文件夹：" + err.Error())
	}
}

// installFromZip asks for a .zip of a plugin and unpacks it into the plugins
// folder. The zip may hold the plugin's files at its root, or inside one
// top-level folder (as GitHub archives do): either way the plugin lands in
// plugins/<id> and is loaded.
func (p *platform) installFromZip() {
	if p.app.win == nil {
		return
	}
	p.app.win.Update(func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:      p.app.win,
			Title:       "选择插件 Zip",
			ButtonLabel: "安装",
			Filters:     []mygo.FileFilter{{Name: "Zip", Extensions: []string{"zip"}}},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		if err := p.installZip(paths[0]); err != nil {
			p.app.toast("安装失败：" + err.Error())
			return
		}
		p.loadPluginsDir(p.pluginsDir())
		if p.app.win != nil {
			p.app.win.Invalidate()
		}
		p.app.toast("已安装插件")
	})
}

// installZip unpacks a plugin zip into a fresh plugins/<name> folder. It
// finds the folder that holds plugin.json, at the zip's root or one level in,
// and copies that tree to the right place.
func (p *platform) installZip(zipPath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	// The prefix under which plugin.json lives: "" for the root, or
	// "dir/" for one folder in.
	prefix, ok := zipPluginPrefix(zr)
	if !ok {
		return fmt.Errorf("压缩包里没有 plugin.json")
	}
	name := zipPluginName(prefix, zipPath)
	dst := filepath.Join(p.pluginsDir(), name)
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("已经有插件 %s 了", name)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, f := range zr.File {
		rel := strings.TrimPrefix(f.Name, prefix)
		if rel == "" || strings.HasPrefix(rel, "__MACOSX/") {
			continue
		}
		out := filepath.Join(dst, rel)
		if !strings.HasPrefix(out, dst+string(os.PathSeparator)) && out != dst {
			continue // a path that escapes the folder: skip it
		}
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(out, 0o755)
			continue
		}
		if err := unzipFile(f, out); err != nil {
			return err
		}
	}
	return nil
}

// zipPluginPrefix returns the folder prefix under which plugin.json sits.
func zipPluginPrefix(zr *zip.ReadCloser) (string, bool) {
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "plugin.json") && !strings.HasPrefix(f.Name, "__MACOSX/") {
			return f.Name[:len(f.Name)-len("plugin.json")], true
		}
	}
	return "", false
}

// zipPluginName picks the plugin's folder name: the folder the zip wraps it
// in, or the zip's own base name.
func zipPluginName(prefix, zipPath string) string {
	t := strings.TrimSuffix(strings.TrimSuffix(prefix, "/"), "\\")
	if t != "" {
		return filepath.Base(t)
	}
	base := filepath.Base(zipPath)
	return strings.TrimSuffix(base, ".zip")
}

// unzipFile writes one zip entry to out.
func unzipFile(f *zip.File, out string) error {
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	dst, err := os.Create(out)
	if err != nil {
		return err
	}
	defer dst.Close()
	_, err = io.Copy(dst, rc)
	return err
}

// installFromGitHub downloads owner/repo's default-branch zip from GitHub and
// installs it like a local zip. It is a light version of mygo-music's: the
// repository's source, no release assets.
func (p *platform) installFromGitHub(repo string) error {
	repo = strings.TrimSpace(repo)
	repo = strings.TrimPrefix(repo, "https://github.com/")
	repo = strings.TrimPrefix(repo, "github.com/")
	repo = strings.TrimSuffix(repo, "/")
	if strings.Count(repo, "/") != 1 {
		return fmt.Errorf("写成 owner/repo，例如 egoist/mygo-music")
	}
	url := "https://github.com/" + repo + "/archive/HEAD.zip"
	client := &http.Client{Timeout: 60 * time.Second}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "toolBox")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("GitHub 返回 %d：%s", resp.StatusCode, repo)
	}
	tmp, err := os.CreateTemp("", "chatbox-plugin-*.zip")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := io.Copy(tmp, resp.Body); err != nil {
		tmp.Close()
		return err
	}
	tmp.Close()
	return p.installZip(tmp.Name())
}
