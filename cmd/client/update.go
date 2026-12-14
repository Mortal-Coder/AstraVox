package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"duo"
)

// Pin the repository identity so renaming the project cannot change the update source.
const releasesAPI = "https://api.github.com/repositories/1495682863/releases"
const latestURL = releasesAPI + "/latest"
const maxPackage = 32 << 20

var clientVersion = duo.ClientVersion()
var semver = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
var invalidRelease = errors.New("发布包校验失败，请稍后重新检查或手动下载")
var updateHTTP = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
	u := r.URL
	if len(via) == 0 || via[0].URL.String() == latestURL || len(via) > 5 || u.Scheme != "https" || u.User != nil || (u.Host != "release-assets.githubusercontent.com" && u.Host != "objects.githubusercontent.com") {
		return invalidRelease
	}
	return nil
}}

type asset struct {
	ID     int64 `json:"id"`
	Name   string
	Digest string
	Size   int64
}
type release struct {
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Assets            []asset
}
type candidate struct {
	version, tag, url, digest string
	size                      int64
}

func newer(a, b string) bool {
	if !semver.MatchString(a) || !semver.MatchString(b) {
		return false
	}
	left, right := strings.Split(a, "."), strings.Split(b, ".")
	for i := range left {
		x, _ := strconv.Atoi(left[i])
		y, _ := strconv.Atoi(right[i])
		if x != y {
			return x > y
		}
	}
	return false
}

func selectClient(r release) (candidate, error) {
	tag, ok := strings.CutPrefix(r.Tag, "v")
	if !ok || r.Draft || r.Prerelease || !semver.MatchString(tag) {
		return candidate{}, invalidRelease
	}
	var c candidate
	for _, a := range r.Assets {
		v, ok := strings.CutPrefix(a.Name, "Duo-Client-v")
		if !ok {
			continue
		}
		v, ok = strings.CutSuffix(v, "-Win64.zip")
		if !ok {
			continue
		}
		// A server-only release can retain the previous client asset.
		if a.ID <= 0 || c.version != "" || !semver.MatchString(v) || newer(v, tag) {
			return candidate{}, invalidRelease
		}
		digest, ok := strings.CutPrefix(a.Digest, "sha256:")
		raw, err := hex.DecodeString(digest)
		if !ok || err != nil || len(raw) != sha256.Size || a.Size < 1 || a.Size > maxPackage {
			return candidate{}, invalidRelease
		}
		c = candidate{
			version: v, tag: r.Tag, digest: digest, size: a.Size,
			url: releasesAPI + "/assets/" + strconv.FormatInt(a.ID, 10),
		}
	}
	if c.version == "" {
		return c, invalidRelease
	}
	return c, nil
}

type reportProgress func(phase string, received, total int64)

func getReleaseData(ctx context.Context, client *http.Client, url string, limit int64, report reportProgress) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, invalidRelease
	}
	req.Header.Set("User-Agent", "AstraVox/"+clientVersion)
	if url == latestURL {
		req.Header.Set("Accept", "application/vnd.github+json")
	} else {
		req.Header.Set("Accept", "application/octet-stream")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("无法连接 GitHub，请检查网络后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode == 403 || resp.StatusCode == 429 {
		return nil, errors.New("GitHub 暂时限制请求，请稍后重试")
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub 返回 %d，请稍后重试", resp.StatusCode)
	}
	var data bytes.Buffer
	var dest io.Writer = &data
	if report != nil {
		// The expected size comes from the selected release, even for chunked HTTP.
		var last time.Time
		report("downloading", 0, limit)
		dest = io.MultiWriter(&data, progressWriter(func() {
			received := int64(data.Len())
			if received <= limit && (received == limit || time.Since(last) >= 80*time.Millisecond) {
				report("downloading", received, limit)
				last = time.Now()
			}
		}))
	}
	_, err = io.Copy(dest, io.LimitReader(resp.Body, limit+1))
	b := data.Bytes()
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("下载不完整或文件过大，请重试")
	}
	return b, nil
}

// io.MultiWriter calls this after appending the chunk to the archive buffer.
type progressWriter func()

func (tick progressWriter) Write(b []byte) (int, error) { tick(); return len(b), nil }

func latestClient(ctx context.Context, client *http.Client) (candidate, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	data, err := getReleaseData(ctx, client, latestURL, 2<<20, nil)
	if err != nil {
		return candidate{}, err
	}
	var r release
	if json.Unmarshal(data, &r) != nil {
		return candidate{}, invalidRelease
	}
	return selectClient(r)
}

