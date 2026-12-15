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
	if overlayHWND == 0 {
		return false
	}
	win("SetTimer", overlayHWND, 1, 60, 0)
	return true
}

func dragKeys() bool { return pressed(0x11) && pressed(0x12) }
func setDraggable(enabled bool) {
	h := overlayHWND
	style := win("GetWindowLongW", h, ^uintptr(19))
	if (style&0x20 == 0) == enabled {
		return
	}
	win("SetWindowLongW", h, ^uintptr(19), style^0x20)
	win("SetWindowPos", h, 0, 0, 0, 0, 0, 0x37)
}
func beginDrag(mouse point) {
	f := latestFrame.Load()
	if f == nil || overlayDrag != nil || !(f.preview || dragKeys()) {
		return
	}
	b, ok := overlayBounds(f)
	var rect [4]int32
	if !ok || win("GetWindowRect", overlayHWND, uintptr(unsafe.Pointer(&rect))) == 0 {
		return
	}
	overlayDrag = &dragGesture{bounds: b, offset: point{mouse[0] - rect[0], mouse[1] - rect[1]}, start: point{rect[0], rect[1]}}
	// A non-activating window cannot depend on getting mouse events outside
	// its own bounds. Track the cursor on the UI thread until button release.
	win("SetTimer", overlayHWND, 1, 16, 0)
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
	win("SetTimer", overlayHWND, 1, 60, 0)
	f := latestFrame.Load()
	if f != nil {
		setDraggable(f.preview || dragKeys())
	}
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
	case 0x201, 0x202, 0x113: // left down/up, WM_TIMER
		if h != overlayHWND {
			return 0
		}
		if msg == 0x113 && overlayDrag == nil {
			if f := latestFrame.Load(); f != nil {
				setDraggable(f.preview || dragKeys())
			}
			return 0
		}
		var mouse point
		if win("GetCursorPos", uintptr(unsafe.Pointer(&mouse))) == 0 {
			return 0
		}
		if msg == 0x201 {
			beginDrag(mouse)
		} else {
			updateDrag(mouse, msg == 0x202 || !pressed(1))
		}
		return 0
	}
	return win("DefWindowProcW", h, msg, w, l)
}
