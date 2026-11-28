package launcher

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"toolbox/plugin"
)

// TestFailedStartDoesNotLoop checks a command that fails to start is tried
// once, not every frame — the terminal shows one error, not a wall of them.
func TestFailedStartDoesNotLoop(t *testing.T) {
	dir := t.TempDir()
	m := New(Options{DataDir: dir, Version: "0.1.1"})
	_ = m.AddApp(&App{Name: "Bad", Kind: "command", Program: "/nonexistent/xyz-abc"})
	p := m.AppPlugins()[0]
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() { p.View(c, &plugin.Host{}) })
	}, 600, 400)
	tt.Frame()
	tt.Frame()
	tt.Frame()
	n := 0
	for _, txt := range tt.Texts() {
		n += strings.Count(txt, "启动失败")
	}
	if n > 1 {
		t.Errorf("failed start repeated %d times across frames, want 1", n)
	}
}
