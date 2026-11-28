package switchHost

import (
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"strings"

	"github.com/egoist/mygo"
)

// MaxRemoteBytes caps a remote entry body to 8 MiB.
const MaxRemoteBytes = 8 << 20

// openStoreAt opens the v5 store rooted at root.
func openStoreAt(root string) (*Store, error) { return OpenStore(root) }

func fetchURL(client *http.Client, url string) (string, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxRemoteBytes+1))
	if err != nil {
		return "", err
	}
	if len(body) > MaxRemoteBytes {
		return "", fmt.Errorf("response exceeds %d bytes", MaxRemoteBytes)
	}
	return string(body), nil
}

func runShellCommand(script string) error {
	script = strings.TrimSpace(script)
	if script == "" {
		return nil
	}
	return exec.Command("sh", "-c", script).Run()
}

// lastComponent / dirOf 等小工具。

// ensure the mygo import is used even if dialogs move.
var _ = mygo.Dialog
