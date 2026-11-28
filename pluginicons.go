package main

import (
	"log"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
)

// A plugin can carry its icon as a file in its folder: plugin.svg (the first
// choice, it stays crisp at any size), or else plugin.png, plugin.jpeg,
// plugin.jpg, plugin.webp, plugin.gif or plugin.ico. The platform loads that
// file for the plugin's entry in the rail and the manager, so a plugin's mark
// is just a picture beside its plugin.json, not code.
//
// Built-in plugins (chatBox, Apps) have no folder of their own: theirs come
// from the embedded images and SVGs below.

// iconFiles are the names tried in a plugin's folder, in order of preference:
// an SVG first, then the raster formats.
var iconFiles = []string{
	"plugin.svg",
	"plugin.png",
	"plugin.jpeg",
	"plugin.jpg",
	"plugin.webp",
	"plugin.gif",
	"plugin.ico",
}

// iconCache keeps the decoded icon per plugin folder and file, so a frame does
// not re-read or re-decode it.
type iconCache struct {
	mu   sync.Mutex
	svgs map[string]*ui.SVG
	imgs map[string]ui.ImageSource
	miss map[string]bool
}

var pluginIcons = &iconCache{
	svgs: map[string]*ui.SVG{},
	imgs: map[string]ui.ImageSource{},
	miss: map[string]bool{},
}

// pluginIconSource answers a plugin's icon: an SVG (vector) when it has one,
// else a raster picture, or neither for a plugin that gives none. The platform
// draws an SVG tinted like its neighbours and a picture as it is.
func (p *platform) pluginIconSource(pl plugin.Plugin) (svg *ui.SVG, img ui.ImageSource, own bool) {
	m := pl.Info()
	// A plugin with a folder: its plugin.svg / plugin.png / … beside it. These
	// keep their own colours, so own is true and an SVG among them is drawn as
	// a picture, not tinted like the app's monochrome marks.
	if dp, ok := pl.(plugin.DirPlugin); ok {
		if dir := dp.Dir(); dir != "" {
			if s, i := loadDirIcon(dir); s != nil || i != nil {
				return s, i, true
			}
		}
	}
	// Built-ins with no folder: the app's embedded pictures and SVGs.
	switch m.Icon {
	case "chatbox":
		// The folder's plugin.png was found above when running from source;
		// a packaged build has no folder, so use the same file, embedded at
		// build time (chatboxIconPNG is plugins/chatBox/plugin.png). The icon
		// is decided by that file alone, not by any code.
		if img := chatboxIconImage(); img != nil {
			return nil, img, true
		}
		return nil, nil, false
	case "switch", "switchhost":
		if img := switchHostIconImage(); img != nil {
			return nil, img, true
		}
		return nil, nil, false
	case "terminal":
		// A full-colour mark of its own (a dark tile with a prompt), so it is
		// drawn as a picture, not tinted like the monochrome symbols.
		return terminalIcon, nil, true
	}
	if svg := pluginIcon(m.Icon); svg != nil {
		return svg, nil, false
	}
	return nil, nil, false
}

// loadDirIcon finds and decodes the first icon file in dir, SVG first. It
// caches by the file's path so a frame just reuses the decoded picture.
func loadDirIcon(dir string) (*ui.SVG, ui.ImageSource) {
	for _, name := range iconFiles {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err != nil {
			continue
		}
		pluginIcons.mu.Lock()
		if svg, ok := pluginIcons.svgs[path]; ok {
			pluginIcons.mu.Unlock()
			return svg, nil
		}
		if img, ok := pluginIcons.imgs[path]; ok {
			pluginIcons.mu.Unlock()
			return nil, img
		}
		if pluginIcons.miss[path] {
			pluginIcons.mu.Unlock()
			continue
		}
		pluginIcons.mu.Unlock()

		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		// An SVG file parses as one; anything else decodes as a bitmap.
		if isSVG(name) {
			if svg, err := ui.ParseSVG(data); err == nil {
				pluginIcons.mu.Lock()
				pluginIcons.svgs[path] = svg
				pluginIcons.mu.Unlock()
				return svg, nil
			}
		}
		if bmp, err := ui.DecodeBitmap(data); err == nil {
			pluginIcons.mu.Lock()
			pluginIcons.imgs[path] = bmp
			pluginIcons.mu.Unlock()
			return nil, bmp
		}
		log.Printf("platform: 插件图标 %s 解码失败", path)
		pluginIcons.mu.Lock()
		pluginIcons.miss[path] = true
		pluginIcons.mu.Unlock()
	}
	return nil, nil
}

// isSVG reports whether a filename is an SVG.
func isSVG(name string) bool {
	return len(name) >= 4 && name[len(name)-4:] == ".svg"
}

// forgetPluginIcons drops the cached icons of a folder, for when a plugin
// changes its icon and the picture should reload.
func forgetPluginIcons(dir string) {
	pluginIcons.mu.Lock()
	defer pluginIcons.mu.Unlock()
	for _, name := range iconFiles {
		path := filepath.Join(dir, name)
		delete(pluginIcons.svgs, path)
		delete(pluginIcons.imgs, path)
		delete(pluginIcons.miss, path)
	}
}
