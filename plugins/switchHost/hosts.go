package switchHost

// Hosts-content handling — ported from SwitchHosts-mygo internal/hosts:
// aggregation, dedup, normalisation, encoding decode, append-section writing
// and writing the system hosts file (with OS-native elevation fallbacks).

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const bom = '\ufeff'

// NativeLineEnding is the on-disk line ending for the current platform.
func NativeLineEnding() string {
	if runtime.GOOS == "windows" {
		return "\r\n"
	}
	return "\n"
}

// Normalize removes BOMs before records and normalises line endings to LF,
// preserving indentation and inline comment text.
func Normalize(content string) string {
	lf := strings.ReplaceAll(content, "\r\n", "\n")
	lf = strings.ReplaceAll(lf, "\r", "\n")
	var out strings.Builder
	out.Grow(len(lf))
	for i := 0; i < len(lf); {
		end := len(lf)
		if j := strings.IndexByte(lf[i:], '\n'); j >= 0 {
			end = i + j + 1
		}
		line := lf[i:end]
		k := 0
		for k < len(line) {
			r, size := utf8.DecodeRuneInString(line[k:])
			if r != ' ' && r != '\t' && r != bom {
				break
			}
			k += size
		}
		for p := 0; p < k; {
			r, size := utf8.DecodeRuneInString(line[p:k])
			if r != bom {
				out.WriteRune(r)
			}
			p += size
		}
		out.WriteString(line[k:])
		i = end
	}
	return out.String()
}

// ValidateSystemText applies the writable invariant to content.
func ValidateSystemText(text string) error {
	if strings.ContainsRune(text, 0) {
		return errors.New("hosts file contains NUL characters")
	}
	return nil
}

