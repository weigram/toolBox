package composeManage

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Project is one docker-compose.yml the plugin manages.
type Project struct {
	ID       string    `json:"id"`
	Path     string    `json:"path"`   // absolute compose file path
	Name     string    `json:"name"`   // display name (custom or folder-derived)
	Custom   string    `json:"custom"` // user custom name; empty means use Name
	Running  bool      `json:"running"`
	Services []string  `json:"services"` // declared services
	LiveSvcs []string  `json:"liveSvcs"` // running services (docker ps, else simulated)
	Logs     []LogLine `json:"logs"`
	CmdLog   []LogLine `json:"cmdLog"` // the 命令 tab's transcript
	Text     string    `json:"-"`      // compose file text, cached in memory
	Variant  int       `json:"variant"`
	// Group is the sidebar category the project is filed under. It is not the
	// folder on disk: projects from different folders can share one. Empty
	// means the folder's default group (assigned at load).
	Group     string `json:"group,omitempty"`
	textDirty bool
}

// LogLine is one line in a project's log.
type LogLine struct {
	At    string `json:"at"`
	Text  string `json:"text"`
	Error bool   `json:"err"`
}

// Group is one sidebar category. It is a name only: it holds no folder, so
// several compose files from different folders can share it.
type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Auto marks a category made for a folder (its default). An auto category
	// disappears from the sidebar while it is empty; one the user made stays,
	// ready for projects to be moved into.
	Auto bool `json:"auto,omitempty"`
}

// State is everything persisted, in <dataDir>/state.json.
type State struct {
	Projects []*Project `json:"projects"`
	Selected string     `json:"selected"` // project id
	Tab      string     `json:"tab"`      // logs | editor | services
	ShowAll  bool       `json:"showAll"`
	LogQuery string     `json:"logQuery"`
	SvcQuery string     `json:"svcQuery"`
	// FolderNotes maps a folder path to a display name the user gave it. It is
	// legacy: the names moved into Groups at load, and only seeds them now.
	FolderNotes map[string]string `json:"folderNotes"`
	// Groups are the sidebar's categories, in the order they show.
	Groups []*Group `json:"groups"`
	// SvcPanelHeight is the height (DIPs) of the expanded service panel; the
	// user drags its top edge. 0 means the default.
	SvcPanelHeight float32 `json:"svcPanelHeight"`
}

func (p *Project) DisplayName() string {
	if strings.TrimSpace(p.Custom) != "" {
		return p.Custom
	}
	return p.Name
}

// Dir is the folder holding the compose file.
func (p *Project) Dir() string { return filepath.Dir(p.Path) }

// ComposeName is the Docker Compose project name for p: the file's top-level
// `name:` when it has one, else the folder's name, normalised the way Compose
// normalises it. `-p` used to take the display name verbatim, so a folder like
// "tinyRDM" produced `-p tinyRDM`, which Docker rejects: project names must be
// lowercase and hold only letters, digits, hyphens and underscores.
func (p *Project) ComposeName() string {
	if n := declaredProjectName(p.Text); n != "" {
		return normalizeProjectName(n)
	}
	return normalizeProjectName(filepath.Base(p.Dir()))
}

// declaredProjectName reads a top-level `name:` from the compose file. A
// `name:` indented under services is a key of a service, not the project.
func declaredProjectName(text string) string {
	for _, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "name:") {
			continue
		}
		v := strings.TrimSpace(strings.TrimPrefix(line, "name:"))
		v = strings.Trim(v, "\"'")
		if v != "" {
			return v
		}
	}
	return ""
}

// normalizeProjectName lowercases a name and drops or replaces every character
// Compose does not allow, and gives a usable name when nothing is left.
func normalizeProjectName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.' || r == '/' || r == '\\' || r == '@':
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), "-_")
	if name == "" {
		name = "compose"
	}
	return name
}

// defaultGroupID is the id of the group a folder's projects start in.
func defaultGroupID(dir string) string {
	sum := sha1.Sum([]byte(dir))
	return "g-" + hex.EncodeToString(sum[:])[:8]
}

