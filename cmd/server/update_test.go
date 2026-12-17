package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseCheck(t *testing.T) {
	sum := strings.Repeat("f", 64)
	good := sum + "  Duo-Server-v1.10.0-Win64.zip\r\n"
	c, err := parseRelease([]byte(sum+"  Duo-Client-v2.0.0-Win64.zip\n"+good), "v2.0.0")
	if err != nil || c.version != "1.10.0" || !newer(c.version, "1.9.1") || newer(c.version, c.version) || newer("1.9.0", c.version) {
		t.Fatal(c, err)
	}
	for _, bad := range []string{good + good, good[1:], strings.Replace(good, "1.10.0", "1.10.0-beta", 1), strings.Replace(good, "Duo-Server", "../Duo-Server", 1), ""} {
		if _, err := parseRelease([]byte(bad), "v2.0.0"); err == nil {
			t.Fatal("invalid manifest")
		}
	}
}

type serverTransport func(*http.Request) (*http.Response, error)

func (f serverTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func useServerTransport(t *testing.T, transport http.RoundTripper) {
	t.Helper()
	old := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = old })
}

func serverResponse(req *http.Request, status int, body []byte, length int64) *http.Response {
	return &http.Response{
		StatusCode: status, Request: req, Header: make(http.Header), ContentLength: length,
		Body: io.NopCloser(bytes.NewReader(body)),
	}
}

