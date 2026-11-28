package main

import (
	_ "embed"
	"log"
	"sync"

	"github.com/egoist/mygo/ui"
)

// appIconPNG is the app's own icon, the toolBox mark, embedded so the rail can
// show the chat plugin with the same artwork the app wears in the Dock.
//
//go:embed resources/icon.png
var appIconPNG []byte

var (
	appIconOnce sync.Once
	appIconPic  ui.ImageSource
)

// appIconImage decodes the embedded app icon once and returns its picture,
// nil if it cannot be decoded. It is the mark the chat plugin shows in the
// rail, so the plugin reads as this app.
func appIconImage() ui.ImageSource {
	appIconOnce.Do(func() {
		pic, err := ui.DecodeImage(appIconPNG)
		if err != nil {
			log.Printf("platform: 应用图标解码失败：%v", err)
			return
		}
		appIconPic = pic
	})
	return appIconPic
}

// chatboxIconPNG is the icon file the chatBox plugin ships in its own folder,
// plugins/chatBox/plugin.png, embedded so a packaged build (where the source
// folder is not on disk) still shows the exact same picture the folder holds.
// The plugin's mark comes from this file and nowhere else — no code draws it.
//
//go:embed plugins/chatBox/plugin.png
var chatboxIconPNG []byte

var (
	chatboxIconOnce sync.Once
	chatboxIconPic  ui.ImageSource
)

// chatboxIconImage decodes the embedded chatBox plugin icon once, nil if it
// cannot be decoded.
func chatboxIconImage() ui.ImageSource {
	chatboxIconOnce.Do(func() {
		pic, err := ui.DecodeImage(chatboxIconPNG)
		if err != nil {
			log.Printf("platform: chatBox 图标解码失败：%v", err)
			return
		}
		chatboxIconPic = pic
	})
	return chatboxIconPic
}

// switchHostIconPNG is the Switch Hosts plugin's own icon, plugin.png, embedded
// so a packaged build (where the source folder is not on disk) can show it.
// As with chatBox, the mark comes from this file and no code draws it.
//
//go:embed plugins/switchHost/plugin.png
var switchHostIconPNG []byte

var (
	switchHostIconOnce sync.Once
	switchHostIconPic  ui.ImageSource
)

// switchHostIconImage decodes the embedded Switch Hosts plugin icon once.
func switchHostIconImage() ui.ImageSource {
	switchHostIconOnce.Do(func() {
		pic, err := ui.DecodeImage(switchHostIconPNG)
		if err != nil {
			log.Printf("platform: switchHost 图标解码失败：%v", err)
			return
		}
		switchHostIconPic = pic
	})
	return switchHostIconPic
}
