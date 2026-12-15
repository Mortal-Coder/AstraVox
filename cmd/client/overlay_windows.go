package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const overlayMsg = 0x8007

// WS_EX_LAYERED | TRANSPARENT | TOPMOST | TOOLWINDOW | NOACTIVATE
const overlayStyle = 0x80000 | 0x20 | 8 | 0x80 | 0x8000000

var (
	overlayHWND  uintptr // owned by the WebView UI thread
	gdiOverlay   = windows.NewLazySystemDLL("gdi32.dll")
	createDC     = gdiOverlay.NewProc("CreateCompatibleDC")
	deleteDC     = gdiOverlay.NewProc("DeleteDC")
	createDIB    = gdiOverlay.NewProc("CreateDIBSection")
	selectBitmap = gdiOverlay.NewProc("SelectObject")
	deleteBitmap = gdiOverlay.NewProc("DeleteObject")
)

func refreshOverlay() bool { return post(overlayMsg, 0) }
func closeOverlay() {
	if overlayHWND != 0 {
		win("DestroyWindow", overlayHWND)
		overlayHWND = 0
	}
}
func paintOverlay() bool {
	f := latestFrame.Load()
	if f == nil {
		closeOverlay()
		return true
	}
	if overlayHWND == 0 {
		overlayHWND = win("CreateWindowExW", overlayStyle, uintptr(unsafe.Pointer(wide("STATIC"))), 0, 0x80000000, 0, 0, 0, 0, 0, 0, 0, 0)
		if overlayHWND == 0 {
			return false
		}
	}
	dc, _, _ := createDC.Call(0)
	if dc == 0 {
		return false
	}
	defer deleteDC.Call(dc)
	header := [10]uint32{40, uint32(f.width), uint32(-f.height), 32<<16 | 1}
	var bits unsafe.Pointer
	bitmap, _, _ := createDIB.Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 {
		return false
	}
	defer deleteBitmap.Call(bitmap)
	copy(unsafe.Slice((*byte)(bits), len(f.pixels)), f.pixels)
	prev, _, _ := selectBitmap.Call(dc, bitmap)
	if prev == 0 {
		return false
	}
	defer selectBitmap.Call(dc, prev)

	// Position on the display containing the main window, including negative origins.
	monitor := win("MonitorFromWindow", mainHWND.Load(), 2)
	info := [10]int32{40}
	if win("GetMonitorInfoW", monitor, uintptr(unsafe.Pointer(&info))) == 0 {
		return false
	}
	size := [2]int32{int32(f.width), int32(f.height)}
	dest := [2]int32{info[5] + 16, info[6] + 16}
	if f.corner[1] == 'r' {
		dest[0] = info[7] - size[0] - 16
	}
	if f.corner[0] == 'b' {
		dest[1] = info[8] - size[1] - 16
	}
	src := [2]int32{}
	blend := [4]byte{0, 0, 255, 1}
	if win("UpdateLayeredWindow", overlayHWND, 0, uintptr(unsafe.Pointer(&dest)), uintptr(unsafe.Pointer(&size)), dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2) == 0 {
		return false
	}
	return win("SetWindowPos", overlayHWND, ^uintptr(0), 0, 0, 0, 0, 0x53) != 0
}
