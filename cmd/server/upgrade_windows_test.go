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
	base := releaseBase + "download/v1.5.1/"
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
	if len(os.Args) == 2 && (os.Args[1] == "upgrade" || os.Args[1] == "check") && os.Getenv("ASTRAVOX_TEST_SCM") == "1" {
		data, err := os.ReadFile(os.Getenv("ASTRAVOX_FIXTURE_ZIP"))
		if err != nil {
			panic(err)
		}
		installedVersion = "0.1.0"
		http.DefaultTransport = fixtureRelease{data}
		main()
		return
	}
	os.Exit(m.Run())
}

func testUpgradeScript(t *testing.T, dir string) {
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
	for _, args := range []string{"upgrade.bat check", "upgrade.bat"} {
		cmd := exec.Command("cmd.exe", "/d", "/c", args)
		out, e := cmd.CombinedOutput()
		t.Log(args, string(out))
		if e != nil {
			t.Fatal(e)
		}
		want := actual
		if args == "upgrade.bat check" {
			want = old
		}
		got, e := os.ReadFile(exeName)
		if e != nil || !bytes.Equal(got, want) {
			t.Fatal("wrong server after", args, e)
		}
	}
	if folders, _ := filepath.Glob(".astravox-update-*"); len(folders) > 0 {
		t.Fatal("updater still present")
	}
}