var clientFiles = []string{"README.txt", "THIRD-PARTY.txt", "SHA256SUMS.txt", "WebView2Loader.dll", "Duo.exe"}

func unpackClient(data []byte, digest string) (map[string][]byte, error) {
	if fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return nil, invalidRelease
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(zr.File) != len(clientFiles) {
		return nil, invalidRelease
	}
	files := make(map[string][]byte)
	for _, f := range zr.File {
		name, ok := strings.CutPrefix(f.Name, "Duo-Client/")
		if !ok || !f.Mode().IsRegular() || files[name] != nil {
			return nil, invalidRelease
		}
		limit := int64(2 << 20)
		if name == "Duo.exe" {
			limit = maxPackage
		}
		if f.UncompressedSize64 == 0 || f.UncompressedSize64 > uint64(limit) {
			return nil, invalidRelease
		}
		rc, err := f.Open()
		if err != nil {
			return nil, invalidRelease
		}
		b, err := io.ReadAll(io.LimitReader(rc, limit+1))
		rc.Close()
		if err != nil || int64(len(b)) > limit {
			return nil, invalidRelease
		}
		files[name] = b
	}
	// Never use an archive-supplied path on disk.
	for _, name := range clientFiles {
		if len(files[name]) == 0 {
			return nil, invalidRelease
		}
	}
	for _, name := range []string{"Duo.exe", "WebView2Loader.dll"} {
		if !bytes.HasPrefix(files[name], []byte("MZ")) {
			return nil, invalidRelease
		}
	}
	return files, nil
}

type updater struct {
	mu      sync.Mutex
	client  *http.Client
	next    candidate
	archive []byte
	expires time.Time
	install func([]byte, string) error
}
type updateResult struct {
	Phase    string `json:"phase,omitempty"`
	Received int64  `json:"received,omitempty"`
	Total    int64  `json:"total,omitempty"`
	Version  string `json:"version,omitempty"`
	Error    string `json:"error,omitempty"`
}

// Only the ticket-authenticated main WebView may initiate an update. No URLs,
// paths, credentials or executable content are accepted from the UI.
func (u *updater) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Authorization") != "Bearer "+ticket {
		http.Error(w, "Denied", 403)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if !u.mu.TryLock() {
		http.Error(w, "Busy", 409)
		return
	}
	defer u.mu.Unlock()
	result := updateResult{}
	enc := json.NewEncoder(w)
	var report reportProgress
	if r.URL.Path == "/updates/download" {
		// Stream over the same authenticated POST. No polling or extra public endpoint.
		w.Header().Set("Content-Type", "application/x-ndjson")
		report = func(phase string, received, total int64) {
			enc.Encode(updateResult{Phase: phase, Received: received, Total: total})
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
		}
	}
	err := u.run(r.Context(), r.URL.Path, r.Header.Get("X-Duo-Version"), report)
	if report != nil && err == nil {
		result.Phase = "verified"
	}
	if err != nil {
		result.Error = err.Error()
	} else if newer(u.next.version, clientVersion) {
		result.Version = u.next.version
	}
	enc.Encode(result)
}
func (u *updater) run(ctx context.Context, path, version string, report reportProgress) error {
	switch path {
	case "/updates/check":
		u.archive = nil
		var err error
		u.next, err = latestClient(ctx, u.client)
		return err
	case "/updates/discard":
		u.archive = nil
		return nil
	}
	if version != u.next.version || !newer(version, clientVersion) {
		return invalidRelease
	}
	switch path {
	case "/updates/download":
		u.archive = nil
		if report != nil {
			report("preparing", 0, u.next.size)
		}
		c, err := latestClient(ctx, u.client)
		if err != nil {
			return err
		}
		if c != u.next {
			return errors.New("最新发布已变更，请重新检查更新")
		}
		ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
		defer cancel()
		b, err := getReleaseData(ctx, u.client, c.url, c.size, report)
		if err != nil {
			return err
		}
		if int64(len(b)) != c.size {
			return invalidRelease
		}
		if report != nil {
			report("verifying", c.size, c.size)
		}
		if _, err = unpackClient(b, c.digest); err != nil {
			return err
		}
		u.archive = b
		u.expires = time.Now().Add(2 * time.Minute)
		return nil
	case "/updates/install":
		b := u.archive
		u.archive = nil
		if len(b) == 0 || time.Now().After(u.expires) {
			return invalidRelease
		}
		return u.install(b, u.next.digest)
	}
	return invalidRelease
}
