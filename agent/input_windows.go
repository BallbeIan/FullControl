package main

import (
	"errors"
	"fmt"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	procSendInput = user32.NewProc("SendInput")
	procVkKeyScan = user32.NewProc("VkKeyScanW")
)

const (
	inputMouse    = 0
	inputKeyboard = 1

	mouseMove        = 0x0001
	mouseLeftDown    = 0x0002
	mouseLeftUp      = 0x0004
	mouseRightDown   = 0x0008
	mouseRightUp     = 0x0010
	mouseMiddleDown  = 0x0020
	mouseMiddleUp    = 0x0040
	mouseWheel       = 0x0800
	mouseAbsolute    = 0x8000
	keyExtended      = 0x0001
	keyUp            = 0x0002
	keyUnicode       = 0x0004
	absoluteMax      = 65535
	scrollNotch      = 120
	keyHold          = 15 * time.Millisecond
	doubleClickPause = 60 * time.Millisecond
)

// The Windows INPUT structure on 64-bit Windows is 40 bytes: a type, padding, then a union of mouse and keyboard
// records. These two layouts are the union's two cases, padded to the full size.
type mouseInput struct {
	typ       uint32
	_         uint32
	dx, dy    int32
	mouseData uint32
	flags     uint32
	time      uint32
	_         uint32
	extraInfo uintptr
}

type keyInput struct {
	typ       uint32
	_         uint32
	vk        uint16
	scan      uint16
	flags     uint32
	time      uint32
	_         uint32
	extraInfo uintptr
	_         [8]byte
}

// Compile-time checks that both are exactly 40 bytes (this fails to build if the layout is ever wrong).
var (
	_ = [1]struct{}{}[unsafe.Sizeof(mouseInput{})-40]
	_ = [1]struct{}{}[unsafe.Sizeof(keyInput{})-40]
)

// virtual-key codes
var keyCodes = map[string]uint16{
	"enter": 0x0D, "esc": 0x1B, "backspace": 0x08, "tab": 0x09, "delete": 0x2E, "space": 0x20,
	"left": 0x25, "up": 0x26, "right": 0x27, "down": 0x28,
	"home": 0x24, "end": 0x23, "pageup": 0x21, "pagedown": 0x22,
	"win": 0x5B,
}

var modifierCodes = map[string]uint16{"ctrl": 0x11, "alt": 0x12, "shift": 0x10, "win": 0x5B}

// extendedKeys need the "extended" flag, or Windows treats them as the numeric keypad's versions.
var extendedKeys = map[uint16]bool{0x2E: true, 0x25: true, 0x26: true, 0x27: true, 0x28: true, 0x24: true, 0x23: true, 0x21: true, 0x22: true, 0x5B: true}

// osInput injects mouse and keyboard input with SendInput, into the signed-in user's session. Windows refuses
// input into windows running as administrator (and the lock screen) unless the agent is elevated too.
type osInput struct{}

func (osInput) Supported() bool { return true }

func send(in any) error {
	var size uintptr
	var ptr unsafe.Pointer
	switch v := in.(type) {
	case *mouseInput:
		size, ptr = unsafe.Sizeof(*v), unsafe.Pointer(v)
	case *keyInput:
		size, ptr = unsafe.Sizeof(*v), unsafe.Pointer(v)
	}
	if n, _, err := procSendInput.Call(1, uintptr(ptr), size); n == 0 {
		if errors.Is(err, syscall.Errno(0)) {
			err = errors.New("Windows refused the input (a window running as administrator, or the lock screen, is in front)")
		}
		return err
	}
	return nil
}

func mouse(flags uint32, x, y float64, data int32) error {
	in := &mouseInput{typ: inputMouse, flags: flags, mouseData: uint32(data)}
	if flags&mouseAbsolute != 0 {
		in.dx, in.dy = int32(x*absoluteMax), int32(y*absoluteMax)
	}
	return send(in)
}

func key(vk uint16, up bool) error {
	flags := uint32(0)
	if up {
		flags |= keyUp
	}
	if extendedKeys[vk] {
		flags |= keyExtended
	}
	return send(&keyInput{typ: inputKeyboard, vk: vk, flags: flags})
}

func unicodeKey(unit uint16, up bool) error {
	flags := uint32(keyUnicode)
	if up {
		flags |= keyUp
	}
	return send(&keyInput{typ: inputKeyboard, scan: unit, flags: flags})
}

func tap(vk uint16) error {
	if err := key(vk, false); err != nil {
		return err
	}
	time.Sleep(keyHold)
	return key(vk, true)
}

func (osInput) Do(e inputEvent) error {
	var result error
	if err := withInputDesktop(func() { result = doInput(e) }); err != nil {
		return err
	}
	return result
}

var (
	snapper   clickSnapper
	dragLock  sync.Mutex
	dragging  map[string]bool // the buttons that are held down because of a drag
	dragTimer *time.Timer
)

