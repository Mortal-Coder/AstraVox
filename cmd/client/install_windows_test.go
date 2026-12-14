package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

// Run the test binary in the three process roles, without needing WebView2,
// real microphones, a network connection, or access to user configuration.
func TestMain(m *testing.M) {
	if updaterMode() {
		return
	}
	if len(os.Args) == 3 && os.Args[1] == "--duo-updated" {
		cleanupInstaller()
		if err := os.WriteFile("restarted", []byte("ok"), 0600); err != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "--test-duo-parent" {
		exe, _ := os.Executable()
		b, err := os.ReadFile(exe)
		if err != nil {
			panic(err)
		}
		data, digest := testArchive(append(b, []byte("new-client")...), "")
		if err = launchInstaller(exe, data, digest, os.Getpid()); err != nil {
			panic(err)
		}
		return
	}
	os.Exit(m.Run())
}

func TestWindowsSelfUpdate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "星语")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "Duo.exe")
	exe, _ := os.Executable()
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, b, 0700); err != nil {
		t.Fatal(err)
	}
	parent := exec.Command(path, "--test-duo-parent")
	parent.Dir = dir
	if err = parent.Run(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		if _, err = os.Stat(filepath.Join(dir, "restarted")); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		t.Fatal("missing restart marker", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, append(b, []byte("new-client")...)) {
		t.Fatal("wrong executable", err)
	}
	for _, name := range clientFiles {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if stages, _ := filepath.Glob(filepath.Join(dir, ".duo-update-*")); len(stages) != 0 {
		t.Fatal(fmt.Sprint(stages))
	}
}

// Probe the actual helper window on Windows without starting another install.
func TestInstallProgressControl(t *testing.T) {
	err := withInstallProgress(func(report installProgress) error {
		report("正在替换客户端文件", len(clientFiles))
		class := wide("AstraVox.Install")
		barClass := wide("msctls_progress32")
		until := time.Now().Add(3 * time.Second)
		for time.Now().Before(until) {
			h := win("FindWindowW", uintptr(unsafe.Pointer(class)), 0)
			if h != 0 {
				bar := win("FindWindowExW", h, 0, uintptr(unsafe.Pointer(barClass)), 0)
				if bar != 0 && win("SendMessageW", bar, 0x408, 0, 0) == uintptr(len(clientFiles)*100/(2*len(clientFiles)+1)) {
					return nil
				}
			}
			time.Sleep(40 * time.Millisecond)
		}
		return fmt.Errorf("installation progress bar did not advance")
	})
	if err != nil {
		t.Fatal(err)
	}
}
