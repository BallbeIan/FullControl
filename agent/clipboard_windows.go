package main

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

var (
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procGetClipboardData = user32.NewProc("GetClipboardData")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalSize       = kernel32.NewProc("GlobalSize")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
	hwndMessage   = ^uintptr(2) // HWND_MESSAGE (-3): a window that exists only to own the clipboard
)

// osClipboard reads and writes the real Windows clipboard of the desktop it runs on (so in service mode this is the helper's).
type osClipboard struct{}

func (osClipboard) Supported() bool { return true }

// withClipboard opens the clipboard (another program may have it for a moment, so it retries), runs fn and closes it.
func withClipboard(owner uintptr, fn func() error) error {
	runtime.LockOSThread() // the clipboard is opened and closed by one thread
	defer runtime.UnlockOSThread()
	var last error
	for i := 0; i < 40; i++ {
		r, _, err := procOpenClipboard.Call(owner)
		if r != 0 {
			defer procCloseClipboard.Call()
			return fn()
		}
		last = err
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("another program is using the clipboard: %v", last)
}

func (osClipboard) Get() (string, error) {
	var text string
	var err error
	_ = withInputDesktop(func() {
		err = withClipboard(0, func() error {
			h, _, _ := procGetClipboardData.Call(cfUnicodeText)
			if h == 0 {
				return nil // no text on the clipboard (empty, or a picture or files)
			}
			size, _, _ := procGlobalSize.Call(h)
			p, _, _ := procGlobalLock.Call(h)
			if p == 0 {
				return errors.New("could not read the clipboard")
			}
			defer procGlobalUnlock.Call(h)
			ptr := *(*unsafe.Pointer)(unsafe.Pointer(&p))
			units := unsafe.Slice((*uint16)(ptr), int(size)/2)
			n := 0
			for n < len(units) && units[n] != 0 {
				n++
			}
			text = phoneNewlines(string(utf16.Decode(units[:n])))
			return nil
		})
	})
	return text, err
}

func (osClipboard) Set(text string) error {
	u := utf16.Encode([]rune(windowsNewlines(text)))
	u = append(u, 0)
	var err error
	_ = withInputDesktop(func() {
		class, _ := syscall.UTF16PtrFromString("STATIC")
		// Windows only lets a clipboard that has an owner window be filled, so make a tiny hidden one for the moment.
		hwnd, _, e := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
		if hwnd == 0 {
			err = fmt.Errorf("could not prepare the clipboard: %v", e)
			return
		}
		defer procDestroyWindow.Call(hwnd)
		err = withClipboard(hwnd, func() error {
			if r, _, e := procEmptyClipboard.Call(); r == 0 {
				return fmt.Errorf("could not clear the clipboard: %v", e)
			}
			mem, _, e := procGlobalAlloc.Call(gmemMoveable, uintptr(len(u)*2))
			if mem == 0 {
				return fmt.Errorf("out of memory: %v", e)
			}
			p, _, _ := procGlobalLock.Call(mem)
			if p == 0 {
				procGlobalFree.Call(mem)
				return errors.New("could not write the clipboard")
			}
			ptr := *(*unsafe.Pointer)(unsafe.Pointer(&p))
			copy(unsafe.Slice((*uint16)(ptr), len(u)), u)
			procGlobalUnlock.Call(mem)
			if r, _, e := procSetClipboardData.Call(cfUnicodeText, mem); r == 0 {
				procGlobalFree.Call(mem) // on success Windows owns the memory
				return fmt.Errorf("could not set the clipboard: %v", e)
			}
			return nil
		})
	})
	return err
}
