//go:build darwin

package switchHost

import (
	"testing"
	"unsafe"
)

// TestSecurityBindings verifies Security.framework binds and the C struct
// layout matches (32-byte AuthorizationItem, 16-byte AuthorizationRights). It
// never prompts: AuthorizationCreate is called with interaction disabled, which
// must return a sane OSStatus (errAuthorizationInteractionNotAllowed, -60008)
// rather than crashing on a bad ABI.
func TestSecurityBindings(t *testing.T) {
	if got, want := unsafe.Sizeof(authItem{}), uintptr(32); got != want {
		t.Fatalf("AuthorizationItem size = %d, want %d", got, want)
	}
	if got, want := unsafe.Sizeof(authRights{}), uintptr(16); got != want {
		t.Fatalf("AuthorizationRights size = %d, want %d", got, want)
	}
	if err := loadSecurity(); err != nil {
		t.Fatalf("bind Security.framework: %v", err)
	}
	item := authItem{name: unsafe.Pointer(&rightName[0])}
	rights := authRights{count: 1, items: unsafe.Pointer(&item)}
	var ref unsafe.Pointer
	// flags = 0: no interaction, no extend. Must fail cleanly, not prompt.
	status := authNew(unsafe.Pointer(&rights), nil, 0, &ref)
	if status == authorizationSuccess {
		// Unexpected: a cached system credential existed. Free it and pass.
		authFree(ref, 0)
		t.Log("AuthorizationCreate succeeded without interaction (cached credential present)")
		return
	}
	const errAuthorizationInteractionNotAllowed = -60008
	if status != errAuthorizationInteractionNotAllowed && status != authorizationDenied {
		t.Fatalf("unexpected OSStatus %d from AuthorizationCreate", status)
	}
	t.Logf("AuthorizationCreate without interaction returned %d as expected", status)
}
