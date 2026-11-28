package terminal

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// tab is one terminal: a name and the directory its shell starts in. The live
// shell is not part of the saved state; it is started again when the tab is
// first shown after a restart, so a state file never holds a process.
type tab struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"` // the name the user gave it, "" = derived
	Cwd   string `json:"cwd,omitempty"`   // where the shell was last working

	// The live session, nil until the tab is first shown.
	s *session
}

// state is what state.json holds: the settings, the tabs' names and
// directories, which tab was chosen and what a new tab starts from.
type state struct {
	// Version is 1 for a file written by this version. A file without it came
	// from the version that dropped zero values (omitempty), so its missing
	// fields are filled with defaults before use.
	Version  int      `json:"version,omitempty"`
	Settings settings `json:"settings"`
	Tabs     []*tab   `json:"tabs"`
	Active   string   `json:"active,omitempty"`
	Next     int      `json:"next,omitempty"`
	LastDir  string   `json:"lastDir,omitempty"`
}

// store keeps state.json under the plugin's data directory and writes it
// atomically (a .tmp file renamed over the old one), so a crash mid-write
// cannot leave half a file behind.
type store struct {
	path string
	st   state
}

// openStore reads the saved state, or starts one tab when there is none.
func openStore(dir string) (*store, error) {
	s := &store{path: filepath.Join(dir, "state.json"), st: state{Settings: defaultSettings()}}
	if dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return s, err
		}
	}
	raw, err := os.ReadFile(s.path)
	switch {
	case err == nil && len(raw) > 0:
		if err := json.Unmarshal(raw, &s.st); err != nil {
			// A corrupt file must not take the terminal down: keep a copy for
			// inspection and start over with defaults.
			_ = os.WriteFile(s.path+".corrupt", raw, 0o644)
			s.st = state{Settings: defaultSettings()}
			err = nil
		}
	case errors.Is(err, os.ErrNotExist):
		err = nil
	}
	if s.st.Version < 1 {
		s.st.Settings.normalizeDefaults()
		s.st.Version = 1
	} else {
		s.st.Settings.clamp()
	}
	if len(s.st.Tabs) == 0 {
		s.st.Tabs = []*tab{{ID: s.newID()}}
	}
	if s.st.Active == "" || s.find(s.st.Active) == nil {
		s.st.Active = s.st.Tabs[0].ID
	}
	seen := map[string]bool{}
	for _, tb := range s.st.Tabs {
		if tb.ID == "" || seen[tb.ID] {
			tb.ID = s.newID()
		}
		seen[tb.ID] = true
	}
	return s, err
}

// newID gives the next tab id, unique within the file.
func (s *store) newID() string {
	for {
		s.st.Next++
		id := "t" + itoa(s.st.Next)
		if s.find(id) == nil {
			return id
		}
	}
}

func (s *store) find(id string) *tab {
	for _, tb := range s.st.Tabs {
		if tb.ID == id {
			return tb
		}
	}
	return nil
}

func (s *store) active() *tab { return s.find(s.st.Active) }

func (s *store) indexOf(id string) int {
	for i, tb := range s.st.Tabs {
		if tb.ID == id {
			return i
		}
	}
	return -1
}

// add inserts a tab after the chosen one and returns it.
func (s *store) add(cwd string) *tab {
	tb := &tab{ID: s.newID(), Cwd: cwd}
	at := s.indexOf(s.st.Active)
	if at < 0 || at == len(s.st.Tabs)-1 {
		s.st.Tabs = append(s.st.Tabs, tb)
	} else {
		s.st.Tabs = append(s.st.Tabs[:at+1], append([]*tab{tb}, s.st.Tabs[at+1:]...)...)
	}
	s.st.Active = tb.ID
	return tb
}

// remove closes a tab, choosing the next one when it was the chosen tab. A tab
// whose shell still runs is ended; the last tab is kept (emptied) instead of
// leaving the view blank.
func (s *store) remove(id string) bool {
	at := s.indexOf(id)
	if at < 0 {
		return false
	}
	if len(s.st.Tabs) == 1 {
		return false
	}
	s.st.Tabs = append(s.st.Tabs[:at], s.st.Tabs[at+1:]...)
	if s.st.Active == id {
		if at >= len(s.st.Tabs) {
			at = len(s.st.Tabs) - 1
		}
		s.st.Active = s.st.Tabs[at].ID
	}
	return true
}

// neighbor returns the tab before or after id in the strip.
func (s *store) neighbor(id string, step int) *tab {
	at := s.indexOf(id)
	if at < 0 || len(s.st.Tabs) < 2 {
		return nil
	}
	at = (at + step + len(s.st.Tabs)) % len(s.st.Tabs)
	return s.st.Tabs[at]
}

// save writes the state. The live sessions are dropped from the copy first
// (they are not JSON), so the file stays small and holds no handles.
func (s *store) save() error {
	if s.path == "" {
		return nil
	}
	raw, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// dirName is the short name of a directory for a tab: its last segment, with
// the home directory as "~" and the root as "/".
func dirName(path string, home string) string {
	path = strings.TrimRight(path, "/")
	if path == "" {
		return "/"
	}
	if home != "" && path == strings.TrimRight(home, "/") {
		return "~"
	}
	base := filepath.Base(path)
	if base == "." || base == string(filepath.Separator) {
		return "/"
	}
	return base
}

// defaultStartDir is where a new tab without a directory starts: the last
// directory the settings remember, the home directory, or the user's home.
func (m *Terminal) defaultStartDir() string {
	s := m.st.st.Settings
	if s.StartDir == "remember" {
		if d := strings.TrimSpace(m.st.st.LastDir); d != "" && isDir(d) {
			return d
		}
	}
	if home, err := os.UserHomeDir(); err == nil && isDir(home) {
		return home
	}
	return "."
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}
