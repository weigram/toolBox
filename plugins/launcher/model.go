package launcher

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// App is one entry a launcher runs inside toolBox: a local web app it shows
// in a web view, or a command it runs and whose output it shows in a terminal.
//
//   - A "web" app loads URL in an embedded web view (a local dev server,
//     a web UI served from disk, a docs site…).
//   - A "command" app runs Program with Args, working in Dir, and the plugin
//     shows what it prints in a terminal pane, with Stop / Restart.
type App struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"` // "web" | "command"
	// Icon is a short label (a letter) the launcher shows; empty uses Name's
	// first letter.
	Icon string `json:"icon,omitempty"`

	// Web: the address to load. It may be a local path (file:// is added),
	// an http(s) URL, or a localhost address.
	URL string `json:"url,omitempty"`
	// ShowAddressBar says whether the web app shows its toolbar (back, forward,
	// reload, an address field). nil (absent) means true: shown by default.
	ShowAddressBar *bool `json:"showAddressBar,omitempty"`

	// Command: what to run, with its arguments and working directory.
	Program string   `json:"program,omitempty"`
	Args    []string `json:"args,omitempty"`
	Dir     string   `json:"dir,omitempty"`
}

// Store keeps the launcher's apps in apps.json beside its data, and the one
// the app shows.
type Store struct {
	dir  string
	Apps []*App `json:"apps"`
	// Current is the app showing, empty for the first.
	Current string `json:"current,omitempty"`
}

// loadStore reads apps.json of dir, an empty list when there is none.
func loadStore(dir string) (*Store, error) {
	s := &Store{dir: dir}
	b, err := os.ReadFile(filepath.Join(dir, "apps.json"))
	switch {
	case err == nil:
		if err := json.Unmarshal(b, s); err != nil {
			return nil, err
		}
	case errors.Is(err, os.ErrNotExist):
		// first run: no apps
	default:
		return nil, err
	}
	if s.Apps == nil {
		s.Apps = []*App{}
	}
	return s, nil
}

var saveMu sync.Mutex

// Save writes apps.json, replacing it in one step.
func (s *Store) Save() error {
	if s.dir == "" {
		return nil
	}
	saveMu.Lock()
	defer saveMu.Unlock()
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(struct {
		Apps    []*App `json:"apps"`
		Current string `json:"current,omitempty"`
	}{s.Apps, s.Current}, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(s.dir, "apps.json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Find returns the app of id, nil for none.
func (s *Store) Find(id string) *App {
	for _, a := range s.Apps {
		if a.ID == id {
			return a
		}
	}
	return nil
}

// Add appends an app, giving it an ID when it has none.
func (s *Store) Add(a *App) {
	if a.ID == "" {
		a.ID = newID()
	}
	s.Apps = append(s.Apps, a)
}

// Remove deletes an app.
func (s *Store) Remove(id string) {
	out := s.Apps[:0]
	for _, a := range s.Apps {
		if a.ID != id {
			out = append(out, a)
		}
	}
	s.Apps = out
	if s.Current == id {
		s.Current = ""
	}
}

// newID returns a short random identifier.
func newID() string {
	return fmt.Sprintf("app-%d", time.Now().UnixNano())
}

// WantsAddressBar reports whether the web app shows its address bar.
func (a *App) WantsAddressBar() bool {
	return a.ShowAddressBar == nil || *a.ShowAddressBar
}
