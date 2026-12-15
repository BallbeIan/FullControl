package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	procRegisterClassEx  = user32.NewProc("RegisterClassExW")
	procCreateWindowEx   = user32.NewProc("CreateWindowExW")
	procDefWindowProc    = user32.NewProc("DefWindowProcW")
	procGetMessage       = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessage  = user32.NewProc("DispatchMessageW")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procBeginPaint       = user32.NewProc("BeginPaint")
	procEndPaint         = user32.NewProc("EndPaint")
	procDrawText         = user32.NewProc("DrawTextW")
	procAdjustWindowRect = user32.NewProc("AdjustWindowRectEx")
	procSetForeground    = user32.NewProc("SetForegroundWindow")
	procStretchDIBits    = gdi32.NewProc("StretchDIBits")
	procCreateFont       = gdi32.NewProc("CreateFontW")
	procSetBkMode        = gdi32.NewProc("SetBkMode")
	procGetStockObject   = gdi32.NewProc("GetStockObject")
	procGetModuleHandle  = kernel32.NewProc("GetModuleHandleW")
)

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   uintptr
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSmall  uintptr
}

type winRect struct{ left, top, right, bottom int32 }

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

type paintStruct struct {
	hdc       uintptr
	erase     int32
	paint     winRect
	restore   int32
	incUpdate int32
	reserved  [32]byte
}

// showQRWindow shows the QR code with a caption in a small window and waits until it is closed. It is plain Win32 so
// the agent needs nothing besides Windows itself.
func showQRWindow(title, caption string, matrix [][]bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	scale := 380 / len(matrix)
	if scale < 4 {
		scale = 4
	}
	side := len(matrix) * scale
	// 32-bit pixels, top row first (a negative height says so), blue-green-red-unused.
	pixels := make([]byte, side*side*4)
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			v := byte(255)
			if matrix[y/scale][x/scale] {
				v = 0
			}
			i := (y*side + x) * 4
			pixels[i], pixels[i+1], pixels[i+2], pixels[i+3] = v, v, v, 0
		}
	}
	header := bitmapInfoHeader{Size: uint32(unsafe.Sizeof(bitmapInfoHeader{})), Width: int32(side), Height: -int32(side), Planes: 1, BitCount: 32}

	const margin, captionHeight = 20, 220
	clientW, clientH := side+2*margin, margin+side+captionHeight

	white, _, _ := procGetStockObject.Call(0) // WHITE_BRUSH
	font, _, _ := procCreateFont.Call(uintptr(^uint(16)), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(utf16Ptr("Segoe UI"))))
	// ^uint(16) is -17 as a 32-bit height: a size that fits long captions

	paint := func(hwnd uintptr) {
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		procStretchDIBits.Call(hdc, margin, margin, uintptr(side), uintptr(side), 0, 0, uintptr(side), uintptr(side),
			uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&header)), 0, 0x00CC0020 /* SRCCOPY */)
		procSetBkMode.Call(hdc, 1) // transparent
		procSelectObject.Call(hdc, font)
		r := winRect{margin, int32(margin + side + 12), int32(clientW - margin), int32(clientH - 8)}
		procDrawText.Call(hdc, uintptr(unsafe.Pointer(utf16Ptr(caption))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x1|0x10 /* DT_CENTER | DT_WORDBREAK */)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	}
	proc := syscall.NewCallback(func(hwnd, msg, wParam, lParam uintptr) uintptr {
		switch msg {
		case 0x000F: // WM_PAINT
			paint(hwnd)
			return 0
		case 0x0002: // WM_DESTROY
			procPostQuitMessage.Call(0)
			return 0
		}
		r, _, _ := procDefWindowProc.Call(hwnd, msg, wParam, lParam)
		return r
	})

	instance, _, _ := procGetModuleHandle.Call(0)
	className := utf16Ptr("FullControlPairing")
	class := wndClassEx{size: uint32(unsafe.Sizeof(wndClassEx{})), wndProc: proc, instance: instance, background: white, className: className}
	if r, _, err := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&class))); r == 0 {
		return err
	}

	const style = 0x00C00000 | 0x00080000 // WS_CAPTION | WS_SYSMENU
	frame := winRect{0, 0, int32(clientW), int32(clientH)}
	procAdjustWindowRect.Call(uintptr(unsafe.Pointer(&frame)), style, 0, 0)
	w, h := frame.right-frame.left, frame.bottom-frame.top
	screenW, _, _ := procGetSystemMetrics.Call(0)
	screenH, _, _ := procGetSystemMetrics.Call(1)
	hwnd, _, err := procCreateWindowEx.Call(0x8 /* WS_EX_TOPMOST */, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(utf16Ptr(title))),
		style|0x10000000 /* WS_VISIBLE */, (screenW-uintptr(w))/2, (screenH-uintptr(h))/2, uintptr(w), uintptr(h), 0, 0, instance, 0)
	if hwnd == 0 {
		return err
	}
	procSetForeground.Call(hwnd)

	var m winMsg
	for {
		if r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return nil
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}