// newGroupID is an id for a category the user made.
func newGroupID() string {
	sum := sha1.Sum([]byte(fmt.Sprintf("group-%d", time.Now().UnixNano())))
	return "g-" + hex.EncodeToString(sum[:])[:8]
}

// assignGroups files every project into a group: the one it is already in, else
// the default group of its folder (created with the folder's name, or the note
// the old per-folder rename left).
func assignGroups(st *State) bool {
	if st.Groups == nil {
		st.Groups = []*Group{}
	}
	have := map[string]*Group{}
	for _, g := range st.Groups {
		have[g.ID] = g
	}
	changed := false
	for _, p := range st.Projects {
		if p.Group != "" && have[p.Group] != nil {
			continue
		}
		id := defaultGroupID(p.Dir())
		if have[id] == nil {
			have[id] = &Group{ID: id, Name: folderNoteOf(st, p.Dir()), Auto: true}
			st.Groups = append(st.Groups, have[id])
		}
		p.Group = id
		changed = true
	}
	return changed
}

// folderNoteOf is a folder's display name: the note the old UI kept, else the
// folder's own name.
func folderNoteOf(st *State, dir string) string {
	if n := strings.TrimSpace(st.FolderNotes[dir]); n != "" {
		return n
	}
	return filepath.Base(dir)
}

// projectID is a stable 8-hex id derived from the absolute compose path.
func projectID(path string) string {
	sum := sha1.Sum([]byte(path))
	return "p-" + hex.EncodeToString(sum[:])[:8]
}

func defaultProjects() []*Project {
	mk := func(path, name, status string) *Project {
		return &Project{
			ID:      projectID(path),
			Path:    path,
			Name:    name,
			Running: status == "running",
		}
	}
	return []*Project{
		mk("/Users/a1/Desktop/qy/soft/docker/hnpm-mysql/docker-compose.yml", "hnpm-mysql", "running"),
		mk("/Users/a1/Desktop/qy/soft/docker/redis6379/docker-compose.yml", "redis6379", "running"),
		mk("/Users/a1/Desktop/qy/soft/docker/kingbase/docker-compose.yml", "kingbase", "stopped"),
	}
}

// store is the on-disk state of the plugin.
type store struct {
	path string
	St   State
}

func loadStore(dir string) *store {
	s := &store{path: filepath.Join(dir, "state.json")}
	b, err := os.ReadFile(s.path)
	if err == nil {
		_ = json.Unmarshal(b, &s.St)
	}
	if s.St.Projects == nil {
		s.St.Projects = defaultProjects()
	}
	if s.St.Tab == "" {
		s.St.Tab = "logs"
	}
	if s.St.FolderNotes == nil {
		s.St.FolderNotes = map[string]string{}
	}
	assignGroups(&s.St)
	// Attach compose text from disk for each project (or synthesize).
	for _, p := range s.St.Projects {
		p.Text = readText(p.Path)
		if p.Text == "" {
			p.Text = "services:\n  " + p.Name + ":\n    image: busybox\n"
		}
		p.Services = declaredServices(p.Text)
		if p.Running && len(p.LiveSvcs) == 0 {
			p.LiveSvcs = append([]string{}, p.Services...)
		}
	}
	if s.St.Selected == "" && len(s.St.Projects) > 0 {
		s.St.Selected = s.St.Projects[0].ID
	}
	return s
}

func (s *store) save() {
	cp := s.St
	b, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return
	}
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, s.path)
	}
}

func (s *store) find(id string) *Project {
	for _, p := range s.St.Projects {
		if p.ID == id {
			return p
		}
	}
	return nil
}

func readText(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// ---- YAML lite: just enough to read services, ports, images, commands ----

type Svc struct {
	Name      string
	Image     string
	Container string
	Restart   string
	Ports     []string
	Volumes   []string
	Env       []KV
	Commands  []CommandLine
}

type KV struct{ Key, Value string }

type CommandLine struct {
	LineNo    int // 1-based
	Text      string
	Commented bool
}

// declaredServices parses the compose text's services block.
func declaredServices(text string) []string {
	svcs := parseServices(text)
	out := make([]string, 0, len(svcs))
	for _, s := range svcs {
		out = append(out, s.Name)
	}
	return out
}

func indentOf(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' {
			n++
		} else if r == '\t' {
			n += 2
		} else {
			break
		}
	}
	return n
}

