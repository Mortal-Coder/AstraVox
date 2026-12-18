//go:build windows && amd64

package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Minimal Win64 ABI for the stable base interfaces in WebView2.h. All calls
// run on the GUI STA. Handler objects and their vtables live for process life.
type object struct{ vt *[64]uintptr }

//go:uintptrescapes
func (o *object) call(slot int, a ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.vt[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, a...)...)
	return r
}

type callback struct {
	vt  *[4]uintptr
	iid windows.GUID
}

var handlers []*callback

func handler(id string, fn any) uintptr {
	iid, e := windows.GUIDFromString("{" + id + "}")
	if e != nil {
		panic(e)
	}
	h := &callback{iid: iid}
	unknown, _ := windows.GUIDFromString("{00000000-0000-0000-C000-000000000046}")
	h.vt = &[4]uintptr{
		windows.NewCallback(func(self *callback, req *windows.GUID, out **callback) uintptr {
			*out = nil
			if *req != self.iid && *req != unknown {
				return 0x80004002
			}
			*out = self
			return 0
		}),
		windows.NewCallback(func(_ uintptr) uintptr { return 2 }),
		windows.NewCallback(func(_ uintptr) uintptr { return 1 }),
		windows.NewCallback(fn)}
	handlers = append(handlers, h)
	return uintptr(unsafe.Pointer(h))
}

type surface struct {
	hwnd       uintptr
	controller *object
	url        string
}

var home, prefs surface
var env *object
var loader *windows.DLL
var startupErr error

