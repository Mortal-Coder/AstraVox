package main

import (
	"runtime"
	"testing"
	"unsafe"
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

func TestWindowsOverlayDrag(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer closeOverlay()
	defer latestFrame.Store(nil)
	frame := &overlayFrame{width: 72, height: 72, pixels: make([]byte, 72*72*4), corner: "tr"}
	// A painted patch surrounded by transparent pixels, like an avatar.
	for y := 14; y < 58; y++ {
		for x := 14; x < 58; x++ {
			frame.pixels[4*(y*72+x)+3] = 192
		}
	}
	latestFrame.Store(frame)
	if !paintOverlay() {
		t.Fatal("paint live frame")
	}
	h := overlayHWND
	if win("GetWindowLongW", h, ^uintptr(19))&0x20 != 0 || win("SendMessageW", h, 0x21, 0, 0) != 3 {
		t.Fatal("live overlay must be draggable and nonactivating")
	}
	rect := func() point {
		var r [4]int32
		if win("GetWindowRect", h, uintptr(unsafe.Pointer(&r))) == 0 {
			t.Fatal("window rect")
		}
		return point{r[0], r[1]}
	}
	p := rect()
	// An outside press followed by a mouse move with MK_LBUTTON cannot
	// start a drag. Neither can a press on a transparent corner.
	down := uintptr(26 | 31<<16)
	win("SendMessageW", h, 0x200, 1, down)
	win("SendMessageW", h, 0x201, 1, 1|1<<16)
	if overlayDrag != nil || rect() != p {
		t.Fatal("unexpected drag")
	}
	win("SendMessageW", h, 0x201, 1, down)
	if overlayDrag == nil {
		t.Fatal("drag start")
	}
	b := overlayDrag.bounds
	center := b.origin("5000,5000")
	updateDrag(point{center[0] + 26, center[1] + 31}, false)
	if !paintOverlay() || rect() != center {
		t.Fatal("moving during repaint", rect(), center)
	}
	updateDrag(point{-20000, 50000}, true)
	select {
	case dest := <-movedOverlay:
		if dest != "0,10000" || !paintOverlay() || rect() != b.origin(dest) {
			t.Fatal("edge clamp", dest, rect())
		}
	default:
		t.Fatal("missing move notification")
	}
	edge := rect()
	win("SendMessageW", h, 0x200, 0, down)
	updateDrag(center, false)
	if overlayDrag != nil || rect() != edge {
		t.Fatal("still moving after release")
	}

	// "Only speakers" can hide the last portrait before button release.
	win("SendMessageW", h, 0x201, 1, down)
	latestFrame.Store(nil)
	if !paintOverlay() || overlayHWND != h {
		t.Fatal("window vanished before release")
	}
	updateDrag(point{center[0] + 26, center[1] + 31}, true)
	select {
	case dest := <-movedOverlay:
		if dest != b.relative(center) || !paintOverlay() || overlayHWND != 0 {
			t.Fatal("lost destination or stale window", dest)
		}
	default:
		t.Fatal("missing move after silence")
	}
}
