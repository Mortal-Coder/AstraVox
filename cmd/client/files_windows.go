//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// OPENFILENAMEW, Windows amd64. The native picker is the only source of a
// send path. OFN_NOCHANGEDIR keeps all other goroutines in the app directory.
type openFileName struct {
	size                           uint32
	owner, instance                uintptr
	filter, custom                 *uint16
	maxCustom, index               uint32
	file                           *uint16
	maxFile                        uint32
	fileTitle                      *uint16
	maxTitle                       uint32
	initialDir, title              *uint16
	flags                          uint32
	offset, extension              uint16
	defaultExt                     *uint16
	data, hook, template, reserved uintptr
	reserved2, flagsEx             uint32
}

func chooseFile() (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	buf := make([]uint16, 32768)
	dialog := openFileName{owner: mainHWND.Load(), title: wide("选择要传给队友的文件"), file: &buf[0], maxFile: uint32(len(buf)), flags: 0x80000 | 0x1000 | 0x800 | 0x8 | 0x4 | 0x100000}
	dialog.size = uint32(unsafe.Sizeof(dialog))
	dll := windows.NewLazySystemDLL("comdlg32.dll")
	ok, _, _ := dll.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&dialog)))
	runtime.KeepAlive(dialog)
	if ok == 0 {
		code, _, _ := dll.NewProc("CommDlgExtendedError").Call()
		if code == 0 {
			return "", errPickerCancel
		}
		return "", errors.New("无法打开文件选择窗口")
	}
	return windows.UTF16ToString(buf), nil
}
func downloads() (string, error) {
	path, err := windows.KnownFolderPath(windows.FOLDERID_Downloads, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(path, "AstraVox"), nil
}
func showDownloads() {
	path, err := downloads()
	if err != nil {
		return
	}
	if os.MkdirAll(path, 0700) == nil {
		sys, e := windows.GetWindowsDirectory()
		if e == nil {
			exec.Command(filepath.Join(sys, "explorer.exe"), path).Run()
		}
	}
}
func markDownload(path string) error {
	return os.WriteFile(path+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0600)
}
