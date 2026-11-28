//go:build !darwin

package switchHost

import "errors"

// The password-free helper exists only on macOS; elsewhere the OS-native
// elevation path (pkexec / UAC) is used.
var errSilentUnsupported = errors.New("silent helper is macOS only")

// silentSudoAvailable tells whether this platform has the password-free
// helper at all: the settings row that installs it is macOS only.
const silentSudoAvailable = false

// The two paths name files the helper writes on macOS; empty here, so that the
// settings code that mentions them still compiles where there is no helper.
const silentHelperPath = ""

func silentSudoersPath() string                 { return "" }
func silentHelperInstalled() bool               { return false }
func installSilentHelper() error                { return errSilentUnsupported }
func uninstallSilentHelper() error              { return errSilentUnsupported }
func applyViaSilentHelper(string, []byte) error { return errElevationUnavailable }
