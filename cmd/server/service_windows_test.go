package main

import (
	"bytes"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc/mgr"
)

// Explicit opt-in only on a disposable Windows runner. Refuse to touch an
// existing installation, regardless of its path.
func TestWindowsServiceLifecycle(t *testing.T) {
	if os.Getenv("ASTRAVOX_TEST_SCM") != "1" {
		t.Skip("requires disposable Windows runner")
	}
	m, err := mgr.Connect()
	if err != nil {
		t.Fatal(err)
	}
	defer m.Disconnect()
	if svc, e := m.OpenService(serviceName); !errors.Is(e, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		if svc != nil {
			svc.Close()
		}
		t.Fatal("expected no existing service", e)
	}
	dir := filepath.Join(t.TempDir(), "星语 Server !")
	if err = os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, exeName)
	build := exec.Command("go", "build", "-buildvcs=false", "-o", exe, ".")
	if b, e := build.CombinedOutput(); e != nil {
		t.Fatal(e, string(b))
	}
	for _, name := range serverFiles {
		if !strings.HasSuffix(name, ".bat") {
			continue
		}
		b, e := os.ReadFile(filepath.Join("../../scripts/server", name))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, name), b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	t.Chdir(dir)
	t.Setenv("ASTRAVOX_NOPAUSE", "1")
	call := func(action string) {
		t.Helper()
		cmd := exec.Command("cmd.exe", "/d", "/c", action+".bat")
		cmd.Stdin = strings.NewReader("127.0.0.1\r\n")
		b, e := cmd.CombinedOutput()
		t.Log(action, string(b))
		if e != nil {
			logs, _ := os.ReadFile("server.log")
			info, _ := exec.Command("sc.exe", "queryex", serviceName).CombinedOutput()
			t.Fatal(e, string(logs), string(info))
		}
	}
	read := func(name string) []byte {
		b, e := os.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	defer exec.Command(exe, "uninstall").Run()
	call("install")
	if !bytes.HasPrefix(read(filepath.Join("chat-data", "chat.db")), []byte("SQLite format 3")) {
		t.Fatal("service did not create chat database")
	}
	secret, invite := read("server.json"), read("invite.txt")
	if len(invite) < 70 {
		t.Fatal("no invite")
	}
	service, e := m.OpenService(serviceName)
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		if service != nil {
			service.Close()
		}
	}()
	s := controller{service}
	cfg, e := s.Config()
	if e != nil || cfg.StartType != mgr.StartAutomatic || !strings.EqualFold(cfg.ServiceStartName, `NT AUTHORITY\LocalService`) {
		t.Fatal(e, cfg.ServiceStartName)
	}
	verify := func(want bool) {
		t.Helper()
		active, e := s.running()
		if e != nil || active != want {
			t.Fatal("wrong SCM state", active, e)
		}
		c, e := net.Dial("tcp4", "127.0.0.1:48320")
		if e == nil {
			c.Close()
		}
		if (e == nil) != want {
			t.Fatal("wrong port state", e)
		}
		if !bytes.Equal(secret, read("server.json")) || !bytes.Equal(invite, read("invite.txt")) {
			t.Fatal("room changed")
		}
	}
	verify(true)
	call("stop")
	verify(false)
	call("stop")
	call("start")
	verify(true)
	for i := 0; i < 5; i++ {
		call("restart")
		verify(true)
	}
	call("install")
	verify(true)
	// Exercise a live replacement, then induce a real SCM restart failure.
	for _, bad := range []bool{false, true} {
		stage := t.TempDir()
		for _, name := range serverFiles {
			data := []byte("test")
			if strings.HasSuffix(name, ".bat") || name == exeName {
				data = read(name)
			}
			if name == exeName && bad {
				data = []byte("bad image")
			}
			if err = os.WriteFile(filepath.Join(stage, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		err = replaceServer(s, dir, stage, prepareFiles)
		if (err != nil) != bad {
			t.Fatal("unexpected upgrade result", err)
		}
		verify(true)
	}
	// Test the batch entry points with both initial states. They must only
	// stop an active service after the package is verified.
	for _, live := range []bool{false, true} {
		call("stop")
		testUpgradeScript(t, dir, s, live, verify)
		verify(true)
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
	service = nil // release our handle so SCM can finish deleting the service
	call("uninstall")
	if remaining, err := m.OpenService(serviceName); !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		if remaining != nil {
			remaining.Close()
		}
		t.Fatal("service still registered", err)
	}
	call("uninstall")
	if !bytes.HasPrefix(read(filepath.Join("chat-data", "chat.db")), []byte("SQLite format 3")) {
		t.Fatal("uninstall removed chat database")
	}
	if !bytes.Equal(secret, read("server.json")) || !bytes.Equal(invite, read("invite.txt")) {
		t.Fatal("uninstall removed room data")
	}
}
