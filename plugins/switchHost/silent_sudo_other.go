//go:build !darwin

package switchHost

import "errors"

// The password-free helper exists only on macOS; elsewhere the OS-native
// elevation path (pkexec / UAC) is used.
var errSilentUnsupported = errors.New("silent helper is macOS only")

func silentHelperInstalled() bool               { return false }
func installSilentHelper() error                { return errSilentUnsupported }
func uninstallSilentHelper() error              { return errSilentUnsupported }
func applyViaSilentHelper(string, []byte) error { return errElevationUnavailable }
