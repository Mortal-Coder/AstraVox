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
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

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
		switch req.URL.String() {
		case "https://api.github.com/repositories/1495682863/releases/latest":
			if req.Header.Get("Accept") != "application/vnd.github+json" {
				t.Fatal("missing metadata header")
			}
			b, _ = json.Marshal(r)
		case "https://api.github.com/repositories/1495682863/releases/assets/456":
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
		{Phase: "preparing", Total: a.Size},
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
	if run("download") == nil {
		t.Fatal("accepted a different asset ID")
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
