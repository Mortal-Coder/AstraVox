//go:build windows

package main

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"unsafe"

	"golang.org/x/sys/windows"
)

var asyncState = user32.NewProc("GetAsyncKeyState")

func pressed(key uintptr) bool { v, _, _ := asyncState.Call(key); return v&0x8000 != 0 }

var procCache sync.Map

//go:uintptrescapes
func win(name string, args ...uintptr) uintptr {
	p, ok := procCache.Load(name)
	if !ok {
		p, _ = procCache.LoadOrStore(name, user32.NewProc(name))
	}
	r, _, _ := p.(*windows.LazyProc).Call(args...)
	return r
}
func wide(s string) *uint16 { v, _ := windows.UTF16PtrFromString(s); return v }

var mainHWND atomic.Uintptr

const hideMsg = 0x8003
const quitMsg = 0x8004
const settingsMsg = 0x8005
const bindMsg = 0x8006

func post(msg, w uintptr) bool {
	h := mainHWND.Load()
	return h != 0 && win("PostMessageW", h, msg, w, 0) != 0
}
func hideWindow() bool { return trayOK.Load() && post(hideMsg, 0) }
func restoreHidden() {
	if win("IsWindowVisible", mainHWND.Load()) == 0 {
		post(showMsg, 0)
	}
}
func showApp() { h := mainHWND.Load(); win("ShowWindow", h, 9); win("SetForegroundWindow", h) }
func openSettings(close bool) {
	var w uintptr
	if close {
		w = 1
	}
	post(settingsMsg, w)
}
func quitApp() { post(quitMsg, 0) }

type wndClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WndExtra               int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	SmallIcon                          uintptr
}
type iconData struct {
	Size                uint32
	Wnd                 uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [128]uint16
	State, Mask         uint32
	Info                [256]uint16
	Version             uint32
	Title               [64]uint16
	InfoFlags           uint32
	Guid                windows.GUID
	Balloon             uintptr
}

const notifyMsg = 0x8001
const showMsg = 0x8002
const className = "TongPin.Duo.Tray.v12"

var shellNotify = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
var taskbarCreated uintptr
var icon iconData // only touched by the tray's locked OS thread
var lastTip string

func notify(op uintptr) bool {
	text, _ := trayText.Load().(string)
	text = "星语 AstraVox  ·  " + text
	if op == 1 && text == lastTip {
		return true
	}
	icon.Tip = [128]uint16{}
	copy(icon.Tip[:127], windows.StringToUTF16(text))
	ok, _, _ := shellNotify.Call(op, uintptr(unsafe.Pointer(&icon)))
	if ok != 0 {
		lastTip = text
	}
	return ok != 0
}
func addIcon() {
	ok := notify(0)
	trayOK.Store(ok)
	if !ok {
		restoreHidden()
	}
}
func openMenu(h uintptr) {
	menu := win("CreatePopupMenu")
	if menu == 0 {
		return
	}
	defer win("DestroyMenu", menu)
	state, _ := trayText.Load().(string)
	mic := "切换麦克风静音"

	names := []string{state, "显示主窗口", mic, "切换耳机静音", "离开语音", "偏好设置", "退出星语"}
	for i, name := range names {
		if i == 1 || i == 6 {
			win("AppendMenuW", menu, 0x800, 0, 0)
		}
		flags := uintptr(0)
		if i == 0 {
			flags = 1
		}
		win("AppendMenuW", menu, flags, uintptr(i+1), uintptr(unsafe.Pointer(wide(name))))
	}
	var pt struct{ X, Y int32 }
	win("GetCursorPos", uintptr(unsafe.Pointer(&pt)))
	win("SetForegroundWindow", h)
	id := win("TrackPopupMenu", menu, 0x182, uintptr(pt.X), uintptr(pt.Y), 0, h, 0)
	win("PostMessageW", h, 0, 0, 0)
	switch id {
	case 2:
		showApp()
	case 3:
		action("toggle")
	case 4:
		action("deafen")
	case 5:
		action("leave")
	case 6:
		showApp()
		openSettings(false)
	case 7:
		quitApp()
	}
}
func raiseExisting() bool {
	h := win("FindWindowW", uintptr(unsafe.Pointer(wide(className))), 0)
	return h != 0 && win("PostMessageW", h, showMsg, 0, 0) != 0
}

const unreadMsg = 0x8011

func notifyChat(count uint32) { post(unreadMsg, uintptr(count)) }

var lastBalloon time.Time

func showChatBalloon(count uintptr) {
	if !trayOK.Load() || time.Since(lastBalloon) < 15*time.Second {
		return
	}
	h := mainHWND.Load()
	if win("IsWindowVisible", h) != 0 && win("GetForegroundWindow") == h {
		return
	}
	tip := icon
	tip.Flags = 0x10
	tip.InfoFlags = 0x11
	copy(tip.Title[:], windows.StringToUTF16("星语 · 小队聊天"))
	copy(tip.Info[:], windows.StringToUTF16(fmt.Sprintf("有 %d 条未读消息，点击查看", count)))
	if count == 0 {
		clear(tip.Info[:])
		copy(tip.Info[:], windows.StringToUTF16("收到文件传输邀请，点击查看"))
	}
	if ok, _, _ := shellNotify.Call(1, uintptr(unsafe.Pointer(&tip))); ok != 0 {
		lastBalloon = time.Now()
	}
}
