//go:build darwin

package switchHost

// macOS privileged writes with a process-lifetime cached AuthorizationRef.
//
// This mirrors oldj/SwitchHosts' src-tauri/src/hosts_apply/elevation.rs: instead
// of spawning `osascript` for every write (which asks for a password each time),
// we call Security.framework directly.
//
//  1. AuthorizationCreate with system.privilege.admin shows the OS password
//     dialog ONCE.
//  2. The AuthorizationRef is cached for the life of the process.
//  3. AuthorizationExecuteWithPrivileges runs /bin/cp and /bin/chmod as root
//     using that cached ref; later writes (and the DNS flush) never prompt
//     again until the app exits.
//
// Security.framework is bound through purego (no cgo), so the plugin keeps the
// project's "pure Go, no cgo" build.

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// errElevationUnavailable means AEWP could not be used at all (framework or
// symbol missing, unexpected OSStatus), so the caller should fall back to the
// osascript path.
var errElevationUnavailable = errors.New("macOS AuthorizationExecuteWithPrivileges unavailable")

// errElevationCancelled means the user dismissed the authorization dialog.
var errElevationCancelled = errors.New("已取消管理员授权")

const (
	authorizationSuccess  = 0
	authorizationCanceled = -60006
	authorizationDenied   = -60005
	authorizationInvalid  = -60002

	kAuthorizationFlagInteractionAllowed = 1 << 0
	kAuthorizationFlagExtendRights       = 1 << 1
	kAuthorizationFlagPreAuthorize       = 1 << 4
)

// authItem mirrors C AuthorizationItem; the explicit pad keeps the layout at
// 32 bytes on darwin arm64 (pointer, size_t, pointer, UInt32 + 4 padding).
type authItem struct {
	name        unsafe.Pointer
	valueLength uintptr
	value       unsafe.Pointer
	flags       uint32
	_pad        uint32
}

// authRights mirrors C AuthorizationRights (UInt32 + 4 padding, then a pointer).
type authRights struct {
	count uint32
	_pad  uint32
	items unsafe.Pointer
}

var (
	secOnce   sync.Once
	secErr    error
	authNew   func(rights unsafe.Pointer, environment unsafe.Pointer, flags uint32, out *unsafe.Pointer) int32
	authFree  func(auth unsafe.Pointer, flags uint32) int32
	authExecP func(auth unsafe.Pointer, tool unsafe.Pointer, options uint32, args unsafe.Pointer, pipeOut unsafe.Pointer) int32
	libcFgetc func(f unsafe.Pointer) int32
	libcClose func(f unsafe.Pointer) int32
	libcWait  func(pid int32, status *int32, options int32) int32

	authMu     sync.Mutex // serialises use/invalidation of the cached ref
	cachedAuth unsafe.Pointer
)

// loadSecurity binds Security.framework and libc once.
func loadSecurity() error {
	secOnce.Do(func() {
		sec, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			secErr = fmt.Errorf("%w: dlopen Security: %v", errElevationUnavailable, err)
			return
		}
		libc, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			secErr = fmt.Errorf("%w: dlopen libSystem: %v", errElevationUnavailable, err)
			return
		}
		purego.RegisterLibFunc(&authNew, sec, "AuthorizationCreate")
		purego.RegisterLibFunc(&authFree, sec, "AuthorizationFree")
		purego.RegisterLibFunc(&authExecP, sec, "AuthorizationExecuteWithPrivileges")
		purego.RegisterLibFunc(&libcFgetc, libc, "fgetc")
		purego.RegisterLibFunc(&libcClose, libc, "fclose")
		purego.RegisterLibFunc(&libcWait, libc, "waitpid")
	})
	return secErr
}

// rightName is the C string for system.privilege.admin, kept alive for the
// framework call.
var rightName = append([]byte("system.privilege.admin"), 0)

// getAuth returns the cached AuthorizationRef, creating it (one OS password
// prompt) the first time. Callers must hold authMu.
func getAuth() (unsafe.Pointer, error) {
	if cachedAuth != nil {
		return cachedAuth, nil
	}
	item := authItem{name: unsafe.Pointer(&rightName[0])}
	rights := authRights{count: 1, items: unsafe.Pointer(&item)}
	flags := uint32(kAuthorizationFlagInteractionAllowed |
		kAuthorizationFlagExtendRights |
		kAuthorizationFlagPreAuthorize)

	var ref unsafe.Pointer
	status := authNew(unsafe.Pointer(&rights), nil, flags, &ref)
	switch status {
	case authorizationSuccess:
		cachedAuth = ref
		runtime.KeepAlive(item)
		return ref, nil
	case authorizationCanceled, authorizationDenied:
		return nil, errElevationCancelled
	case authorizationInvalid:
		return nil, fmt.Errorf("%w: AuthorizationCreate returned %d", errElevationUnavailable, status)
	default:
		return nil, fmt.Errorf("%w: AuthorizationCreate returned %d", errElevationUnavailable, status)
	}
}

