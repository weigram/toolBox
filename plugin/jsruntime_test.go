package plugin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestHelloPlugin drives the example JS plugin end to end: it loads, its
// exports are found, and home() answers a Page the platform can render.
func TestHelloPlugin(t *testing.T) {
	dir := filepath.Join("..", "plugins", "hello")
	if _, err := os.Stat(filepath.Join(dir, "plugin.json")); err != nil {
		t.Skip("hello plugin not present:", err)
	}
	p, err := LoadJS(dir, t.TempDir())
	if err != nil {
		t.Fatalf("LoadJS: %v", err)
	}
	if p.Info().ID != "hello" {
		t.Fatalf("id = %q, want hello", p.Info().ID)
	}
	if !p.Exports()["home"] || !p.Exports()["browse"] {
		t.Fatalf("exports = %v, want home and browse", p.Exports())
	}
	raw, err := p.call("home", nil)
	if err != nil {
		t.Fatalf("call home: %v", err)
	}
	var page Page
	if err := json.Unmarshal(raw, &page); err != nil {
		t.Fatalf("decode page: %v (%s)", err, raw)
	}
	if page.Title == "" || len(page.Sections) == 0 {
		t.Fatalf("empty page: %+v", page)
	}
}