func (s *surface) resize() {
	if s.controller == nil {
		return
	}
	var bounds [4]int32
	win("GetClientRect", s.hwnd, uintptr(unsafe.Pointer(&bounds)))
	// A 16-byte RECT by value is passed indirectly on Windows x64.
	s.controller.call(6, uintptr(unsafe.Pointer(&bounds)))
}
func (s *surface) close() {
	if s.controller != nil {
		s.controller.call(24)
		s.controller.call(2)
		s.controller = nil
	}
}
func failInit() {
	startupErr = errors.New("无法启动界面，请安装或修复 Microsoft Edge WebView2 常青版运行时，再重新启动。")
	quitApp()
}
func failed(hr uintptr) bool { return int32(hr) < 0 }
func (s *surface) create() {
	cb := handler("6c4819f3-c9b7-4260-8127-c9f5bde7f68c", func(_ uintptr, hr uintptr, c *object) uintptr {
		if failed(hr) || c == nil {
			failInit()
			return 0
		}
		c.call(1)
		s.controller = c
		var view *object
		if failed(c.call(25, uintptr(unsafe.Pointer(&view)))) || view == nil {
			failInit()
			return 0
		}
		defer view.call(2)
		var opts *object
		view.call(3, uintptr(unsafe.Pointer(&opts)))
		if opts != nil {
			for _, slot := range []int{10, 12, 14, 16} {
				opts.call(slot, 0)
			}
			opts.call(2)
		}
		var token int64
		nav := handler("9adbe429-f36d-432b-9ddc-f8881fbd76e3", func(_, sender uintptr, args *object) uintptr {
			var uri *uint16
			args.call(3, uintptr(unsafe.Pointer(&uri)))
			if uri == nil {
				return args.call(8, 1)
			}
			text := windows.UTF16PtrToString(uri)
			windows.CoTaskMemFree(unsafe.Pointer(uri))
			if strings.SplitN(text, "#", 2)[0] != strings.SplitN(s.url, "#", 2)[0] {
				args.call(8, 1)
			}
			return 0
		})
		popup := handler("d4c185fe-c81c-4989-97af-2d3fa7ab5651", func(_, sender uintptr, args *object) uintptr { return args.call(6, 1) })
		if failed(view.call(7, nav, uintptr(unsafe.Pointer(&token)))) || failed(view.call(44, popup, uintptr(unsafe.Pointer(&token)))) {
			failInit()
			return 0
		}
		s.resize()
		c.call(4, 1)
		if failed(view.call(5, uintptr(unsafe.Pointer(wide(s.url))))) {
			failInit()
		}
		return 0
	})
	if failed(env.call(3, s.hwnd, cb)) {
		failInit()
	}
}
func initRuntime() error {
	exe, _ := os.Executable()
	var err error
	loader, err = windows.LoadDLL(filepath.Join(filepath.Dir(exe), "WebView2Loader.dll"))
	if err != nil {
		return errors.New("请完整解压客户端，将 WebView2Loader.dll 和 Duo.exe 放在同一目录。")
	}
	proc, err := loader.FindProc("CreateCoreWebView2EnvironmentWithOptions")
	if err != nil {
		return err
	}
	dir := filepath.Join(appDir(), "WebView2")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	cb := handler("4e8a3389-c9d8-4bd2-b6b5-124fee6cc14d", func(_ uintptr, hr uintptr, e *object) uintptr {
		if failed(hr) || e == nil {
			failInit()
			return 0
		}
		e.call(1)
		env = e
		home.create()
		return 0
	})
	hr, _, _ := proc.Call(0, uintptr(unsafe.Pointer(wide(dir))), 0, cb)
	if failed(hr) {
		return errors.New("无法创建 WebView2 环境，请检查 Microsoft Edge WebView2 常青版运行时。")
	}
	return nil
}
func launch(url string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := windows.NewLazySystemDLL("ole32.dll")
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2)
	if failed(hr) {
		return errors.New("无法初始化 Windows COM")
	}
	defer ole.NewProc("CoUninitialize").Call()
	dpi := user32.NewProc("SetProcessDpiAwarenessContext")
	if dpi.Find() == nil {
		dpi.Call(^uintptr(3))
	}
	module, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	logo := win("LoadIconW", module, 1)
	cls := wndClass{Instance: module, Proc: windows.NewCallback(windowProc), Name: wide(className), Icon: logo, SmallIcon: logo, Cursor: win("LoadCursorW", 0, 32512)}
	cls.Size = uint32(unsafe.Sizeof(cls))
	if win("RegisterClassExW", uintptr(unsafe.Pointer(&cls))) == 0 {
		return errors.New("无法创建窗口类")
	}
	create := func(title string, w, h, owner uintptr) uintptr {
		scale := uintptr(96)
		if p := user32.NewProc("GetDpiForSystem"); p.Find() == nil {
			scale, _, _ = p.Call()
		}
		sw, sh := win("GetSystemMetrics", 0), win("GetSystemMetrics", 1)
		w = min(w*scale/96, sw*96/100)
		h = min(h*scale/96, sh*92/100)
		return win("CreateWindowExW", 0, uintptr(unsafe.Pointer(cls.Name)), uintptr(unsafe.Pointer(wide(title))), 0x02cf0000, (sw-w)/2, (sh-h)/2, w, h, owner, 0, module, 0)
	}
	home.url = url
	prefs.url = strings.Split(url, "#")[0] + "settings.html#" + ticket
	home.hwnd = create("星语 AstraVox "+clientVersion, 990, 795, 0)
	if home.hwnd == 0 {
		return errors.New("无法创建主窗口")
	}
	mainHWND.Store(home.hwnd)
	prefs.hwnd = create("星语 AstraVox · 偏好设置", 710, 630, home.hwnd)
	if prefs.hwnd == 0 {
		return errors.New("无法创建设置窗口")
	}
	trayText.Store("未连接")
	taskbarCreated = win("RegisterWindowMessageW", uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	icon = iconData{Size: uint32(unsafe.Sizeof(icon)), Wnd: home.hwnd, ID: 1, Flags: 7, Callback: notifyMsg, Icon: logo}
	addIcon()
	defer notify(2)
	win("SetTimer", home.hwnd, 1, 350, 0)
	win("ShowWindow", home.hwnd, 5)
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required --disable-background-timer-throttling --disable-renderer-backgrounding --disable-backgrounding-occluded-windows")
	if err := initRuntime(); err != nil {
		return err
	}
	var msg struct {
		Wnd     uintptr
		Message uint32
		W, L    uintptr
		Time    uint32
		X, Y    int32
		Private uint32
	}
	for int32(win("GetMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0, 0)) > 0 {
		win("TranslateMessage", uintptr(unsafe.Pointer(&msg)))
		win("DispatchMessageW", uintptr(unsafe.Pointer(&msg)))
	}
	return startupErr
}

var shortcutActions = []string{"toggle", "deafen", "mode", "overlay"}
var settingsStarted bool

func bindHotkeys(value string) string {
	fields := strings.Split(value, ",")
	if len(fields) != len(shortcutActions) {
		return "配置无效"
	}
	var packed uintptr
	for i, v := range fields {
		if v == "-" {
			continue
		}
		if len(v) != 2 || v[1] < 'A' || v[1] > 'Z' || (v[0] != 'A' && v[0] != 'S') {
			return "快捷键无效"
		}
		key := uintptr(v[1])
		if v[0] == 'S' {
			key |= 128
		}
		packed |= key << (8 * i)
	}
	missing := win("SendMessageW", mainHWND.Load(), bindMsg, packed, 0)
	var names []string
	for i, label := range []string{"麦克风", "耳机", "切换模式", "游戏悬浮窗"} {
		if missing&(1<<i) != 0 {
			names = append(names, label)
		}
	}
	return strings.Join(names, "、")
}
func windowProc(h, msg, w, l uintptr) uintptr {
	if h == home.hwnd && taskbarCreated != 0 && msg == taskbarCreated {
		addIcon()
		return 0
	}
	s := &home
	if h == prefs.hwnd {
		s = &prefs
	}
	switch msg {
	case 5:
		if w == 1 && s == &home && autoHide.Load() && trayOK.Load() {
			hideWindow()
		}
		if w != 1 {
			s.resize()
		}
	case 3:
		if s.controller != nil {
			s.controller.call(23)
		}
	case 7:
		if s.controller != nil {
			s.controller.call(12, 0)
		}
	case 0x02e0:
		// Let Windows scale the content; resize the controller on WM_SIZE.
		s.resize()
	case 0x113:
		if trayOK.Load() && !notify(1) {
			trayOK.Store(false)
			restoreHidden()
		}
		return 0
	case unreadMsg:
		showChatBalloon(w)
		return 0
	case notifyMsg:
		switch l {
		case 0x405:
			showApp()
			action("openChat")
		case 0x202, 0x203:
			showApp()
		case 0x205:
			openMenu(h)
		}
		return 0
	case bindMsg:
		var mask uintptr
		for i := range shortcutActions {
			win("UnregisterHotKey", h, uintptr(i+1))
		}
		for i := range shortcutActions {
			k := w >> (8 * i) & 255
			if k == 0 {
				continue
			}
			mods := uintptr(0x4003)
			if k >= 128 {
				mods = 0x4006
			}
			if win("RegisterHotKey", h, uintptr(i+1), mods, k&127) == 0 {
				mask |= 1 << i
			}
		}
		return mask
	case 0x312:
		if w >= 1 && w <= uintptr(len(shortcutActions)) {
			action(shortcutActions[w-1])
		}
		return 0
	case settingsMsg:
		if w != 0 {
			win("ShowWindow", prefs.hwnd, 0)
			return 0
		}
		if env != nil && !settingsStarted {
			settingsStarted = true
			prefs.create()
		}
		win("ShowWindow", prefs.hwnd, 9)
		win("SetForegroundWindow", prefs.hwnd)
		return 0
	case showMsg:
		showApp()
		return 0
	case hideMsg:
		if trayOK.Load() {
			win("ShowWindow", prefs.hwnd, 0)
			win("ShowWindow", home.hwnd, 0)
			action("hidden")
		}
		return 0
	case overlayMsg:
		if !paintOverlay() {
			closeOverlay()
			action("overlayError")
		}
		return 0
	case 0x7e, 0x232: // display changed, or the user finished moving the window
		if h == home.hwnd && latestFrame.Load() != nil {
			refreshOverlay()
		}
	case 0x10:
		if s == &prefs {
			win("ShowWindow", h, 0)
			return 0
		}
		if closeToTray.Load() && trayOK.Load() {
			hideWindow()
			return 0
		}
		fallthrough
	case quitMsg:
		closeOverlay()
		mainHWND.Store(0)
		trayOK.Store(false)
		notify(2)
		prefs.close()
		home.close()
		if env != nil {
			env.call(2)
			env = nil
		}
		win("DestroyWindow", h)
		return 0
	case 2:
		if h == home.hwnd {
			win("PostQuitMessage", 0)
		}
		return 0
	}
	return win("DefWindowProcW", h, msg, w, l)
}