func trim(s string) string { return strings.TrimSpace(s) }

func stripQuotes(s string) string {
	s = trim(s)
	if len(s) >= 2 {
		if (s[0] == '\'' && s[len(s)-1] == '\'') || (s[0] == '"' && s[len(s)-1] == '"') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

// parseServices is a line-based scan of a compose file's top-level services:.
func parseServices(text string) []Svc {
	lines := strings.Split(text, "\n")
	var svcs []Svc
	inServices := false
	servicesIndent := -1
	var cur *Svc
	curField := ""
	push := func() {
		if cur != nil {
			svcs = append(svcs, *cur)
		}
	}
	for i, raw := range lines {
		lineNo := i + 1
		if trim(raw) == "" || strings.HasPrefix(strings.TrimSpace(raw), "#") && !strings.Contains(raw, "command:") {
			continue
		}
		ind := indentOf(raw)
		t := strings.TrimSpace(raw)
		// top-level key?
		if ind == 0 {
			if strings.HasPrefix(t, "services:") {
				inServices = true
				servicesIndent = 2
				continue
			}
			inServices = false
			continue
		}
		if !inServices {
			continue
		}
		_ = servicesIndent
		// service name line:  <2 spaces><name>:
		if ind == 2 && strings.HasSuffix(t, ":") && !strings.HasPrefix(t, "-") {
			push()
			name := strings.TrimSuffix(t, ":")
			cur = &Svc{Name: trim(name)}
			curField = ""
			continue
		}
		if cur == nil {
			continue
		}
		// field line at indent 4-6
		if ind >= 4 && strings.Contains(t, ":") && !strings.HasPrefix(t, "-") {
			parts := strings.SplitN(t, ":", 2)
			key := trim(parts[0])
			val := ""
			if len(parts) > 1 {
				val = stripQuotes(parts[1])
			}
			switch key {
			case "image":
				cur.Image = val
			case "container_name":
				cur.Container = val
			case "restart":
				cur.Restart = val
			case "command":
				cur.Commands = append(cur.Commands, CommandLine{LineNo: lineNo, Text: trim(parts[1]), Commented: false})
				curField = "command"
			case "ports":
				curField = "ports"
				if val != "" {
					cur.Ports = append(cur.Ports, val)
				}
			case "volumes":
				curField = "volumes"
				if val != "" {
					cur.Volumes = append(cur.Volumes, val)
				}
			case "environment":
				curField = "environment"
				if val != "" {
					kv := strings.SplitN(val, "=", 2)
					if len(kv) == 2 {
						cur.Env = append(cur.Env, KV{trim(kv[0]), trim(kv[1])})
					}
				}
			default:
				curField = ""
			}
			continue
		}
		// list item  - xxx
		if strings.HasPrefix(t, "-") {
			item := stripQuotes(strings.TrimSpace(t[1:]))
			switch curField {
			case "ports":
				cur.Ports = append(cur.Ports, item)
			case "volumes":
				cur.Volumes = append(cur.Volumes, item)
			case "environment":
				kv := strings.SplitN(item, "=", 2)
				if len(kv) == 2 {
					cur.Env = append(cur.Env, KV{trim(kv[0]), trim(kv[1])})
				}
			}
			continue
		}
		// commented-out command variant:  # command: ...
		if strings.HasPrefix(t, "#") {
			eff := strings.TrimSpace(strings.TrimPrefix(t, "#"))
			if strings.HasPrefix(eff, "command:") {
				v := strings.TrimSpace(strings.TrimPrefix(eff, "command:"))
				cur.Commands = append(cur.Commands, CommandLine{LineNo: lineNo, Text: v, Commented: true})
			}
			continue
		}
	}
	push()
	return svcs
}

func (s *store) project(id string) *Svc { return nil }

// findService returns the parsed service named name in p's text.
func findService(p *Project, name string) *Svc {
	svcs := parseServices(p.Text)
	for i := range svcs {
		if svcs[i].Name == name {
			return &svcs[i]
		}
	}
	return nil
}

// ---- variants: multiple `command:` lines for one service ----

type Variant struct {
	Index     int
	LineNo    int
	Commented bool
	Command   string
}

// detectVariants finds every command: line of serviceName.
func detectVariants(text, serviceName string) (active int, variants []Variant) {
	lines := strings.Split(text, "\n")
	inService := false
	svcIndent := 0
	active = -1
	for i, raw := range lines {
		lineNo := i + 1
		ind := indentOf(raw)
		t := strings.TrimSpace(raw)
		if ind == 2 && strings.HasSuffix(t, ":") && !strings.HasPrefix(t, "#") {
			name := trim(strings.TrimSuffix(t, ":"))
			if name == serviceName {
				inService = true
				svcIndent = 2
				continue
			} else if inService {
				inService = false
			}
		}
		if !inService {
			continue
		}
		_ = svcIndent
		commented := strings.HasPrefix(t, "#")
		eff := t
		if commented {
			eff = strings.TrimSpace(strings.TrimPrefix(t, "#"))
		}
		if strings.HasPrefix(eff, "command:") {
			v := strings.TrimSpace(strings.TrimPrefix(eff, "command:"))
			variants = append(variants, Variant{Index: len(variants), LineNo: lineNo, Commented: commented, Command: v})
		}
	}
	for k := range variants {
		if !variants[k].Commented {
			active = k
			break
		}
	}
	return active, variants
}

// switchVariant comments the active command line and uncomments the target.
func switchVariant(text, serviceName string, target int) string {
	active, variants := detectVariants(text, serviceName)
	if target < 0 || target >= len(variants) {
		return text
	}
	lines := strings.Split(text, "\n")
	if active >= 0 && active != target {
		ln := variants[active].LineNo - 1
		if ln >= 0 && ln < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[ln]), "#") {
			lines[ln] = commentLine(lines[ln])
		}
	}
	ln := variants[target].LineNo - 1
	if ln >= 0 && ln < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[ln]), "#") {
		lines[ln] = uncommentLine(lines[ln])
	}
	return strings.Join(lines, "\n")
}

