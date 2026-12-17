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

func testArchive(exe []byte, extra string) ([]byte, string) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, file := range clientFiles {
		f, _ := z.Create("Duo-Client/" + file)
		if file == "Duo.exe" {
			f.Write(exe)
		} else {
			fmt.Fprint(f, "MZ", file)
		}
	}
	if extra != "" {
		f, _ := z.Create(extra)
		fmt.Fprint(f, "extra")
	}
	z.Close()
	return b.Bytes(), fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))
}

func TestClientSelection(t *testing.T) {
	for _, bad := range []string{"1.3.0", "1.2.9", "v2.0.0", "1.10.0-beta", "02.0.0", "2.0.1/../a", "2.0.0\n"} {
		if newer(bad, "1.3.0") {
			t.Fatal(bad)
		}
	}
	if !newer("1.10.0", "1.9.9") {
		t.Fatal("numeric comparison")
	}
	a := asset{ID: 123, Name: "Duo-Client-v1.3.0-Win64.zip", Digest: "sha256:" + strings.Repeat("0", 64), Size: 50}
	r := release{Tag: "v1.4.0", Assets: []asset{{Name: "Duo-Server-v1.4.0-Win64.zip"}, a}}
	c, err := selectClient(r)
	if err != nil || c.version != "1.3.0" || c.tag != r.Tag || c.url != "https://api.github.com/repositories/1495682863/releases/assets/123" {
		t.Fatal(c, err)
	}
	for _, invalid := range []release{{Tag: r.Tag, Draft: true, Assets: r.Assets}, {Tag: r.Tag, Prerelease: true, Assets: r.Assets}, {Tag: "v1.1.0", Assets: r.Assets}, {Tag: r.Tag, Assets: []asset{a, a}}, {Tag: r.Tag, Assets: []asset{{Name: a.Name}}}, {Tag: r.Tag, Assets: r.Assets[:1]}} {
		if _, err = selectClient(invalid); err == nil {
			t.Fatal(invalid)
		}
	}
}