func serverFixtureZip(t *testing.T) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range serverFiles {
		f, err := z.Create("Duo-Server/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte("MZfixture")); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes(), fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
}

func serverGiteeAPI(t *testing.T, next, name string) []byte {
	t.Helper()
	api, err := json.Marshal(map[string]any{
		"tag_name": "v" + next, "prerelease": false,
		"assets": []map[string]string{{"name": name}, {"name": "SHA256SUMS.txt"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return api
}

func TestServerPrefersGitee(t *testing.T) {
	data, hash := serverFixtureZip(t)
	const next = "999.0.0"
	name := "Duo-Server-v" + next + "-Win64.zip"
	api := serverGiteeAPI(t, next, name)
	manifest := []byte(hash + "  " + name + "\n")
	base := giteeDownloadBase + "v" + next + "/"
	var urls []string
	useServerTransport(t, serverTransport(func(req *http.Request) (*http.Response, error) {
		urls = append(urls, req.URL.String())
		switch req.URL.String() {
		case giteeLatestURL:
			return serverResponse(req, 200, api, int64(len(api))), nil
		case base + "SHA256SUMS.txt":
			return serverResponse(req, 200, manifest, int64(len(manifest))), nil
		case base + name:
			return serverResponse(req, 200, data, -1), nil
		}
		t.Fatalf("unexpected request %s", req.URL)
		return nil, nil
	}))
	c, err := latestServer(context.Background())
	if err != nil || c.version != next || c.name != name || c.digest != hash || c.tag != "v"+next {
		t.Fatalf("bad Gitee candidate: %+v %v", c, err)
	}
	got, err := downloadServer(context.Background(), c)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal(err)
	}
	for _, address := range urls {
		if !strings.HasPrefix(address, "https://gitee.com/") {
			t.Fatalf("GitHub contacted after a valid Gitee result: %s", address)
		}
	}
}

func TestServerGiteePackageFailureFallsBack(t *testing.T) {
	data, hash := serverFixtureZip(t)
	const next = "999.0.0"
	name := "Duo-Server-v" + next + "-Win64.zip"
	api := serverGiteeAPI(t, next, name)
	manifest := []byte(hash + "  " + name + "\n")
	giteeBase := giteeDownloadBase + "v" + next + "/"
	githubChecksum := releaseBase + "download/v" + next + "/SHA256SUMS.txt"
	githubArchive := releaseBase + "download/v" + next + "/" + name
	broken := append([]byte(nil), data...)
	broken[len(broken)/2] ^= 1
	var urls []string
	useServerTransport(t, serverTransport(func(req *http.Request) (*http.Response, error) {
		urls = append(urls, req.URL.String())
		switch req.URL.String() {
		case giteeLatestURL:
			return serverResponse(req, 200, api, int64(len(api))), nil
		case giteeBase + "SHA256SUMS.txt":
			return serverResponse(req, 200, manifest, int64(len(manifest))), nil
		case giteeBase + name:
			return serverResponse(req, 200, broken, int64(len(broken))), nil
		case releaseBase + "latest/download/SHA256SUMS.txt":
			resp := serverResponse(req, http.StatusFound, nil, 0)
			resp.Header.Set("Location", githubChecksum)
			return resp, nil
		case githubChecksum:
			return serverResponse(req, 200, manifest, int64(len(manifest))), nil
		case githubArchive:
			return serverResponse(req, 200, data, int64(len(data))), nil
		}
		t.Fatalf("unexpected request %s", req.URL)
		return nil, nil
	}))
	c, err := latestServer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got, err := downloadServer(context.Background(), c)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal(err)
	}
	giteeArchive, githubMetadata := -1, -1
	for i, address := range urls {
		if address == giteeBase+name {
			giteeArchive = i
		}
		if address == releaseBase+"latest/download/SHA256SUMS.txt" {
			githubMetadata = i
		}
	}
	if giteeArchive < 0 || githubMetadata < 0 || giteeArchive > githubMetadata {
		t.Fatalf("wrong source order: %v", urls)
	}
}

func TestServerFallbackRefusesDifferentPackage(t *testing.T) {
	_, hash := serverFixtureZip(t)
	const next = "999.0.0"
	name := "Duo-Server-v" + next + "-Win64.zip"
	api := serverGiteeAPI(t, next, name)
	giteeManifest := []byte(hash + "  " + name + "\n")
	otherManifest := []byte(strings.Repeat("b", 64) + "  " + name + "\n")
	giteeBase := giteeDownloadBase + "v" + next + "/"
	githubChecksum := releaseBase + "download/v" + next + "/SHA256SUMS.txt"
	giteeDown := false
	useServerTransport(t, serverTransport(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case giteeLatestURL:
			if giteeDown {
				return nil, errors.New("Gitee unavailable")
			}
			return serverResponse(req, 200, api, int64(len(api))), nil
		case giteeBase + "SHA256SUMS.txt":
			return serverResponse(req, 200, giteeManifest, int64(len(giteeManifest))), nil
		case releaseBase + "latest/download/SHA256SUMS.txt":
			resp := serverResponse(req, http.StatusFound, nil, 0)
			resp.Header.Set("Location", githubChecksum)
			return resp, nil
		case githubChecksum:
			return serverResponse(req, 200, otherManifest, int64(len(otherManifest))), nil
		}
		t.Fatalf("unexpected request %s", req.URL)
		return nil, nil
	}))
	c, err := latestServer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	giteeDown = true
	if _, err = downloadServer(context.Background(), c); !errors.Is(err, errServerReleaseChanged) {
		t.Fatalf("got %v, want release conflict", err)
	}
}

func TestUpgradeUnavailableLeavesServiceRunning(t *testing.T) {
	old := installedVersion
	installedVersion = "0.1.0"
	t.Cleanup(func() { installedVersion = old })
	useServerTransport(t, serverTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	}))
	control := &testControl{active: true}
	if err := upgrade(control, filepath.Join(t.TempDir(), exeName)); err == nil || !control.active {
		t.Fatal("failed check changed the service", err, control.active)
	}
}