func commentLine(line string) string {
	ind := indentOf(line)
	return line[:ind] + "# " + line[ind:]
}

func uncommentLine(line string) string {
	ind := indentOf(line)
	rest := line[ind:]
	rest = strings.TrimPrefix(rest, "#")
	rest = strings.TrimPrefix(rest, " ")
	return line[:ind] + rest
}

func variantLabel(v Variant) string {
	c := v.Command
	switch {
	case c == "":
		return "(空方案)"
	case strings.Contains(c, "--requirepass"):
		return "密码方案 · --requirepass"
	case strings.Contains(c, "--appendonly no"):
		return "无密码（appendonly no）"
	case strings.Contains(c, "redis-server"):
		return "redis-server 默认"
	default:
		if len(c) > 28 {
			return c[:28] + "…"
		}
		return c
	}
}

// ---- port conflicts ----

type ServiceRow struct {
	Service string
	Status  string
	Host    string
	Port    string
	Target  string
	Proto   string
	Project string
	FileID  string
	Running bool
}

// parseBinding parses "0.0.0.0:8080->80/tcp" or "8080:80" or "80".
func parseBinding(s string) (host, hostPort, target, proto string) {
	proto = "tcp"
	s = trim(s)
	if i := strings.LastIndex(s, "/"); i >= 0 {
		proto = s[i+1:]
		s = s[:i]
	}
	if i := strings.Index(s, "->"); i >= 0 {
		host, hostPort = splitHostPort(s[:i])
		target = s[i+2:]
	} else {
		host, hostPort = splitHostPort(s)
		target = hostPort
	}
	return
}

func splitHostPort(s string) (host, port string) {
	if i := strings.LastIndex(s, ":"); i >= 0 {
		return s[:i], s[i+1:]
	}
	return "", s
}

func sortStrings(ss []string) {
	sort.Slice(ss, func(i, j int) bool { return ss[i] < ss[j] })
}