func TestReleaseSource(t *testing.T) {
	for _, id := range []int64{0, -1} {
		a := asset{ID: id, Name: "Duo-Client-v1.4.2-Win64.zip", Digest: "sha256:" + strings.Repeat("0", 64), Size: 42}
		if _, err := selectClient(release{Tag: "v1.4.2", Assets: []asset{a}}); err == nil {
			t.Fatal("invalid asset ID", id)
		}
	}
	for _, tt := range []struct {
		src, dest string
		ok        bool
	}{
		{latestURL, "https://release-assets.githubusercontent.com/test", false},
		{releasesAPI + "/assets/123", "https://release-assets.githubusercontent.com/test", true},
		{releasesAPI + "/assets/123", "https://github.com/another/repo", false},
		{releasesAPI + "/assets/123", "https://release-assets.githubusercontent.com.example.org/test", false},
		{releasesAPI + "/assets/123", "http://release-assets.githubusercontent.com/test", false},
	} {
		src := httptest.NewRequest("GET", tt.src, nil)
		dst := httptest.NewRequest("GET", tt.dest, nil)
		if (updateHTTP.CheckRedirect(dst, []*http.Request{src}) == nil) != tt.ok {
			t.Fatal(tt)
		}
	}
	giteeSrc := httptest.NewRequest("GET", giteeDownloadBase+"v1.6.0/Duo-Client-v1.6.0-Win64.zip", nil)
	giteeAttach := httptest.NewRequest("GET", "https://gitee.com/wq333/AstraVox/attach_files/4193652/download/Duo-Client-v1.6.0-Win64.zip", nil)
	giteeCDN := httptest.NewRequest("GET", "https://foruda.gitee.com/attach_file/1797477474879992679/duo-client-v1.6.0-win64.zip?token=temporary", nil)
	if updateHTTP.CheckRedirect(giteeAttach, []*http.Request{giteeSrc}) != nil {
		t.Fatal("official Gitee attachment hop rejected")
	}
	if updateHTTP.CheckRedirect(giteeCDN, []*http.Request{giteeSrc, giteeAttach}) != nil {
		t.Fatal("official Gitee CDN hop rejected")
	}
	for _, tt := range []struct {
		dest string
		via  []*http.Request
	}{
		{"https://gitee.com.evil.example/wq333/AstraVox/attach_files/1/download/Duo-Client-v1.6.0-Win64.zip", []*http.Request{giteeSrc}},
		{"https://foruda.gitee.com/attach_file/1/other.zip", []*http.Request{giteeSrc, giteeAttach}},
		{"http://foruda.gitee.com/attach_file/1/duo-client-v1.6.0-win64.zip", []*http.Request{giteeSrc, giteeAttach}},
		{"https://foruda.gitee.com/attach_file/1/duo-client-v1.6.0-win64.zip", []*http.Request{giteeSrc}},
		{"https://foruda.gitee.com/attach_file/1/duo-client-v1.6.0-win64.zip", []*http.Request{giteeSrc, giteeAttach, giteeAttach}},
		{"https://foruda.gitee.com/attach_file/1/duo-client-v1.6.0-win64.zip", []*http.Request{httptest.NewRequest("GET", releasesAPI+"/assets/123", nil), giteeAttach}},
	} {
		if updateHTTP.CheckRedirect(httptest.NewRequest("GET", tt.dest, nil), tt.via) == nil {
			t.Fatal("accepted invalid redirect", tt.dest)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testResponse(req *http.Request, body []byte, length int64) *http.Response {
	return &http.Response{
		StatusCode: 200, Request: req, Header: make(http.Header), ContentLength: length,
		Body: io.NopCloser(bytes.NewReader(body)),
	}
}

func giteeFixture(next, name string) []byte {
	api, _ := json.Marshal(map[string]any{
		"tag_name": "v" + next, "prerelease": false,
		"assets": []map[string]string{{"name": name}, {"name": "SHA256SUMS.txt"}},
	})
	return api
}

func TestGiteeUpdateWithoutGitHub(t *testing.T) {
	data, hash := testArchive([]byte("MZgitee"), "")
	const next = "999.0.0"
	name := "Duo-Client-v" + next + "-Win64.zip"
	manifest := []byte(hash + "  " + name + "\n")
	api := giteeFixture(next, name)
	base := "https://gitee.com/wq333/AstraVox/releases/download/v" + next + "/"
	urls := []string{}
	u := updater{client: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		urls = append(urls, req.URL.String())
		switch req.URL.String() {
		case giteeLatestURL:
			return testResponse(req, api, int64(len(api))), nil
		case base + "SHA256SUMS.txt":
			return testResponse(req, manifest, int64(len(manifest))), nil
		case base + name:
			// A chunked response has no display total. Only bytes and the hash
			// decide whether the package is accepted.
			return testResponse(req, data, -1), nil
		}
		t.Fatalf("unexpected request %s", req.URL)
		return nil, nil
	})}}
	if err := u.run(context.Background(), "/updates/check", "", nil); err != nil {
		t.Fatal(err)
	}
	if u.next.version != next || u.next.name != name || u.next.digest != hash || u.next.size != 0 {
		t.Fatalf("bad Gitee candidate: %+v", u.next)
	}
	var events []updateResult
	if err := u.run(context.Background(), "/updates/download", next, func(phase string, received, total int64) {
		events = append(events, updateResult{Phase: phase, Received: received, Total: total})
	}); err != nil {
		t.Fatal(err)
	}
	if len(events) < 3 || events[0].Phase != "preparing" || events[1] != (updateResult{Phase: "downloading"}) {
		t.Fatalf("missing indeterminate start: %+v", events)
	}
	last := events[len(events)-1]
	if last != (updateResult{Phase: "verifying", Received: int64(len(data)), Total: int64(len(data))}) {
		t.Fatalf("bad verified progress: %+v", last)
	}
	installed := 0
	u.install = func(b []byte, digest string) error {
		installed++
		if !bytes.Equal(b, data) || digest != hash {
			t.Fatal("installed a different package")
		}
		return nil
	}
	if err := u.run(context.Background(), "/updates/install", next, nil); err != nil || installed != 1 {
		t.Fatal(err, installed)
	}
	for _, address := range urls {
		if !strings.HasPrefix(address, "https://gitee.com/") {
			t.Fatalf("GitHub contacted after a valid Gitee result: %s", address)
		}
	}
}

