package gfx

// Minimal shim of the key types internal/term needs.
type Key int
type Modifiers uint8

const (
	ModifierShift   Modifiers = 1
	ModifierControl Modifiers = 2
	ModifierAlt     Modifiers = 4
	ModifierMeta    Modifiers = 8
)

const (
	KeyUnknown Key = iota
	KeySpace
	KeyEnter
	KeyEscape
	KeyBackspace
	KeyTab
	KeyDelete
	KeyInsert
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
	KeyLeft
	KeyRight
	KeyUp
	KeyDown
	KeyA
	KeyB
	KeyC
	KeyD
	KeyE
	KeyF
	KeyG
	KeyH
	KeyI
	KeyJ
	KeyK
	KeyL
	KeyM
	KeyN
	KeyO
	KeyP
	KeyQ
	KeyR
	KeyS
	KeyT
	KeyU
	KeyV
	KeyW
	KeyX
	KeyY
	KeyZ
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12
	KeyShiftLeft
	KeyShiftRight
	KeyControlLeft
	KeyControlRight
	KeyAltLeft
	KeyAltRight
	KeyMetaLeft
	KeyMetaRight
	KeyCapsLock
	KeyNumLock
)

type KeyEvent struct {
	Win32     Win32
	Key       Key
	Modifiers Modifiers
	Text      string
	Typed     string
	Release   bool
	Repeat    bool
}

// Win32 is the console identity a key carries on Windows.
type Win32 struct {
	VirtualKey   uint16
	ScanCode     uint16
	Unicode      uint16
	ControlState uint32
	Repeat       uint16
}

// IsModifier reports whether k is a modifier key.
func (k Key) IsModifier() bool {
	switch k {
	case KeyShiftLeft, KeyShiftRight, KeyControlLeft, KeyControlRight,
		KeyAltLeft, KeyAltRight, KeyMetaLeft, KeyMetaRight, KeyCapsLock, KeyNumLock:
		return true
	}
	return false
}