func TestGiteeRedirectPolicy(t *testing.T) {
	src := httptest.NewRequest("GET", giteeDownloadBase+"v1.6.0/Duo-Server-v1.4.0-Win64.zip", nil)
	attach := httptest.NewRequest("GET", "https://gitee.com/wq333/AstraVox/attach_files/4193652/download/Duo-Server-v1.4.0-Win64.zip", nil)
	cdn := httptest.NewRequest("GET", "https://foruda.gitee.com/attach_file/1797477474879992679/duo-server-v1.4.0-win64.zip?token=temporary", nil)
	if giteeRedirect(attach, []*http.Request{src}) != nil || giteeRedirect(cdn, []*http.Request{src, attach}) != nil {
		t.Fatal("official Gitee redirect rejected")
	}
	for _, tt := range []struct {
		dest string
		via  []*http.Request
	}{
		{"https://gitee.com.evil.example/wq333/AstraVox/attach_files/1/download/Duo-Server-v1.4.0-Win64.zip", []*http.Request{src}},
		{"https://foruda.gitee.com/attach_file/1/other.zip", []*http.Request{src, attach}},
		{"http://foruda.gitee.com/attach_file/1/duo-server-v1.4.0-win64.zip", []*http.Request{src, attach}},
		{"https://foruda.gitee.com/attach_file/1/duo-server-v1.4.0-win64.zip", []*http.Request{src}},
		{"https://foruda.gitee.com/attach_file/1/duo-server-v1.4.0-win64.zip", []*http.Request{httptest.NewRequest("GET", releaseBase+"download/v1.6.0/Duo-Server-v1.4.0-Win64.zip", nil), attach}},
	} {
		if giteeRedirect(httptest.NewRequest("GET", tt.dest, nil), tt.via) == nil {
			t.Fatal("accepted invalid Gitee redirect", tt.dest)
		}
	}
}

func TestServerPackage(t *testing.T) {
	for _, extra := range []string{"", "../server.json", "server.json", "invite.txt", exeName} {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for _, name := range append(append([]string{}, serverFiles...), extra) {
			if name == "" {
				continue
			}
			f, e := z.Create("Duo-Server/" + name)
			if e != nil {
				t.Fatal(e)
			}
			fmt.Fprint(f, "test")
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if unpack(buf.Bytes(), "bad", t.TempDir()) == nil {
			t.Fatal("bad hash")
		}
		err := unpack(buf.Bytes(), fmt.Sprintf("%x", sha256.Sum256(buf.Bytes())), t.TempDir())
		if (err == nil) != (extra == "") {
			t.Fatal(extra, err)
		}
	}
}

type testControl struct{ active, failStart bool }

func (s *testControl) running() (bool, error) { return s.active, nil }
func (s *testControl) setRunning(on bool) error {
	if on && s.failStart {
		s.failStart = false
		return errors.New("startup failure")
	}
	s.active = on
	return nil
}

func TestUpgradeRollback(t *testing.T) {
	for _, mode := range []string{"running", "stopped", "fail-start", "fail-copy", "fail-prepare"} {
		t.Run(mode, func(t *testing.T) {
			dir, stage := t.TempDir(), t.TempDir()
			write := func(dir, name, value string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range serverFiles {
				write(dir, name, "old")
				if name != exeName || mode != "fail-copy" {
					write(stage, name, "new")
				}
			}
			write(dir, "invite.txt", "room")
			write(dir, "server.json", "secret")
			before := mode != "stopped"
			s := &testControl{active: before, failStart: mode == "fail-start"}
			err := replaceServer(s, dir, stage, func(string) error {
				if mode == "fail-prepare" {
					return errors.New("prepare")
				}
				return nil
			})
			bad := strings.HasPrefix(mode, "fail")
			if bad != (err != nil) || before != s.active {
				t.Fatal(err, s.active)
			}
			verify := func(name, value string) {
				b, e := os.ReadFile(filepath.Join(dir, name))
				if e != nil || string(b) != value {
					t.Fatal(name, string(b), e)
				}
			}
			verify("invite.txt", "room")
			verify("server.json", "secret")
			for _, name := range serverFiles {
				if bad {
					verify(name, "old")
				} else {
					verify(name, "new")
				}
			}
		})
	}
}