// NormalizeLineEndings collapses CRLF / lone CR to LF.
func NormalizeLineEndings(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// RestoreLineEndings converts LF to the platform-native ending.
func RestoreLineEndings(s string) string {
	if NativeLineEnding() == "\n" {
		return s
	}
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// ---------------------------------------------------------------------------
// Aggregate + dedup
// ---------------------------------------------------------------------------

// AggregateSelected builds the content written to the system hosts file: flatten
// the tree, keep nodes whose On is true, read each entry, join with "\n\n".
func AggregateSelected(nodes []*Node, readEntry func(id string) (string, error), dedup bool) (string, error) {
	var chunks []string
	if err := collectSelected(nodes, readEntry, &chunks); err != nil {
		return "", err
	}
	content := strings.Join(chunks, "\n\n")
	if dedup {
		content = RemoveDuplicateRecords(content, NativeLineEnding())
	}
	return content, nil
}

func collectSelected(nodes []*Node, readEntry func(string) (string, error), out *[]string) error {
	for _, n := range nodes {
		if n.On && n.ID != "" {
			content, err := readEntry(n.ID)
			if err != nil {
				return err
			}
			*out = append(*out, Normalize(content))
		}
		if len(n.Children) > 0 {
			if err := collectSelected(n.Children, readEntry, out); err != nil {
				return err
			}
		}
	}
	return nil
}

type parsedLine struct {
	ip      string
	domains []string
	comment string
}

func parseLine(line string) parsedLine {
	before, after, found := strings.Cut(line, "#")
	comment := ""
	if found {
		comment = strings.TrimSpace(after)
	}
	normalized := strings.Join(strings.Fields(before), " ")
	parts := strings.Fields(normalized)
	p := parsedLine{comment: comment}
	if len(parts) > 0 {
		p.ip = parts[0]
		p.domains = parts[1:]
	}
	return p
}

func formatLine(ip string, domains []string, comment string) string {
	parts := []string{ip, strings.Join(domains, " ")}
	if comment != "" {
		parts = append(parts, "# "+comment)
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// RemoveDuplicateRecords drops repeated domains (IPv4 and IPv6 are separate
// namespaces) and marks the repeats with an "# invalid hosts (repeated)" line.
func RemoveDuplicateRecords(content, lineEnding string) string {
	seen := make(map[string]bool)
	lines := strings.Split(content, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		p := parseLine(line)
		if p.ip == "" || len(p.domains) == 0 {
			out = append(out, line)
			continue
		}
		version := "4"
		if strings.Contains(p.ip, ":") {
			version = "6"
		}
		var fresh, repeated []string
		for _, domain := range p.domains {
			key := domain + "_" + version
			if seen[key] {
				repeated = append(repeated, domain)
			} else {
				seen[key] = true
				fresh = append(fresh, domain)
			}
		}
		if len(fresh) > 0 {
			out = append(out, formatLine(p.ip, fresh, p.comment))
		}
		if len(repeated) > 0 {
			inner := formatLine(p.ip, repeated, "")
			out = append(out, "# invalid hosts (repeated): "+inner)
		}
	}
	return strings.Join(out, lineEnding)
}

// ---------------------------------------------------------------------------
// Append-mode managed section
// ---------------------------------------------------------------------------

const (
	ContentStartMarker = "# --- SWITCHHOSTS_CONTENT_START ---"
	ContentEndMarker   = "# --- SWITCHHOSTS_CONTENT_END ---"
)

// MakeAppendContent rebuilds the hosts file around the SwitchHosts-managed
// section, preserving head and tail untouched.
func MakeAppendContent(previousLF, newContentLF string) string {
	head, tail := splitAroundManagedSection(previousLF)
	head = strings.TrimRightFunc(head, isSpaceRune)
	tail = strings.TrimSpace(tail)
	content := strings.TrimSpace(stripMarkerLines(newContentLF))

	var parts []string
	if head != "" {
		parts = append(parts, head)
	}
	switch {
	case content != "":
		parts = append(parts, ContentStartMarker+"\n\n"+content+"\n\n"+ContentEndMarker)
	case tail != "":
		parts = append(parts, ContentStartMarker+"\n\n"+ContentEndMarker)
	}
	if tail != "" {
		parts = append(parts, tail)
	}
	return strings.Join(parts, "\n\n") + "\n"
}

func isSpaceRune(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f' || r == bom
}

func isMarkerLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return trimmed == ContentStartMarker || trimmed == ContentEndMarker
}

func splitAroundManagedSection(previousLF string) (string, string) {
	startBegin, startEnd, ok := findMarkerLine(previousLF, 0, ContentStartMarker)
	if !ok {
		return previousLF, ""
	}
	head := previousLF[:startBegin]
	if _, endEnd, ok := findMarkerLine(previousLF, startEnd, ContentEndMarker); ok {
		return head, previousLF[endEnd:]
	}
	return head, ""
}

func findMarkerLine(text string, from int, marker string) (int, int, bool) {
	if from < 0 || from > len(text) {
		return 0, 0, false
	}
	lineStart := from
	rest := text[from:]
	for rest != "" {
		seg := rest
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			seg = rest[:i+1]
		}
		line := strings.TrimSuffix(seg, "\n")
		if strings.TrimSpace(line) == marker {
			return lineStart, lineStart + len(line), true
		}
		lineStart += len(seg)
		rest = rest[len(seg):]
	}
	return 0, 0, false
}

func stripMarkerLines(contentLF string) string {
	lines := strings.Split(contentLF, "\n")
	hasMarker := false
	for _, line := range lines {
		if isMarkerLine(line) {
			hasMarker = true
			break
		}
	}
	if !hasMarker {
		return contentLF
	}
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if !isMarkerLine(line) {
			kept = append(kept, line)
		}
	}
	return strings.Join(kept, "\n")
}

// ---------------------------------------------------------------------------
// Encoding decode
// ---------------------------------------------------------------------------

// DecodeSystem decodes a system hosts file without replacement characters.
func DecodeSystem(data []byte) (string, error) {
	if bytes.HasPrefix(data, []byte{0xff, 0xfe, 0x00, 0x00}) ||
		bytes.HasPrefix(data, []byte{0x00, 0x00, 0xfe, 0xff}) {
		return "", errors.New("UTF-32 hosts files are not supported")
	}
	if bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}) {
		little := data[0] == 0xff
		body := data[2:]
		if len(body)%2 != 0 {
			return "", errors.New("incomplete UTF-16 hosts file")
		}
		units := make([]uint16, 0, len(body)/2)
		for i := 0; i < len(body); i += 2 {
			if little {
				units = append(units, uint16(body[i])|uint16(body[i+1])<<8)
			} else {
				units = append(units, uint16(body[i])<<8|uint16(body[i+1]))
			}
		}
		text, err := decodeUTF16Strict(units)
		if err != nil {
			return "", err
		}
		if err := ValidateSystemText(text); err != nil {
			return "", err
		}
		return text, nil
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", errors.New("hosts file contains NUL bytes")
	}
	if utf8.Valid(data) {
		text := string(data)
		if err := ValidateSystemText(text); err != nil {
			return "", err
		}
		return text, nil
	}
	if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		return "", errors.New("invalid UTF-8 hosts file (BOM present)")
	}
	text, err := decodeLegacyEncoding(data)
	if err != nil {
		return "", err
	}
	if err := ValidateSystemText(text); err != nil {
		return "", err
	}
	return text, nil
}