func TestGiteeDownloadFallsBackToGitHub(t *testing.T) {
	data, hash := testArchive([]byte("MZgithub"), "")
	const next = "999.0.0"
	name := "Duo-Client-v" + next + "-Win64.zip"
	manifest := []byte(hash + "  " + name + "\n")
	api := giteeFixture(next, name)
	base := "https://gitee.com/wq333/AstraVox/releases/download/v" + next + "/"
	broken := append([]byte(nil), data...)
	broken[len(broken)/2] ^= 1
	r := release{Tag: "v" + next, Assets: []asset{{ID: 456, Name: name, Digest: "sha256:" + hash, Size: int64(len(data))}}}
	githubJSON, _ := json.Marshal(r)
	urls := []string{}
	u := updater{client: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		urls = append(urls, req.URL.String())
		switch req.URL.String() {
		case giteeLatestURL:
			return testResponse(req, api, int64(len(api))), nil
		case base + "SHA256SUMS.txt":
			return testResponse(req, manifest, int64(len(manifest))), nil
		case base + name:
			return testResponse(req, broken, int64(len(broken))), nil
		case latestURL:
			return testResponse(req, githubJSON, int64(len(githubJSON))), nil
		case releasesAPI + "/assets/456":
			return testResponse(req, data, int64(len(data))), nil
		}
		t.Fatalf("unexpected request %s", req.URL)
		return nil, nil
	})}}
	if err := u.run(context.Background(), "/updates/check", "", nil); err != nil {
		t.Fatal(err)
	}
	var events []updateResult
	if err := u.run(context.Background(), "/updates/download", next, func(phase string, received, total int64) {
		events = append(events, updateResult{Phase: phase, Received: received, Total: total})
	}); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(u.archive, data) {
		t.Fatal("kept the failed Gitee bytes")
	}
	// The corrupted Gitee attempt reports its bytes, then the GitHub attempt
	// explicitly restarts at zero after a preparing event.
	reset := -1
	for i := 1; i < len(events); i++ {
		if events[i-1].Phase == "downloading" && events[i-1].Received == int64(len(broken)) &&
			events[i].Phase == "preparing" {
			reset = i
		}
	}
	if reset < 0 || reset+1 >= len(events) || events[reset+1] != (updateResult{Phase: "downloading", Total: int64(len(data))}) {
		t.Fatalf("fallback did not reset progress: %+v", events)
	}
	giteeArchive, githubMetadata := -1, -1
	for i, address := range urls {
		if address == base+name {
			giteeArchive = i
		}
		if address == latestURL {
			githubMetadata = i
		}
	}
	if giteeArchive < 0 || githubMetadata < 0 || giteeArchive > githubMetadata {
		t.Fatalf("wrong source order: %v", urls)
	}
	installed := 0
	u.install = func(b []byte, digest string) error {
		installed++
		if !bytes.Equal(b, data) || digest != hash {
			t.Fatal("installed a different package")
		}
		return nil
	}
	if err := u.run(context.Background(), "/updates/install", next, nil); err != nil || installed != 1 {
		t.Fatal(err, installed)
	}
}

