//go:build !darwin

package switchHost

import "errors"

// errElevationUnavailable on non-darwin platforms: the cached-authorization
// path only exists for macOS, so callers use pkexec / UAC instead.
var errElevationUnavailable = errors.New("cached authorization unavailable on this platform")

// errElevationCancelled is unused off macOS but kept for the shared error
// handling in hosts.go.
var errElevationCancelled = errors.New("authorization cancelled")

// elevateSystemWrite reports that the cached-authorization path does not exist
// here, so hosts.go uses pkexec (Linux) or an elevated PowerShell (Windows).
func elevateSystemWrite(target string, content []byte) error {
	return errElevationUnavailable
}