func decodeUTF16Strict(units []uint16) (string, error) {
	runes := make([]rune, 0, len(units))
	for i := 0; i < len(units); i++ {
		r := rune(units[i])
		switch {
		case r >= 0xd800 && r <= 0xdbff:
			if i+1 >= len(units) {
				return "", fmt.Errorf("unpaired high surrogate at unit %d", i)
			}
			low := rune(units[i+1])
			if low < 0xdc00 || low > 0xdfff {
				return "", fmt.Errorf("unpaired high surrogate at unit %d", i)
			}
			runes = append(runes, utf16.DecodeRune(r, low))
			i++
		case r >= 0xdc00 && r <= 0xdfff:
			return "", fmt.Errorf("unpaired low surrogate at unit %d", i)
		default:
			runes = append(runes, r)
		}
	}
	return string(runes), nil
}

// ---------------------------------------------------------------------------
// System hosts path + elevation
// ---------------------------------------------------------------------------

// SystemHostsPath is /etc/hosts on macOS/Linux and the System32 hosts file on
// Windows (resolved from the real Windows directory).
func SystemHostsPath() (string, error) {
	if runtime.GOOS != "windows" {
		return "/etc/hosts", nil
	}
	dir := os.Getenv("SystemRoot")
	if dir == "" {
		dir = `C:\Windows`
	}
	return filepath.Join(dir, "System32", "drivers", "etc", "hosts"), nil
}

// ---------------------------------------------------------------------------
// Apply / restore
// ---------------------------------------------------------------------------

var systemWriteLock sync.Mutex

// ApplyOutcome is the result of one apply.
type ApplyOutcome struct {
	NewContent string
	Unchanged  bool
}

// Apply writes aggregatedContent to the real system hosts file.
func Apply(aggregatedContent, writeMode, backupDir string) (ApplyOutcome, error) {
	systemWriteLock.Lock()
	defer systemWriteLock.Unlock()
	target, err := SystemHostsPath()
	if err != nil {
		return ApplyOutcome{}, err
	}
	return applyAt(target, aggregatedContent, writeMode, backupDir)
}

// ApplyAt is Apply against an explicit target (tests, sandbox).
func ApplyAt(target, aggregatedContent, writeMode, backupDir string) (ApplyOutcome, error) {
	systemWriteLock.Lock()
	defer systemWriteLock.Unlock()
	return applyAt(target, aggregatedContent, writeMode, backupDir)
}

