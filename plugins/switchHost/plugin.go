package switchHost

// The plugin itself: a built-in Go plugin that ports SwitchHosts into toolBox.
// Service is the single-threaded-by-contract layer between the v5 store and the
// native UI (a trimmed port of SwitchHosts-mygo internal/app.Service).

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"toolbox/plugin"
)

// elevationHint, when set by the plugin, reports why a privileged write fell
// back to a prompted path — so a broken password-free setup is visible instead
// of silently asking for a password again.
var elevationHint func(string)

func hintElevation(msg string) {
	if elevationHint != nil {
		elevationHint(msg)
	}
}

// firstLine keeps a helper's stderr to one readable line.
func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}

// SwitchHost is the built-in SwitchHosts plugin.
type SwitchHost struct {
	opts    Options
	svc     *Service
	uiState *App
}

// Options are what the platform lends the plugin.
type Options struct {
	Win        *mygo.Window
	DataDir    string
	Version    string
	Toast      func(string)
	Invalidate func()
	// SandboxHostsPath redirects system-hosts writes to a file (tests / demos).
	SandboxHostsPath string
	// NoRemote disables real HTTP refreshes (tests).
	NoRemote bool
	// SetTheme applies the appearance the preferences ask for ("system",
	// "light" or "dark") to the whole app. The setting lives in this plugin
	// because that is where SwitchHosts keeps it, but the window is one.
	SetTheme func(source string)
}

// New builds the plugin over its data directory.
func New(opts Options) *SwitchHost {
	if opts.DataDir == "" {
		opts.DataDir = "."
	}
	_ = os.MkdirAll(opts.DataDir, 0o755)
	svc, err := OpenAt(opts.DataDir)
	if err != nil {
		// A broken data dir must not make the app unusable: fall back to an
		// in-memory-ish store under a temp dir.
		svc, _ = OpenAt(filepath.Join(os.TempDir(), "switchhosts-fallback"))
	}
	if opts.SandboxHostsPath != "" {
		svc.UseSandboxHostsFile(opts.SandboxHostsPath)
	}
	elevationHint = opts.Toast
	if opts.SetTheme != nil {
		opts.SetTheme(svc.Config().Theme)
	}
	return &SwitchHost{opts: opts, svc: svc}
}

func (m *SwitchHost) Info() plugin.Manifest {
	return plugin.Manifest{
		ID:          "switchHost",
		Name:        "Switch Hosts",
		Version:     m.opts.Version,
		Description: "Hosts 文件管理器（SwitchHosts 纯 Go 重写版移植）：多份本地/远程 hosts 组合、文件夹与组合节点、一键写入系统 hosts。",
		Icon:        "switch",
		Kind:        "builtin",
	}
}

// ThemeSource is the appearance the SwitchHosts preferences save: "system",
// "light" or "dark". The window is the app's, so the platform applies it.
func (m *SwitchHost) ThemeSource() string { return m.svc.Config().Theme }

// SetWin hands the plugin the window its dialogs attach to once the platform
// has made it.
func (m *SwitchHost) SetWin(w *mygo.Window) { m.opts.Win = w }

func (m *SwitchHost) Dispose() {}

// Dir is the plugin's folder, so the platform finds plugin.png for its icon.
func (m *SwitchHost) Dir() string { return "plugins/switchHost" }

func (m *SwitchHost) invalidate() {
	if m.opts.Invalidate != nil {
		m.opts.Invalidate()
	}
	if m.opts.Win != nil {
		m.opts.Win.Invalidate()
	}
}

func (m *SwitchHost) toast(s string) {
	if m.opts.Toast != nil {
		m.opts.Toast(s)
	}
}

// ---------------------------------------------------------------------------
// Service
// ---------------------------------------------------------------------------

// Service is the single-entry layer over the store; one mutex serialises all
// access so multi-step operations stay atomic.
type Service struct {
	mu     sync.Mutex
	store  *Store
	client *http.Client

	lastWritten string // content of our last write, for external-edit detection
	sandboxed   bool   // a test/sandbox hosts file is in use; never flush the real resolver

	applyFn   func(content, writeMode, backupDir string) (ApplyOutcome, error)
	matchesFn func(expected string, snapshot []byte) bool
	readSysFn func() (string, error)
}

func OpenAt(root string) (*Service, error) {
	st, err := OpenAtStore(root)
	if err != nil {
		return nil, err
	}
	s := &Service{store: st, client: &http.Client{Timeout: 30 * time.Second}}
	s.applyFn = Apply
	s.matchesFn = SystemHostsMatches
	s.readSysFn = ReadSystemHosts
	return s, nil
}

// OpenAtStore opens the v5 store rooted at root (used by the plugin and tests).
func OpenAtStore(root string) (*Store, error) { return openStoreAt(root) }