// runPrivileged executes tool with args as root through the cached ref.
//
// execve(2) needs the program name as argv[0]; AuthorizationExecuteWithPrivileges
// passes the array through as-is, so the tool path is put there. Without it the
// framework returns errAuthorizationToolExecuteFailure (-60031).
func runPrivileged(auth unsafe.Pointer, tool string, args []string) error {
	// One backing allocation holds every C string, so they all outlive the call.
	arena := make([]byte, 0, len(tool)*2+64)
	offsets := make([]int, 0, len(args)+1)

	add := func(s string) int {
		off := len(arena)
		arena = append(arena, s...)
		arena = append(arena, 0)
		return off
	}
	offsets = append(offsets, add(tool)) // argv[0]
	for _, a := range args {
		offsets = append(offsets, add(a))
	}
	argv := make([]uintptr, 0, len(offsets)+1)
	for _, off := range offsets {
		argv = append(argv, uintptr(unsafe.Pointer(&arena[off])))
	}
	argv = append(argv, 0) // NULL terminator

	var pipe unsafe.Pointer
	status := authExecP(auth, unsafe.Pointer(&arena[offsets[0]]), 0,
		unsafe.Pointer(&argv[0]), unsafe.Pointer(&pipe))
	if status != authorizationSuccess {
		if status == authorizationCanceled {
			return errElevationCancelled
		}
		return fmt.Errorf("%w: AuthorizationExecuteWithPrivileges(%s) returned %d", errElevationUnavailable, tool, status)
	}
	// Drain the child's stdout until EOF, then reap it.
	if pipe != nil {
		for libcFgetc(pipe) >= 0 {
		}
		libcClose(pipe)
	}
	var st int32
	libcWait(-1, &st, 0)
	runtime.KeepAlive(arena)
	runtime.KeepAlive(argv)
	return nil
}

// elevateWriteDarwin writes content to target as root using the cached
// authorization: the first call prompts once, later calls are silent.
func elevateWriteDarwin(target string, content []byte) error {
	if err := loadSecurity(); err != nil {
		return err
	}
	authMu.Lock()
	defer authMu.Unlock()
	auth, err := getAuth()
	if err != nil {
		return err
	}
	// Stage the content outside any privileged path, then cp it into place.
	src, err := stageHostsTemp(content)
	if err != nil {
		return err
	}
	defer removeFileQuiet(src)
	if err := runPrivileged(auth, "/bin/cp", []string{"-f", src, target}); err != nil {
		return err
	}
	// Match /etc/hosts' usual mode; failure here is not fatal (cp kept it).
	if err := runPrivileged(auth, "/bin/chmod", []string{"644", target}); err != nil {
		return err
	}
	return nil
}

// flushDNSDarwin invalidates the resolver cache through the same cached auth,
// so it costs no extra password prompt.
func flushDNSDarwin() error {
	if err := loadSecurity(); err != nil {
		return err
	}
	authMu.Lock()
	defer authMu.Unlock()
	auth, err := getAuth()
	if err != nil {
		return err
	}
	if err := runPrivileged(auth, "/usr/bin/dscacheutil", []string{"-flushcache"}); err != nil {
		return err
	}
	return runPrivileged(auth, "/usr/bin/killall", []string{"-HUP", "mDNSResponder"})
}

// elevateSystemWrite is the platform hook hosts.go calls first.
//
// Order:
//  1. the installed password-free helper (`sudo -n` on the narrow wrapper) —
//     silent, the normal case;
//  2. AuthorizationExecuteWithPrivileges with a cached ref — only when
//     SWH_USE_AEWP=1, because macOS 15 answers -60031 for any tool, and
//     AuthorizationCreate would prompt before failing;
//  3. errElevationUnavailable, so hosts.go falls back to one osascript prompt.
func elevateSystemWrite(target string, content []byte) error {
	if err := applyViaSilentHelper(target, content); err == nil {
		return nil
	} else if !errors.Is(err, errElevationUnavailable) {
		return err
	}

	if os.Getenv("SWH_USE_AEWP") == "1" {
		if err := elevateWriteDarwin(target, content); err == nil {
			_ = flushDNSDarwin() // the write is done; a failed flush is not fatal
			return nil
		} else if errors.Is(err, errElevationCancelled) {
			return err
		}
	}
	return errElevationUnavailable
}