// maxDrag is how long a mouse button may stay held down. If the phone vanishes in the middle of a drag, the button is let go so the PC is not
// left with a button stuck down.
const maxDrag = 20 * time.Second

func buttonFlags(name string) (down, up uint32) {
	switch name {
	case "right":
		return mouseRightDown, mouseRightUp
	case "middle":
		return mouseMiddleDown, mouseMiddleUp
	}
	return mouseLeftDown, mouseLeftUp
}

// holdWatch (re)starts the countdown that lets go of whatever is held.
func holdWatch() {
	dragLock.Lock()
	defer dragLock.Unlock()
	if dragTimer != nil {
		dragTimer.Stop()
	}
	if len(dragging) == 0 {
		return
	}
	dragTimer = time.AfterFunc(maxDrag, func() {
		dragLock.Lock()
		held := dragging
		dragging = nil
		dragLock.Unlock()
		withInputDesktop(func() {
			for b := range held {
				_, up := buttonFlags(b)
				mouse(up, 0, 0, 0)
			}
		})
	})
}

func doInput(e inputEvent) error {
	switch e.Type {
	case "move":
		err := mouse(mouseMove|mouseAbsolute, e.X, e.Y, 0)
		holdWatch() // a drag that is still moving is not abandoned
		return err

	case "down":
		if err := mouse(mouseMove|mouseAbsolute, e.X, e.Y, 0); err != nil {
			return err
		}
		down, _ := buttonFlags(e.Button)
		if err := mouse(down, 0, 0, 0); err != nil {
			return err
		}
		dragLock.Lock()
		if dragging == nil {
			dragging = map[string]bool{}
		}
		dragging[e.Button] = true
		dragLock.Unlock()
		holdWatch()
		return nil

	case "up":
		if err := mouse(mouseMove|mouseAbsolute, e.X, e.Y, 0); err != nil {
			return err
		}
		_, up := buttonFlags(e.Button)
		err := mouse(up, 0, 0, 0)
		dragLock.Lock()
		delete(dragging, e.Button)
		dragLock.Unlock()
		holdWatch()
		return err

	case "click":
		down, up := buttonFlags(e.Button)
		if e.Button == "" || e.Button == "left" {
			e.X, e.Y = snapper.snap(e.X, e.Y, time.Now())
		}
		if err := mouse(mouseMove|mouseAbsolute, e.X, e.Y, 0); err != nil {
			return err
		}
		clicks := 1
		if e.Double {
			clicks = 2
		}
		for i := 0; i < clicks; i++ {
			if i > 0 {
				time.Sleep(doubleClickPause)
			}
			if err := mouse(down, 0, 0, 0); err != nil {
				return err
			}
			time.Sleep(keyHold)
			if err := mouse(up, 0, 0, 0); err != nil {
				return err
			}
		}
		return nil

	case "scroll":
		// Positive dy scrolls down, which is a negative wheel turn in Windows.
		return mouse(mouseWheel, 0, 0, int32(-e.DY*scrollNotch))

	case "text":
		for _, r := range e.Text {
			if r == '\b' { // a backspace, so the phone can type live and correct what it typed
				if err := tap(keyCodes["backspace"]); err != nil {
					return err
				}
				continue
			}
			if r == '\n' || r == '\r' {
				if r == '\n' {
					if err := tap(keyCodes["enter"]); err != nil {
						return err
					}
				}
				continue
			}
			for _, unit := range utf16.Encode([]rune{r}) {
				if err := unicodeKey(unit, false); err != nil {
					return err
				}
				if err := unicodeKey(unit, true); err != nil {
					return err
				}
			}
		}
		return nil

	case "key":
		vk, ok := keyCodes[e.Key]
		if !ok {
			if len(e.Key) > 3 && e.Key[0] == 'f' { // f1..f12
				var n int
				if _, err := fmt.Sscanf(e.Key, "f%d", &n); err == nil && n >= 1 && n <= 12 {
					vk, ok = uint16(0x70+n-1), true
				}
			}
		}
		if !ok { // a single character, like "c" for Ctrl+C
			r := []rune(e.Key)[0]
			scan, _, _ := procVkKeyScan.Call(uintptr(r))
			if scan == 0xFFFF {
				return fmt.Errorf("this keyboard has no key for %q", e.Key)
			}
			vk = uint16(scan & 0xFF)
		}
		held := []uint16{}
		for _, m := range e.Modifiers {
			held = append(held, modifierCodes[m])
		}
		for _, m := range held {
			if err := key(m, false); err != nil {
				return err
			}
		}
		err := tap(vk)
		for i := len(held) - 1; i >= 0; i-- { // always release what we pressed, even if the key failed
			if e := key(held[i], true); err == nil {
				err = e
			}
		}
		return err
	}
	return fmt.Errorf("unknown input type %q", e.Type)
}