func applyAt(target, aggregatedContent, writeMode, backupDir string) (ApplyOutcome, error) {
	if err := ValidateSystemText(aggregatedContent); err != nil {
		return ApplyOutcome{}, fmt.Errorf("invalid hosts content: %w", err)
	}
	contentLF := Normalize(aggregatedContent)

	previousBytes, err := readSystemHostsBytes(target)
	if err != nil {
		return ApplyOutcome{}, err
	}
	previousRaw, err := DecodeSystem(previousBytes)
	if err != nil {
		return ApplyOutcome{}, fmt.Errorf("read %s: %w", target, err)
	}
	previousLF := NormalizeLineEndings(previousRaw)

	var finalContentLF string
	if writeMode == "append" {
		finalContentLF = MakeAppendContent(Normalize(previousLF), contentLF)
	} else {
		finalContentLF = contentLF
	}
	diskContent := RestoreLineEndings(finalContentLF)
	diskBytes := []byte(diskContent)

	outcome := ApplyOutcome{NewContent: finalContentLF}
	if bytes.Equal(previousBytes, diskBytes) {
		outcome.Unchanged = true
		return outcome, nil
	}

	// Persist an exact snapshot before converting a legacy/UTF-16 file.
	if !bytes.Equal(previousBytes, []byte(previousRaw)) {
		if err := backupBeforeConversion(backupDir, previousBytes); err != nil {
			return ApplyOutcome{}, err
		}
	}

	err = os.WriteFile(target, diskBytes, 0o644)
	if err != nil {
		if isPermissionDenied(err) {
			err = writePrivileged(target, diskBytes)
		}
		if err != nil {
			return ApplyOutcome{}, fmt.Errorf("write %s: %w", target, err)
		}
	}
	return outcome, nil
}

// SystemHostsMatches reports whether the current on-disk bytes are exactly what
// we last applied.
func SystemHostsMatches(expected string, snapshot []byte) bool {
	target, err := SystemHostsPath()
	if err != nil {
		return false
	}
	return SystemHostsMatchesAt(target, expected, snapshot)
}

// SystemHostsMatchesAt is SystemHostsMatches against an explicit file.
func SystemHostsMatchesAt(target, expected string, snapshot []byte) bool {
	systemWriteLock.Lock()
	defer systemWriteLock.Unlock()
	current, err := readSystemHostsBytes(target)
	if err != nil {
		return false
	}
	return hostsBytesMatch(current, expected, snapshot)
}

func hostsBytesMatch(current []byte, expected string, snapshot []byte) bool {
	if snapshot != nil {
		return bytes.Equal(current, snapshot)
	}
	return bytes.Equal(current, []byte(RestoreLineEndings(NormalizeLineEndings(expected))))
}

// ReadSystemHosts decodes the current system hosts file as LF text.
func ReadSystemHosts() (string, error) {
	target, err := SystemHostsPath()
	if err != nil {
		return "", err
	}
	return ReadSystemHostsAt(target)
}

// ReadSystemHostsAt decodes an explicit hosts file.
func ReadSystemHostsAt(target string) (string, error) {
	b, err := readSystemHostsBytes(target)
	if err != nil {
		return "", err
	}
	text, err := DecodeSystem(b)
	if err != nil {
		return "", err
	}
	return NormalizeLineEndings(text), nil
}

func readSystemHostsBytes(target string) ([]byte, error) {
	b, err := os.ReadFile(target)
	if errors.Is(err, os.ErrNotExist) {
		return []byte{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", target, err)
	}
	return b, nil
}

func backupBeforeConversion(dir string, data []byte) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create backup dir: %w", err)
	}
	name := fmt.Sprintf("hosts-before-utf8-%d-%d.bin", time.Now().UnixNano(), os.Getpid())
	path := filepath.Join(dir, name)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("backup hosts before encoding conversion %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("backup hosts before encoding conversion %s: %w", path, err)
	}
	return nil
}

func isPermissionDenied(err error) bool {
	if errors.Is(err, os.ErrPermission) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "access is denied") ||
		strings.Contains(msg, "permission denied") ||
		strings.Contains(msg, "operation not permitted")
}