func TestFallbackCannotReplaceSelectedPackage(t *testing.T) {
	data, hash := testArchive([]byte("MZselected"), "")
	const next = "999.0.0"
	name := "Duo-Client-v" + next + "-Win64.zip"
	manifest := []byte(hash + "  " + name + "\n")
	api := giteeFixture(next, name)
	base := "https://gitee.com/wq333/AstraVox/releases/download/v" + next + "/"
	giteeDown := false
	r := release{Tag: "v" + next, Assets: []asset{{
		ID: 456, Name: name, Digest: "sha256:" + strings.Repeat("a", 64), Size: int64(len(data)),
	}}}
	githubJSON, _ := json.Marshal(r)
	u := updater{client: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		switch req.URL.String() {
		case giteeLatestURL:
			if giteeDown {
				return nil, errors.New("Gitee unavailable")
			}
			return testResponse(req, api, int64(len(api))), nil
		case base + "SHA256SUMS.txt":
			return testResponse(req, manifest, int64(len(manifest))), nil
		case latestURL:
			return testResponse(req, githubJSON, int64(len(githubJSON))), nil
		}
		t.Fatalf("unexpected request %s", req.URL)
		return nil, nil
	})}}
	if err := u.run(context.Background(), "/updates/check", "", nil); err != nil {
		t.Fatal(err)
	}
	giteeDown = true
	if err := u.run(context.Background(), "/updates/download", next, nil); !errors.Is(err, errReleaseChanged) {
		t.Fatalf("got %v, want release conflict", err)
	}
	if len(u.archive) != 0 {
		t.Fatal("cached a package with a different digest")
	}
	installed := false
	u.install = func([]byte, string) error { installed = true; return nil }
	if err := u.run(context.Background(), "/updates/install", next, nil); err == nil || installed {
		t.Fatal("installed after source conflict")
	}
}

func TestGiteeInvalidManifestFallsBackToGitHub(t *testing.T) {
	const next = "999.0.0"
	name := "Duo-Client-v" + next + "-Win64.zip"
	hash := strings.Repeat("c", 64)
	api := giteeFixture(next, name)
	base := "https://gitee.com/wq333/AstraVox/releases/download/v" + next + "/"
	duplicate := []byte(hash + "  " + name + "\n" + hash + "  " + name + "\n")
	r := release{Tag: "v" + next, Assets: []asset{{ID: 456, Name: name, Digest: "sha256:" + hash, Size: 42}}}
	githubJSON, _ := json.Marshal(r)
	urls := []string{}
	c, err := latestClient(context.Background(), &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		urls = append(urls, req.URL.String())
		switch req.URL.String() {
		case giteeLatestURL:
			return testResponse(req, api, int64(len(api))), nil
		case base + "SHA256SUMS.txt":
			return testResponse(req, duplicate, int64(len(duplicate))), nil
		case latestURL:
			return testResponse(req, githubJSON, int64(len(githubJSON))), nil
		}
		t.Fatalf("unexpected request %s", req.URL)
		return nil, nil
	})})
	if err != nil || c.version != next || c.digest != hash || c.size != 42 {
		t.Fatal(c, err)
	}
	if len(urls) != 3 || urls[2] != latestURL {
		t.Fatalf("invalid Gitee manifest did not fall back: %v", urls)
	}
}

