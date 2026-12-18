//go:build windows

package main

import (
	"errors"
	"os"

	"path/filepath"

	"unsafe"

	"golang.org/x/sys/windows"
)

const devMode = false

var user32 = windows.NewLazySystemDLL("user32.dll")

func alert(message string) {
	s, _ := windows.UTF16PtrFromString(message)
	title, _ := windows.UTF16PtrFromString("星语 AstraVox")
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(title)), 0x10)
}
func appDir() string { return filepath.Join(os.Getenv("LOCALAPPDATA"), "TongPinDuo") }
func protect(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, 1, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, 1, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
func saveInvite(s string) error {
	path := filepath.Join(appDir(), "room.bin")
	if s == "" {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	data, err := protect([]byte(s), true)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(appDir(), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}
func loadInvite() (string, error) {
	data, err := os.ReadFile(filepath.Join(appDir(), "room.bin"))
	if err != nil {
		return "", err
	}
	raw, err := protect(data, false)
	return string(raw), err
}

func localChatStore() *historyStore {
	if !filepath.IsAbs(appDir()) {
		return &historyStore{}
	}
	return &historyStore{dir: filepath.Join(appDir(), "Chat"), crypt: protect}
}