// writePrivileged falls back to OS-native elevation: osascript (macOS),
// pkexec (Linux) or an elevated copy via PowerShell (Windows). We never collect
// a password ourselves.
func writePrivileged(target string, content []byte) error {
	canonical, err := SystemHostsPath()
	if err != nil {
		return err
	}
	if filepath.Clean(target) != filepath.Clean(canonical) {
		return fmt.Errorf("refusing to elevate write to non-hosts target: %s", target)
	}

	// Preferred: the cached-authorization path (macOS), which asks for the
	// password once per app run and is silent afterwards. Unavailable paths
	// fall through to the OS-native prompt below.
	if err := elevateSystemWrite(target, content); err == nil {
		return verifyHostsWrite(target, content)
	} else if errors.Is(err, errElevationCancelled) {
		return fmt.Errorf("写入系统 hosts 失败（需要管理员授权）：已取消授权")
	} else if !errors.Is(err, errElevationUnavailable) {
		return err
	}

	// Fallback: one OS-native elevation invocation per write.
	src, err := stageHostsTemp(content)
	if err != nil {
		return err
	}
	defer removeFileQuiet(src)

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		// One elevated shell does the copy AND the DNS flush, so the user sees a
		// single authorization prompt instead of two osascript requests.
		shell := "cp -f " + shellQuote(src) + " " + shellQuote(target) +
			" && dscacheutil -flushcache && killall -HUP mDNSResponder"
		script := `do shell script "` + appleScriptQuote(shell) + `" with administrator privileges`
		cmd = exec.Command("osascript", "-e", script)
	case "windows":
		script := "Copy-Item -LiteralPath " + psQuote(src) + " -Destination " + psQuote(target) + " -Force"
		cmd = exec.Command("powershell", "-NoProfile", "-Command",
			"Start-Process powershell -Verb RunAs -Wait -ArgumentList '-NoProfile','-Command',"+psQuote(script))
	default:
		cmd = exec.Command("pkexec", "/bin/cp", "-f", src, target)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(out.String())
		if strings.Contains(detail, "-128") {
			detail = "已取消授权（-128）"
		}
		if detail == "" {
			detail = err.Error()
		}
		return fmt.Errorf("写入系统 hosts 失败（需要管理员授权）：%s", detail)
	}
	return verifyHostsWrite(target, content)
}

// verifyHostsWrite confirms the on-disk bytes are exactly what we wrote.
func verifyHostsWrite(target string, content []byte) error {
	got, err := os.ReadFile(target)
	if err != nil {
		return fmt.Errorf("verify privileged write: %w", err)
	}
	if !bytes.Equal(got, content) {
		return errors.New("privileged hosts write did not take effect")
	}
	return nil
}

// stageHostsTemp writes content to a private temp file for the elevation
// helper to copy into place, and returns its path.
func stageHostsTemp(content []byte) (string, error) {
	src := filepath.Join(os.TempDir(), fmt.Sprintf("swh_apply_%d_%d.hosts", os.Getpid(), time.Now().UnixNano()))
	if err := os.WriteFile(src, content, 0o600); err != nil {
		return "", fmt.Errorf("stage temp file: %w", err)
	}
	return src, nil
}

// removeFileQuiet removes path, ignoring errors (temp files only).
func removeFileQuiet(path string) { _ = os.Remove(path) }

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func appleScriptQuote(s string) string {
	return strings.ReplaceAll(s, `"`, `\"`)
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// flushDNSCache is a no-op now: the macOS DNS-cache flush is folded into
// writePrivileged's single elevated shell command, so a write needs only one
// authorization prompt instead of two. Kept so existing callers compile.
func flushDNSCache(target string) {}

func decodeLegacyEncoding(data []byte) (string, error) {
	return "", fmt.Errorf("invalid UTF-8 hosts file: non-UTF-8 encodings are only decoded on Windows (%d bytes)", len(data))
}
