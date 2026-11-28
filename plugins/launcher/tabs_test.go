package launcher

import "testing"

// TestTabModel checks tabsOf/switchTab/closeTab work over the manager's tab
// lists (without a window: views are nil, which the model tolerates).
func TestTabModel(t *testing.T) {
	m := New(Options{DataDir: t.TempDir(), Version: "x"})
	id := "web1"
	m.tabs[id] = []*webTab{{url: "https://a"}, {url: "https://b"}, {url: "https://c"}}
	m.active[id] = 0

	if n := len(m.tabsOf(id)); n != 3 {
		t.Fatalf("tabsOf = %d, want 3", n)
	}
	if !m.tabsOf(id)[0].active {
		t.Error("tab 0 should be active")
	}
	m.switchTab(id, 2)
	if !m.tabsOf(id)[2].active {
		t.Error("tab 2 should be active after switch")
	}
	// Close the active (index 2) -> falls back, 2 tabs left.
	m.closeTab(id, 2)
	if n := len(m.tabsOf(id)); n != 2 {
		t.Fatalf("after close = %d tabs, want 2", n)
	}
	// The last tab cannot be closed.
	m.closeTab(id, 0)
	m.closeTab(id, 0)
	if n := len(m.tabsOf(id)); n != 1 {
		t.Fatalf("last tab was closed; %d left", n)
	}
}

func TestTabLabel(t *testing.T) {
	if got := tabLabel("https://example.com/a/b"); got != "example.com" {
		t.Errorf("tabLabel = %q, want example.com", got)
	}
	if got := shorten("abcdefghij", 4); got != "abcd…" {
		t.Errorf("shorten = %q", got)
	}
}
