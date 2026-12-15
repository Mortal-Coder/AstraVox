package main

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// All HWND state stays on the locked Windows UI thread. Even when movable,
// this window must never activate or take the game's keyboard focus.
var overlayClass wndClass
var overlayDrag *dragGesture

type dragGesture struct {
	bounds        travel
	offset, start point
}

func overlayBounds(f *overlayFrame) (travel, bool) {
	monitor := win("MonitorFromWindow", mainHWND.Load(), 2)
	info := [10]int32{40}
	if win("GetMonitorInfoW", monitor, uintptr(unsafe.Pointer(&info))) == 0 {
		return travel{}, false
	}
	return travel{point{info[5], info[6]}, point{
		max(0, info[7]-info[5]-int32(f.width)),
		max(0, info[8]-info[6]-int32(f.height)),
	}}, true
}

func createOverlay() bool {
	if overlayClass.Proc == 0 {
		module, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
		cls := wndClass{Instance: module, Proc: windows.NewCallback(overlayProc), Name: wide("AstraVox.Overlay"), Cursor: win("LoadCursorW", 0, 32646)}
		cls.Size = uint32(unsafe.Sizeof(cls))
		if win("RegisterClassExW", uintptr(unsafe.Pointer(&cls))) == 0 {
			return false
		}
		overlayClass = cls
	}
	overlayHWND = win("CreateWindowExW", overlayStyle, uintptr(unsafe.Pointer(overlayClass.Name)), 0, 0x80000000, 0, 0, 0, 0, 0, 0, overlayClass.Instance, 0)
	return overlayHWND != 0
}

// Only a new left-button press on visible content unlocks movement.
// Use the original event offset even if the cursor has already moved.
func beginDrag(offset point) {
	f := paintedFrame
	if overlayDrag != nil || !f.hit(offset) {
		return
	}
	b, ok := overlayBounds(f)
	var rect [4]int32
	if !ok || win("GetWindowRect", overlayHWND, uintptr(unsafe.Pointer(&rect))) == 0 {
		return
	}
	overlayDrag = &dragGesture{bounds: b, offset: offset, start: point{rect[0], rect[1]}}
	// A non-activating window cannot depend on getting mouse events outside
	// its own bounds. Track the cursor on the UI thread until button release.
	if win("SetTimer", overlayHWND, 1, 16, 0) == 0 {
		overlayDrag = nil
	}
}
func updateDrag(mouse point, finish bool) {
	d := overlayDrag
	if d == nil {
		return
	}
	dest := d.bounds.clamp(point{mouse[0] - d.offset[0], mouse[1] - d.offset[1]})
	win("SetWindowPos", overlayHWND, 0, uintptr(dest[0]), uintptr(dest[1]), 0, 0, 0x15)
	if !finish {
		return
	}
	overlayDrag = nil
	win("KillTimer", overlayHWND, 1)
	f := latestFrame.Load()
	if dest == d.start {
		refreshOverlay()
		return
	}
	value := d.bounds.relative(dest)
	// Keep the next repaint at the new location until WebView acknowledges it.
	if f != nil {
		next := *f
		next.corner = value
		latestFrame.CompareAndSwap(f, &next)
	}
	select {
	case <-movedOverlay:
	default:
	}
	movedOverlay <- value
	refreshOverlay()
}
func overlayProc(h, msg, w, l uintptr) uintptr {
	switch msg {
	case 0x21: // WM_MOUSEACTIVATE
		return 3 // MA_NOACTIVATE
	case 0x201: // WM_LBUTTONDOWN, signed client coordinates
		if h == overlayHWND {
			beginDrag(point{int32(int16(l)), int32(int16(l >> 16))})
		}
		return 0
	case 0x202, 0x113: // WM_LBUTTONUP or drag timer
		if h != overlayHWND || overlayDrag == nil {
			return 0
		}
		var mouse point
		if win("GetCursorPos", uintptr(unsafe.Pointer(&mouse))) == 0 {
			// A desktop switch can revoke cursor access. End the gesture
			// without leaving a frozen, permanently draggable window.
			win("KillTimer", h, 1)
			overlayDrag = nil
			refreshOverlay()
			return 0
		}
		updateDrag(mouse, msg == 0x202 || !pressed(1))
		return 0
	}
	return win("DefWindowProcW", h, msg, w, l)
}
