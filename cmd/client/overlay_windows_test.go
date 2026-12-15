package main

import (
	"runtime"
	"testing"
)

func TestWindowsGameOverlay(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer closeOverlay()
	defer latestFrame.Store(nil)
	for _, corner := range []string{"tr", "br", "bl", "tl"} {
		latestFrame.Store(&overlayFrame{width: 48, height: 16, pixels: make([]byte, 48*16*4), corner: corner})
		if !paintOverlay() || win("IsWindowVisible", overlayHWND) == 0 {
			t.Fatal("failed to show", corner)
		}
		if style := win("GetWindowLongW", overlayHWND, ^uintptr(19)); style&overlayStyle != overlayStyle {
			t.Fatalf("unexpected extended styles %x", style)
		}
	}
	h := overlayHWND
	latestFrame.Store(nil)
	if !paintOverlay() || win("IsWindow", h) != 0 {
		t.Fatal("overlay outlived the call")
	}
}
