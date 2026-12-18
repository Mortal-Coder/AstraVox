package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"duo"
)

// Only the test executable gets a deterministic Release. The ZIP contains
// the real server built by the lifecycle test. Never contact GitHub in CI.
type fixtureRelease struct{ zip []byte }

func (f fixtureRelease) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.String(), "https://gitee.com/") {
		return nil, errors.New("Gitee unavailable in the lifecycle fixture")
	}
	resp := &http.Response{Request: r, Header: make(http.Header), StatusCode: 200}
	base := releaseBase + "download/v1.8.1/"
	name := "Duo-Server-v" + duo.ServerVersion() + "-Win64.zip"
	var data []byte
	switch r.URL.String() {
	case releaseBase + "latest/download/SHA256SUMS.txt":
		resp.StatusCode = 302
		resp.Header.Set("Location", base+"SHA256SUMS.txt")
	case base + "SHA256SUMS.txt":
		data = fmt.Appendf(nil, "%x  %s\n", sha256.Sum256(f.zip), name)
	case base + name:
		data = f.zip
	default:
		return nil, fmt.Errorf("unexpected request")
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp, nil
}

func TestMain(m *testing.M) {
	// The SCM starts our temporary fixture binary in its own environment.
	if len(os.Args) == 2 && os.Args[1] == "service" {
		main()
		return
	}
	if len(os.Args) == 2 && os.Getenv("ASTRAVOX_TEST_SCM") == "1" {
		switch os.Args[1] {
		case "start", "install", "stop", "uninstall":
			main()
			return
		case "upgrade", "check", "version":
		default:
			os.Exit(m.Run())
		}
		data, err := os.ReadFile(os.Getenv("ASTRAVOX_FIXTURE_ZIP"))
		if err != nil {
			panic(err)
		}
		if os.Getenv("ASTRAVOX_FIXTURE_CURRENT") != "1" {
			installedVersion = "0.1.0"
		}
		if os.Args[1] == "version" {
			fmt.Println(installedVersion)
			return
		}
		http.DefaultTransport = fixtureRelease{data}
		main()
		return
	}
	os.Exit(m.Run())
}

func testUpgradeScript(t *testing.T, dir string, s controller, live bool, verify func(bool)) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	var actual []byte
	for _, name := range serverFiles {
		f, err := z.Create("Duo-Server/" + name)
		if err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if name == exeName {
			actual = data
		}
		if _, err = f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "fixture.zip")
	if err := os.WriteFile(archive, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASTRAVOX_FIXTURE_ZIP", archive)
	me, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(me)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(exeName, old, 0700); err != nil {
		t.Fatal(err)
	}
	if live {
		if err := s.setRunning(true); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args string, success bool) {
		t.Helper()
		cmd := exec.Command("cmd.exe", "/d", "/c", args)
		out, e := cmd.CombinedOutput()
		t.Log("initially running", live, args, string(out))
		if (e == nil) != success {
			t.Fatal("unexpected exit status", args, e)
		}
		if folders, _ := filepath.Glob(".astravox-update-*"); len(folders) > 0 {
			t.Fatal("updater still present")
		}
	}
	initial, err := s.Query()
	if err != nil {
		t.Fatal(err)
	}
	run("upgrade.bat check", true)
	verify(live)
	t.Setenv("ASTRAVOX_FIXTURE_CURRENT", "1")
	run("upgrade.bat", true)
	verify(live)
	t.Setenv("ASTRAVOX_FIXTURE_CURRENT", "0")
	if err := os.WriteFile(archive, []byte("not a zip"), 0600); err != nil {
		t.Fatal(err)
	}
	run("upgrade.bat", false)
	verify(live)
	after, err := s.Query()
	if err != nil || initial.ProcessId != after.ProcessId {
		t.Fatal("checks or bad archive restarted the server", err)
	}
	if got, e := os.ReadFile(exeName); e != nil || !bytes.Equal(got, old) {
		t.Fatal("unexpected replacement", e)
	}
	if err := os.WriteFile(archive, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if !live {
		// Simulate the first upgrade from a server without a chat database.
		if err := os.Rename("chat-data", "fixture-previous-chat"); err != nil {
			t.Fatal(err)
		}
	}
	run("upgrade.bat", true)
	verify(true)
	if _, err := os.Stat(filepath.Join("chat-data", "chat.db")); err != nil {
		t.Fatal(err)
	}
	if got, e := os.ReadFile(exeName); e != nil || !bytes.Equal(got, actual) {
		t.Fatal("upgrade did not install the expected binary", e)
	}
}
