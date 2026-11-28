//go:build darwin

package switchHost

// Password-free applies on macOS via a one-time installed helper.
//
// The system's AuthorizationExecuteWithPrivileges path is unusable on macOS 15
// (it returns -60031 even for /bin/echo), and a signed SMAppService daemon
// needs a Developer ID. So the plugin installs, with ONE authorization prompt:
//
//	/usr/local/bin/switchhosts-apply   root:wheel 0755
//	/etc/sudoers.d/switchhosts-<user>  root:wheel 0440
//	    <user> ALL=(root) NOPASSWD: /usr/local/bin/switchhosts-apply
//
// After that `sudo -n /usr/local/bin/switchhosts-apply <staged>` applies hosts
// with no prompt at all. The wrapper is the security boundary (sudoers does not
// restrict arguments): it accepts one regular file inside the caller's
// 0700 staging directory and only writes /etc/hosts.

import (
	"bytes"
	_ "embed"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"
)

//go:embed assets/switchhosts-apply.sh
var silentHelperScript []byte

// silentSudoAvailable tells whether this platform has the password-free
// helper at all.
const silentSudoAvailable = true

const silentHelperPath = "/usr/local/bin/switchhosts-apply"

// silentSudoPath is absolute so a GUI app's minimal PATH cannot hide sudo.
const silentSudoPath = "/usr/bin/sudo"

// silentUserName is the login name the sudoers rule is written for.
func silentUserName() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	if v := os.Getenv("USER"); v != "" {
		return v
	}
	return "root"
}

// silentSudoersPath is the drop-in file the rule lives in.
func silentSudoersPath() string {
	return "/etc/sudoers.d/switchhosts-" + silentUserName()
}

// silentSudoersText is the exact rule installed.
func silentSudoersText() string {
	return "# Installed by the Switch Hosts toolBox plugin: apply a staged hosts\n" +
		"# file without a password prompt. Only the wrapper below is allowed, and\n" +
		"# the wrapper validates its input. Remove this file to revoke.\n" +
		silentUserName() + " ALL=(root) NOPASSWD: " + silentHelperPath + "\n"
}

// silentStagingDir is the caller-owned staging directory the wrapper trusts.
// It must be the literal /tmp path (NOT os.TempDir(), which on macOS is the
// per-user /var/folders/.../T/): the wrapper only accepts files under
// /tmp/switchhosts-<uid>.
func silentStagingDir() string {
	return fmt.Sprintf("/tmp/switchhosts-%d", os.Getuid())
}

// silentHelperInstalled reports whether the wrapper is present and sudo lets
// this user run it without a password.
func silentHelperInstalled() bool {
	st, err := os.Stat(silentHelperPath)
	if err != nil || st.IsDir() {
		return false
	}
	if st.Mode().Perm()&0o111 == 0 {
		return false
	}
	// sudo -n -l <cmd> exits 0 only when the command may run password-free.
	return exec.Command(silentSudoPath, "-n", "-l", silentHelperPath).Run() == nil
}

// installSilentHelper installs the wrapper and the sudoers rule behind a single
// authorization prompt. It validates the sudoers file with `visudo -cf` before
// installing it, so a typo can never lock the user out of sudo.
func installSilentHelper() error {
	staging := silentStagingDir()
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return fmt.Errorf("create staging dir: %w", err)
	}
	scriptTmp := filepath.Join(os.TempDir(), fmt.Sprintf("swh_install_%d.sh", os.Getpid()))
	sudoersTmp := filepath.Join(os.TempDir(), fmt.Sprintf("swh_sudoers_%d", os.Getpid()))
	if err := os.WriteFile(scriptTmp, silentHelperScript, 0o600); err != nil {
		return err
	}
	if err := os.WriteFile(sudoersTmp, []byte(silentSudoersText()), 0o600); err != nil {
		return err
	}
	defer os.Remove(scriptTmp)
	defer os.Remove(sudoersTmp)

	sh := strings.Join([]string{
		"mkdir -p /usr/local/bin && chown root:wheel /usr/local/bin",
		"install -m 0755 -o root -g wheel " + shellQuote(scriptTmp) + " " + shellQuote(silentHelperPath),
		// Validate before installing: a broken sudoers file can disable sudo.
		"visudo -cf " + shellQuote(sudoersTmp),
		"install -m 0440 -o root -g wheel " + shellQuote(sudoersTmp) + " " + shellQuote(silentSudoersPath()),
	}, " && ")
	script := `do shell script "` + appleScriptQuote(sh) + `" with administrator privileges`
	var out bytes.Buffer
	cmd := exec.Command("osascript", "-e", script)
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(out.String())
		if strings.Contains(detail, "-128") {
			detail = "已取消授权（-128）"
		}
		return fmt.Errorf("安装免密规则失败：%s", detail)
	}
	return nil
}

// uninstallSilentHelper removes both files, behind one authorization prompt.
func uninstallSilentHelper() error {
	sh := "rm -f " + shellQuote(silentHelperPath) + " " + shellQuote(silentSudoersPath())
	script := `do shell script "` + appleScriptQuote(sh) + `" with administrator privileges`
	var out bytes.Buffer
	cmd := exec.Command("osascript", "-e", script)
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(out.String())
		if strings.Contains(detail, "-128") {
			detail = "已取消授权（-128）"
		}
		return fmt.Errorf("移除免密规则失败：%s", detail)
	}
	return nil
}

// applyViaSilentHelper writes content with no prompt. It returns
// errElevationUnavailable when the helper is absent, so the caller can fall
// back to a prompted write.
func applyViaSilentHelper(target string, content []byte) error {
	if !silentHelperInstalled() {
		return errElevationUnavailable
	}
	staging := silentStagingDir()
	if err := os.MkdirAll(staging, 0o700); err != nil {
		hintElevation("免密写入失败：无法创建暂存目录 " + staging + "：" + err.Error())
		return errElevationUnavailable
	}
	// One staging file per apply, named *.hosts as the wrapper requires.
	src := filepath.Join(staging, fmt.Sprintf("apply-%d.hosts", os.Getpid()))
	if err := os.WriteFile(src, content, 0o600); err != nil {
		hintElevation("免密写入失败：无法写入暂存文件：" + err.Error())
		return errElevationUnavailable
	}
	defer os.Remove(src)

	var out bytes.Buffer
	cmd := exec.Command(silentSudoPath, "-n", silentHelperPath, src)
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(out.String())
		hintElevation("免密写入未生效，已回退为密码授权：" + firstLine(detail))
		return fmt.Errorf("%w: silent apply failed: %s", errElevationUnavailable, detail)
	}
	_ = target
	return nil
}
