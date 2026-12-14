package main

import (
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The old WebView must exit before Duo.exe can be replaced. Use system
// controls here so the helper never loads a DLL from the staged package.
func withInstallProgress(apply func(installProgress) error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	fallback := func() error { return apply(func(string, int) {}) }
	common := windows.NewLazySystemDLL("comctl32.dll").NewProc("InitCommonControlsEx")
	init := [2]uint32{8, 0x20} // ICC_PROGRESS_CLASS
	if ok, _, _ := common.Call(uintptr(unsafe.Pointer(&init))); ok == 0 {
		return fallback()
	}
	module, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	cls := wndClass{Name: wide("AstraVox.Install"), Instance: module, Proc: user32.NewProc("DefWindowProcW").Addr(), Background: 16, Cursor: win("LoadCursorW", 0, 32512)}
	cls.Size = uint32(unsafe.Sizeof(cls))
	if win("RegisterClassExW", uintptr(unsafe.Pointer(&cls))) == 0 {
		return fallback()
	}
	defer win("UnregisterClassW", uintptr(unsafe.Pointer(cls.Name)), module)
	w, h := uintptr(398), uintptr(136)
	x, y := win("GetSystemMetrics", 0), win("GetSystemMetrics", 1)
	hwnd := win("CreateWindowExW", 0, uintptr(unsafe.Pointer(cls.Name)), uintptr(unsafe.Pointer(wide("星语 AstraVox · 正在更新"))), 0x82c00000, (max(x, w)-w)/2, (max(y, h)-h)/2, w, h, 0, 0, module, 0)
	if hwnd == 0 {
		return fallback()
	}
	defer win("DestroyWindow", hwnd)
	child := func(class string, top, height uintptr) uintptr {
		return win("CreateWindowExW", 0, uintptr(unsafe.Pointer(wide(class))), 0, 0x50000000, 22, top, 346, height, hwnd, 0, module, 0)
	}
	label := child("STATIC", 20, 24)
	bar := child("msctls_progress32", 54, 16)
	if label == 0 || bar == 0 {
		return fallback()
	}
	font, _, _ := windows.NewLazySystemDLL("gdi32.dll").NewProc("GetStockObject").Call(17)
	win("SendMessageW", label, 0x30, font, 1) // WM_SETFONT
	draw := func(text string, step int) {
		percent := step * 100 / (2*len(clientFiles) + 1)
		caption := fmt.Sprintf("%s    %d%%", text, percent)
		win("SetWindowTextW", label, uintptr(unsafe.Pointer(wide(caption))))
		win("SendMessageW", bar, 0x402, uintptr(percent), 0) // PBM_SETPOS
		win("UpdateWindow", label)
		win("UpdateWindow", bar)
	}
	win("ShowWindow", hwnd, 5)
	win("UpdateWindow", hwnd)
	draw("正在等待客户端退出", 0)
	type event struct {
		text string
		step int
		err  error
	}
	queue := make(chan event, 2*len(clientFiles)+5)
	go func() {
		err := apply(func(text string, step int) { queue <- event{text: text, step: step} })
		queue <- event{err: err}
	}()
	tick := time.NewTicker(30 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case e := <-queue:
			if e.text == "" {
				return e.err
			}
			draw(e.text, e.step)
		case <-tick.C:
			// Keep the progress window responsive even if the parent is slow to exit.
			var msg struct {
				hwnd    uintptr
				id      uint32
				w, l    uintptr
				time    uint32
				x, y    int32
				private uint32
			}
			for win("PeekMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) != 0 {
				if msg.id != 0x10 {
					win("DispatchMessageW", uintptr(unsafe.Pointer(&msg)))
				}
			}
		}
	}
}
