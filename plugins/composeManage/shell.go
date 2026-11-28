package composeManage

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// shellProc is a long-lived interactive shell for one project, run in the
// compose file's folder. Its output streams into the project's 命令 transcript,
// so a session keeps its working directory and environment across commands.
type shellProc struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	in   io.WriteCloser
	done chan struct{}
}

// shellsMx guards the shells map (only touched from the UI thread plus the
// output goroutines that never touch the map).
func (m *ComposeManage) shellFor(p *Project) *shellProc {
	return m.shells[p.ID]
}

// startShell launches the interactive shell for a project if it is not already
// running, in the compose folder.
func (m *ComposeManage) startShell(p *Project) {
	if m.opts.NoDocker {
		return // tests / no-docker: no real shell
	}
	if sp := m.shells[p.ID]; sp != nil && !sp.exited() {
		return
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	cmd := exec.Command(shell, "-i")
	cmd.Dir = p.Dir()
	cmd.Env = append(os.Environ(), "TERM=dumb", "PS1=$ ")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		m.appendCmd(p, "无法创建 shell："+err.Error(), true)
		return
	}
	stdout, _ := cmd.StdoutPipe()
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		m.appendCmd(p, "shell 启动失败："+err.Error(), true)
		return
	}
	sp := &shellProc{cmd: cmd, in: stdin, done: make(chan struct{})}
	m.shells[p.ID] = sp
	m.appendCmd(p, "["+shell+" 会话已启动，目录："+p.Dir()+"]", false)
	go m.pump(p, stdout)
	go m.pump(p, stderr)
	go func() {
		_ = cmd.Wait()
		close(sp.done)
		m.appendCmd(p, "[shell 已退出]", false)
		m.invalidate()
	}()
}

// pump reads a shell stream line by line into the transcript.
func (m *ComposeManage) pump(p *Project, r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "" {
			continue
		}
		m.appendCmd(p, line, false)
		m.throttledInvalidate()
	}
}

// runInShell types a command line into the project's shell (starting it if
// needed). This is a real session shell, not a fresh process per command.
func (m *ComposeManage) runInShell(p *Project, line string) {
	if m.opts.NoDocker {
		m.appendCmd(p, "$ "+line, false)
		m.appendCmd(p, "✔ （模拟）", false)
		m.invalidate()
		return
	}
	m.startShell(p)
	sp := m.shells[p.ID]
	if sp == nil {
		return
	}
	m.appendCmd(p, "$ "+line, false)
	sp.mu.Lock()
	_, _ = io.WriteString(sp.in, line+"\n")
	sp.mu.Unlock()
	m.invalidate()
}

func (sp *shellProc) exited() bool {
	select {
	case <-sp.done:
		return true
	default:
		return false
	}
}

// appendCmd appends a line to the project's 命令 transcript.
func (m *ComposeManage) appendCmd(p *Project, text string, isErr bool) {
	m.cmdMu.Lock()
	p.CmdLog = append(p.CmdLog, LogLine{At: stamp(), Text: text, Error: isErr})
	if len(p.CmdLog) > 4000 {
		p.CmdLog = p.CmdLog[len(p.CmdLog)-4000:]
	}
	m.cmdMu.Unlock()
}

// throttledInvalidate asks for a redraw at most ~10 times a second, so a chatty
// shell does not spin the UI.
func (m *ComposeManage) throttledInvalidate() {
	now := time.Now()
	if now.Sub(m.lastInvalidate) > 100*time.Millisecond {
		m.lastInvalidate = now
		m.invalidate()
	}
}

// termSinkState holds the terminal's hidden input: typed characters land in
// buf, forwarded to the PTY and cleared each frame.
type termSinkState struct {
	buf         string
	hasFocus    bool
	focusReq    bool
	focusedOnce bool
}