// UseSandboxHostsFile redirects privileged operations to an explicit file.
func (s *Service) UseSandboxHostsFile(path string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sandboxed = true
	s.applyFn = func(content, writeMode, backupDir string) (ApplyOutcome, error) {
		return ApplyAt(path, content, writeMode, backupDir)
	}
	s.matchesFn = func(expected string, snapshot []byte) bool {
		return SystemHostsMatchesAt(path, expected, snapshot)
	}
	s.readSysFn = func() (string, error) { return ReadSystemHostsAt(path) }
}

func (s *Service) DataDir() string { return s.store.Paths.Root }

func (s *Service) Tree() []*Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneNodes(s.store.Nodes)
}

func (s *Service) Config() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.Config
}

func (s *Service) Content(id string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == SystemNodeID {
		return s.readSysFn()
	}
	return s.store.Paths.ReadEntry(id)
}

func (s *Service) SystemHosts() (string, error) { return s.readSysFn() }

// EntryTexts returns the searchable text of every entry, lowercased and keyed
// by node id: the content of each local/remote entry plus the live system
// hosts file for the SYS node. The sidebar search matches IPs and domains
// inside it.
func (s *Service) EntryTexts() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	Walk(s.store.Nodes, func(n *Node, _ int, _ *Node) bool {
		switch {
		case n.ID == SystemNodeID:
			if text, err := s.readSysFn(); err == nil {
				out[n.ID] = strings.ToLower(text)
			}
		case n.Type == TypeLocal || n.Type == TypeRemote:
			if text, err := s.store.Paths.ReadEntry(n.ID); err == nil {
				out[n.ID] = strings.ToLower(text)
			}
		}
		return true
	})
	return out
}

// Paths returns the v5 layout.
func (s *Service) Paths() Paths {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.store.Paths
}

// UpdateConfig mutates preferences and persists config.json.
func (s *Service) UpdateConfig(fn func(*Config)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.store.Config)
	return s.store.SaveConfig()
}

// EditNode applies an edit on a cloned tree, persists, and re-applies hosts.
func (s *Service) EditNode(id string, fn func(*Node)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	backup := s.store.Nodes
	working := cloneNodes(backup)
	n := FindNode(working, id)
	if n == nil {
		return fmt.Errorf("node %q not found", id)
	}
	fn(n)
	s.store.Nodes = working
	if err := s.store.SaveManifest(); err != nil {
		s.store.Nodes = backup
		return err
	}
	return s.applyLocked()
}

// SetCollapsed changes folder expansion state only (no hosts re-apply).
func (s *Service) SetCollapsed(id string, collapsed bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	backup := s.store.Nodes
	working := cloneNodes(backup)
	n := FindNode(working, id)
	if n == nil || n.Type != TypeFolder {
		return fmt.Errorf("folder %q not found", id)
	}
	n.Collapsed = collapsed
	s.store.Nodes = working
	if err := s.store.SaveManifest(); err != nil {
		s.store.Nodes = backup
		return err
	}
	return nil
}

// ToggleNode applies folder choice-mode semantics before saving.
func (s *Service) ToggleNode(id string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	backup := s.store.Nodes
	working := cloneNodes(backup)
	SetOnStateOfItem(working, id, on, s.store.Config.ChoiceMode, s.store.Config.MultiChoseFolderSwitchAll)
	s.store.Nodes = working
	if err := s.store.SaveManifest(); err != nil {
		s.store.Nodes = backup
		return err
	}
	return s.applyLocked()
}

// SetContent writes an entry file; the system node writes the OS hosts file.
func (s *Service) SetContent(id, content string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == SystemNodeID {
		if _, err := s.applyFn(content, "overwrite", s.store.Paths.BackupsDir); err != nil {
			return err
		}
		if !s.sandboxed {
			if t, err := SystemHostsPath(); err == nil {
				flushDNSCache(t)
			}
		}
		return nil
	}
	if n := FindNode(s.store.Nodes, id); n == nil {
		return fmt.Errorf("node %q not found", id)
	}
	if err := s.store.Paths.WriteEntry(id, content); err != nil {
		return err
	}
	return s.applyLocked()
}

// AddNode inserts a node at the root or into a folder.
func (s *Service) AddNode(n *Node, parentID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	backup := s.store.Nodes
	working := cloneNodes(backup)
	if parentID == "" {
		working = append(working, n.Clone())
	} else {
		parent := FindNode(working, parentID)
		if parent == nil || parent.Type != TypeFolder {
			return fmt.Errorf("parent folder %q not found", parentID)
		}
		parent.Children = append(parent.Children, n.Clone())
	}
	s.store.Nodes = working
	if err := s.store.SaveManifest(); err != nil {
		s.store.Nodes = backup
		return err
	}
	// Seed the new entry's content file so it exists on disk.
	if n.Type == TypeLocal || n.Type == TypeRemote {
		if _, err := s.store.Paths.ReadEntry(n.ID); err == nil {
			_ = s.store.Paths.WriteEntry(n.ID, "")
		}
	}
	return s.applyLocked()
}

