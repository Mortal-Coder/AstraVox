package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const overlayMsg = 0x8007

// WS_EX_LAYERED | TOPMOST | TOOLWINDOW | NOACTIVATE. Let Windows hit-test
// the painted alpha mask on every pointer event. Transparent gaps and the
// area outside the overlay never intercept clicks, with no idle polling.
const overlayStyle = 0x80000 | 8 | 0x80 | 0x8000000

var (
	paintedFrame *overlayFrame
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
	overlayDrag = nil
	paintedFrame = nil
	if overlayHWND != 0 {
		win("DestroyWindow", overlayHWND)
		overlayHWND = 0
	}
}
func paintOverlay() bool {
	// Silence or preview timeout may hide the frame mid-drag. Keep the
	// window until button release so we can still save the destination.
	if overlayDrag != nil {
		return true
	}
	f := latestFrame.Load()
	if f == nil {
		closeOverlay()
		return true
	}
	if overlayHWND == 0 && !createOverlay() {
		return false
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

	bounds, ok := overlayBounds(f)
	if !ok {
		return false
	}
	size := [2]int32{int32(f.width), int32(f.height)}
	dest := bounds.origin(f.corner)
	src := [2]int32{}
	blend := [4]byte{0, 0, 255, 1}
	if win("UpdateLayeredWindow", overlayHWND, 0, uintptr(unsafe.Pointer(&dest)), uintptr(unsafe.Pointer(&size)), dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2) == 0 {
		return false
	}
	paintedFrame = f
	return win("SetWindowPos", overlayHWND, ^uintptr(0), 0, 0, 0, 0, 0x53) != 0
}
