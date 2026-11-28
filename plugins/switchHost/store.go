package switchHost

// The v5 on-disk layout — ported from SwitchHosts-mygo internal/store. Unlike
// the standalone app (which resolves ~/.SwitchHosts via a config-dir pointer),
// the plugin is rooted at the platform-provided data directory
// (<dataDir>/pluginsData/switchHost). An existing v5 directory dropped there
// opens unchanged.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Paths is the absolute v5 filesystem layout.
type Paths struct {
	Root         string
	ManifestFile string
	EntriesDir   string
	Internal     string
	ConfigFile   string
	StateFile    string
	BackupsDir   string
}

// Under builds the layout rooted at root.
func Under(root string) Paths {
	return Paths{
		Root:         root,
		ManifestFile: filepath.Join(root, "manifest.json"),
		EntriesDir:   filepath.Join(root, "entries"),
		Internal:     filepath.Join(root, "internal"),
		ConfigFile:   filepath.Join(root, "internal", "config.json"),
		StateFile:    filepath.Join(root, "internal", "state.json"),
		BackupsDir:   filepath.Join(root, "internal", "backups"),
	}
}

// EnsureDirs creates every directory the layout owns.
func (p Paths) EnsureDirs() error {
	for _, dir := range []string{p.Root, p.EntriesDir, p.Internal} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	return nil
}

// CleanupTmpFiles removes leftover .tmp files from interrupted atomic writes.
func (p Paths) CleanupTmpFiles() {
	for _, dir := range []string{p.Root, p.EntriesDir, p.Internal} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || filepath.Ext(e.Name()) != ".tmp" {
				continue
			}
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

// ValidEntryID defends entries/<id>.hosts against path traversal.
func ValidEntryID(id string) error {
	if id == "" || strings.ContainsAny(id, `/\:`+"\x00") || strings.Contains(id, "..") {
		return fmt.Errorf("illegal entry id: %q", id)
	}
	return nil
}

// NormalizeToLF collapses CRLF and lone CR to LF.
func NormalizeToLF(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// ReadEntry returns a node's content, LF-normalized.
func (p Paths) ReadEntry(id string) (string, error) {
	if err := ValidEntryID(id); err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(p.EntriesDir, id+".hosts"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read entry %s: %w", id, err)
	}
	return NormalizeToLF(string(b)), nil
}

// WriteEntry stores a node's content as UTF-8 with LF line endings.
func (p Paths) WriteEntry(id, content string) error {
	if err := ValidEntryID(id); err != nil {
		return err
	}
	return atomicWrite(filepath.Join(p.EntriesDir, id+".hosts"), []byte(NormalizeToLF(content)))
}

// DeleteEntry removes a node's content file; a missing file is a no-op.
func (p Paths) DeleteEntry(id string) error {
	if err := ValidEntryID(id); err != nil {
		return err
	}
	err := os.Remove(filepath.Join(p.EntriesDir, id+".hosts"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// atomicWrite writes to a sibling ".tmp" then renames it onto dest.
func atomicWrite(dest string, data []byte) error {
	if dir := filepath.Dir(dest); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create %s: %w", dir, err)
		}
	}
	tmp := dest + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename %s -> %s: %w", tmp, dest, err)
	}
	return nil
}

// writeJSON pretty-prints v and writes it atomically.
func writeJSON(dest string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", dest, err)
	}
	b = append(b, '\n')
	return atomicWrite(dest, b)
}

func readOptionalJSON(path string, v any) (bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("parse %s: %w", path, err)
	}
	return true, nil
}

// Store owns the in-memory view of the v5 data.
type Store struct {
	Paths Paths

	Nodes     []*Node
	Config    Config
	cfgExtras map[string]any
	state     map[string]any
}

// OpenStore opens the v5 layout rooted at root.
func OpenStore(root string) (*Store, error) {
	p := Under(root)
	if err := p.EnsureDirs(); err != nil {
		return nil, err
	}
	s := &Store{
		Paths:     p,
		Config:    DefaultConfig(),
		cfgExtras: map[string]any{},
		state:     map[string]any{},
	}
	p.CleanupTmpFiles()
	if err := s.LoadAll(); err != nil {
		return nil, err
	}
	return s, nil
}

// LoadAll reads every v5 file into memory.
func (s *Store) LoadAll() error {
	if err := s.loadManifest(); err != nil {
		return err
	}
	if err := s.loadState(); err != nil {
		return err
	}
	if err := s.loadConfig(); err != nil {
		return err
	}
	return nil
}

func (s *Store) loadManifest() error {
	var raw map[string]any
	found, err := readOptionalJSON(s.Paths.ManifestFile, &raw)
	if err != nil {
		return fmt.Errorf("manifest: %w", err)
	}
	if !found {
		// Fresh install: seed the standard system-hosts node.
		s.Nodes = []*Node{{
			ID: SystemNodeID, Type: TypeLocal,
			Title: "System Hosts", On: true, IsSys: true,
			Extras: map[string]any{},
		}}
		return nil
	}
	items, _ := raw["root"].([]any)
	if items == nil {
		if arr, ok := raw["root"].([]any); ok {
			items = arr
		}
	}
	s.Nodes = NodesFromMaps(items)
	return nil
}

func (s *Store) loadState() error {
	found, err := readOptionalJSON(s.Paths.StateFile, &s.state)
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	if !found || s.state == nil {
		s.state = map[string]any{}
	}
	tree, _ := s.state["tree"].(map[string]any)
	if tree == nil {
		return nil
	}
	ids, _ := tree["collapsedNodeIds"].([]any)
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if v, ok := id.(string); ok {
			out = append(out, v)
		}
	}
	ApplyCollapsedIDs(s.Nodes, out)
	return nil
}

func (s *Store) loadConfig() error {
	b, err := os.ReadFile(s.Paths.ConfigFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	cfg, extras := ParseConfig(b)
	s.Config, s.cfgExtras = cfg, extras
	return nil
}

// SaveManifest writes state.json (collapse state) then manifest.json.
func (s *Store) SaveManifest() error {
	tree, _ := s.state["tree"].(map[string]any)
	if tree == nil {
		tree = map[string]any{}
	}
	tree["collapsedNodeIds"] = CollapsedIDs(s.Nodes)
	s.state["tree"] = tree
	s.state["format"] = StateFormat
	s.state["schemaVersion"] = StateSchemaVersion
	if err := writeJSON(s.Paths.StateFile, s.state); err != nil {
		return fmt.Errorf("save state: %w", err)
	}
	envelope := map[string]any{
		"format":        ManifestFormat,
		"schemaVersion": ManifestSchemaVersion,
		"root":          NodesToMaps(s.Nodes),
	}
	if err := writeJSON(s.Paths.ManifestFile, envelope); err != nil {
		return fmt.Errorf("save manifest: %w", err)
	}
	return nil
}

func (s *Store) SaveConfig() error {
	return writeJSON(s.Paths.ConfigFile, ConfigToMap(s.Config, s.cfgExtras))
}