// DeleteNode removes a node for good, together with the content files of the
// local/remote entries it contains.
func (s *Service) DeleteNode(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == SystemNodeID {
		return errors.New("the system hosts entry cannot be deleted")
	}
	backup := s.store.Nodes
	working := cloneNodes(backup)
	removed, _, remaining := RemoveNode(working, id)
	if removed == nil {
		return fmt.Errorf("node %q not found", id)
	}
	s.store.Nodes = remaining
	if err := s.store.SaveManifest(); err != nil {
		s.store.Nodes = backup
		return err
	}
	// Remove the content files of the deleted entries (and of any entries
	// inside a deleted folder).
	for _, contentID := range CollectContentIDs([]*Node{removed}) {
		_ = s.store.Paths.DeleteEntry(contentID)
	}
	return s.applyLocked()
}

// Apply aggregates selected entries and writes the system hosts file.
func (s *Service) Apply() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.applyLocked()
}

func (s *Service) applyLocked() error {
	content, err := AggregateSelected(s.store.Nodes, s.store.Paths.ReadEntry, s.store.Config.RemoveDuplicateRecords)
	if err != nil {
		return err
	}
	out, err := s.applyFn(content, s.store.Config.WriteMode, s.store.Paths.BackupsDir)
	if err != nil {
		return err
	}
	if out.Unchanged {
		return nil
	}
	s.lastWritten = out.NewContent
	if !s.sandboxed && !out.Unchanged {
		if t, terr := SystemHostsPath(); terr == nil {
			flushDNSCache(t)
		}
	}
	if cmd := strings.TrimSpace(s.store.Config.CmdAfterHostsApply); cmd != "" {
		go runShellCommand(cmd)
	}
	return nil
}

// IsApplied reports whether the OS hosts file still matches our last write.
// It backs the "external edit detected" notice, not an undo feature.
func (s *Service) IsApplied() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastWritten == "" {
		return true
	}
	return s.matchesFn(s.lastWritten, nil)
}

// ---------------------------------------------------------------------------
// refresh (remote entries)
// ---------------------------------------------------------------------------

// RefreshOne fetches a remote entry's URL and stores the body as its content.
func (s *Service) RefreshOne(id string) error {
	s.mu.Lock()
	node := FindNode(s.store.Nodes, id)
	if node == nil {
		s.mu.Unlock()
		return &refreshError{code: "invalid_id", msg: "node not found"}
	}
	if node.Type != TypeRemote {
		s.mu.Unlock()
		return &refreshError{code: "not_remote", msg: "node is not a remote hosts"}
	}
	url := strings.TrimSpace(node.URL)
	client := s.client
	s.mu.Unlock()
	if url == "" {
		return &refreshError{code: "no_url", msg: "remote node has no URL"}
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return &refreshError{code: "invalid_url", msg: "only http(s) URLs are supported"}
	}
	body, err := fetchURL(client, url)
	if err != nil {
		return &refreshError{code: "fetch_failed", msg: safeMsg(err)}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current := FindNode(s.store.Nodes, id)
	if current == nil {
		return &refreshError{code: "invalid_id", msg: "node not found"}
	}
	if strings.TrimSpace(current.URL) != url {
		return &refreshError{code: "source_changed", msg: "Remote source changed during refresh"}
	}
	newContent := NormalizeToLF(body)
	backup := s.store.Nodes
	working := cloneNodes(backup)
	stamped := FindNode(working, id)
	if stamped == nil {
		return &refreshError{code: "invalid_id", msg: "node not found"}
	}
	stamped.LastRefreshMs = time.Now().UnixMilli()
	stamped.LastRefresh = time.UnixMilli(stamped.LastRefreshMs).Local().Format("2006-01-02 15:04:05")
	stamped.Extras["source"] = "url"
	if err := s.store.Paths.WriteEntry(id, newContent); err != nil {
		return &refreshError{code: "storage_failed", msg: err.Error()}
	}
	s.store.Nodes = working
	if err := s.store.SaveManifest(); err != nil {
		s.store.Nodes = backup
		return &refreshError{code: "storage_failed", msg: err.Error()}
	}
	return s.applyLocked()
}

// RefreshAll refreshes every remote entry.
func (s *Service) RefreshAll() []error {
	s.mu.Lock()
	var ids []string
	Walk(s.store.Nodes, func(n *Node, _ int, _ *Node) bool {
		if n.Type == TypeRemote {
			ids = append(ids, n.ID)
		}
		return true
	})
	s.mu.Unlock()
	var errs []error
	for _, id := range ids {
		if err := s.RefreshOne(id); err != nil {
			errs = append(errs, err)
		}
	}
	return errs
}

// refreshError is a structured, renderer-friendly error.
type refreshError struct {
	code string
	msg  string
}

func (e *refreshError) Error() string { return e.msg }

func safeMsg(err error) string {
	if err == nil {
		return ""
	}
	s := strings.ReplaceAll(err.Error(), "\n", " ")
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// NewID produces a SwitchHosts-compatible opaque node id.
func NewID() string {
	return fmt.Sprintf("sh_%d_%d", os.Getpid(), time.Now().UnixNano())
}

func cloneNodes(nodes []*Node) []*Node {
	out := make([]*Node, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, n.Clone())
	}
	return out
}
