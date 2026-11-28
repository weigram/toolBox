package main

import (
	"testing"
	"github.com/egoist/mygo/ui"
)

// TestInstallMenuItems checks the ＋ 安装插件 button opens a menu with the four
// install options mygo-music offers.
func TestInstallMenuItems(t *testing.T) {
	a := testApp(t)
	a.platform = newPlatform(a)
	a.pluginsOpen = true
	tt := ui.NewTester(a.platform.view, 1200, 800)
	tt.Frame()
	if err := tt.Click("＋ 安装插件"); err != nil {
		t.Fatalf("click install: %v", err)
	}
	got := tt.Menu()
	want := []string{"从 GitHub…", "从文件夹…", "从 Zip 文件…", "显示插件文件夹"}
	for _, w := range want {
		found := false
		for _, g := range got {
			if g == w {
				found = true
			}
		}
		if !found {
			t.Errorf("menu item %q missing; menu=%v", w, got)
		}
	}
}