func TestUpdateBridge(t *testing.T) {
	data, hash := testArchive([]byte("MZtest"), "")
	const next = "999.0.0"
	a := asset{ID: 456, Name: "Duo-Client-v" + next + "-Win64.zip", Digest: "sha256:" + hash, Size: int64(len(data))}
	r := release{Tag: "v" + next, Assets: []asset{a}}
	u := updater{client: &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "" {
			t.Fatal("leaked local token")
		}
		var b []byte
		switch {
		case strings.HasPrefix(req.URL.String(), "https://gitee.com/"):
			return nil, errors.New("Gitee unavailable in this fixture")
		case req.URL.String() == "https://api.github.com/repositories/1495682863/releases/latest":
			if req.Header.Get("Accept") != "application/vnd.github+json" {
				t.Fatal("missing metadata header")
			}
			b, _ = json.Marshal(r)
		case strings.HasPrefix(req.URL.String(), releasesAPI+"/assets/"):
			if req.Header.Get("Accept") != "application/octet-stream" {
				t.Fatal("missing asset header")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(io.MultiReader(bytes.NewReader(data[:100]), bytes.NewReader(data[100:])))}, nil
		default:
			t.Fatal(req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(b))}, nil
	})}}
	installed := 0
	u.install = func(b []byte, d string) error {
		installed++
		if !bytes.Equal(b, data) || d != hash {
			t.Fatal("different package")
		}
		return nil
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1:49182/updates/check", nil)
	for _, headers := range [][2]string{{"", ""}, {"http://127.0.0.1:49182", "Bearer bad"}, {"https://example.org", "Bearer " + ticket}} {
		req.Header.Set("Origin", headers[0])
		req.Header.Set("Authorization", headers[1])
		w := httptest.NewRecorder()
		u.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	req.Header.Set("Origin", "http://127.0.0.1:49182")
	w := httptest.NewRecorder()
	u.ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), next) {
		t.Fatal(w.Body.String())
	}
	run := func(action string) error { return u.run(context.Background(), "/updates/"+action, next, nil) }
	if run("install") == nil || installed != 0 {
		t.Fatal("premature install")
	}
	data[0] ^= 1
	if run("download") == nil || run("install") == nil {
		t.Fatal("tampered zip accepted")
	}
	data[0] ^= 1
	if run("download") != nil || run("discard") != nil || run("install") == nil {
		t.Fatal("discard failed")
	}
	req.URL.Path = "/updates/download"
	req.Header.Set("X-Duo-Version", next)
	stream := httptest.NewRecorder()
	u.ServeHTTP(stream, req)
	if !stream.Flushed || stream.Header().Get("Content-Type") != "application/x-ndjson" {
		t.Fatal("no progress stream")
	}
	dec := json.NewDecoder(stream.Body)
	for _, want := range []updateResult{
		{Phase: "preparing"},
		{Phase: "preparing"},
		{Phase: "downloading", Total: a.Size},
		{Phase: "downloading", Received: 100, Total: a.Size},
		{Phase: "downloading", Received: a.Size, Total: a.Size},
		{Phase: "verifying", Received: a.Size, Total: a.Size},
		{Phase: "verified", Version: next},
	} {
		var got updateResult
		if err := dec.Decode(&got); err != nil || got != want {
			t.Fatalf("got %+v, want %+v, err %v", got, want, err)
		}
	}
	if run("install") != nil || run("install") == nil || installed != 1 {
		t.Fatal("expected exactly one install")
	}
	r.Assets[0].ID++
	if run("download") != nil {
		t.Fatal("asset locator change rejected the same package")
	}
	r.Assets[0].ID--
	r.Assets[0].Size++
	if run("download") == nil {
		t.Fatal("changed asset")
	}
	bad, d := testArchive([]byte("MZtest"), "../unexpected")
	if _, err := unpackClient(bad, d); err == nil {
		t.Fatal("unexpected path")
	}
}

func TestReplaceRollback(t *testing.T) {
	for _, failure := range []string{"none", "locked", "launch"} {
		t.Run(failure, func(t *testing.T) {
			dir := t.TempDir()
			stage, _ := os.MkdirTemp(dir, ".duo-update-")
			files := map[string][]byte{}
			for _, f := range clientFiles {
				files[f] = []byte("new")
				if f == "README.txt" {
					continue
				}
				if failure == "locked" && f == "Duo.exe" {
					os.Mkdir(filepath.Join(dir, f), 0700)
					continue
				}
				os.WriteFile(filepath.Join(dir, f), []byte("old"), 0600)
			}
			os.WriteFile(filepath.Join(dir, "custom.txt"), []byte("keep"), 0600)
			steps := 0
			err := replaceClient(stage, files, func() error {
				if failure == "launch" {
					return errors.New("could not restart")
				}
				return nil
			}, func(_ string, n int) {
				if n < steps || n > steps+1 {
					t.Fatal("invalid progress", n)
				}
				steps = n
			})
			if (steps == 2*len(clientFiles)+1) != (failure == "none") {
				t.Fatal("false completion", steps)
			}
			if (err == nil) != (failure == "none") {
				t.Fatal(err)
			}
			for _, f := range clientFiles {
				if failure == "locked" && f == "Duo.exe" {
					continue
				}
				b, err := os.ReadFile(filepath.Join(dir, f))
				if failure != "none" && f == "README.txt" && os.IsNotExist(err) {
					continue
				}
				if err != nil || failure == "none" && string(b) != "new" || failure != "none" && string(b) != "old" {
					t.Fatal(f, string(b), err)
				}
			}
			if b, _ := os.ReadFile(filepath.Join(dir, "custom.txt")); string(b) != "keep" {
				t.Fatal("custom file changed")
			}
		})
	}
}
