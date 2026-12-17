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
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"duo"
	releaseinfo "duo/internal/release"
)

// Pin the repository identity so renaming the project cannot change the update source.
const releasesAPI = "https://api.github.com/repositories/1495682863/releases"
const latestURL = releasesAPI + "/latest"
const giteeRepo = "wq333/AstraVox"
const giteeLatestURL = "https://gitee.com/api/v5/repos/" + giteeRepo + "/releases/latest"
const giteeDownloadBase = "https://gitee.com/" + giteeRepo + "/releases/download/"
const maxPackage = 32 << 20
const maxManifest = 16384
const maxMetadata = 2 << 20

var clientVersion = duo.ClientVersion()
var invalidRelease = errors.New("发布包校验失败，请稍后重新检查或手动下载")
var errSourceUnavailable = errors.New("无法从 Gitee 或 GitHub 获取更新，请检查网络后重试")
var errReleaseChanged = errors.New("最新发布已变更，请重新检查更新")
var errIntegrity = errors.New("下载内容校验失败")

var (
	giteeReleasePath = regexp.MustCompile(`^/wq333/AstraVox/releases/download/v` + semverText + `/(Duo-(?:Client|Server)-v` + semverText + `-Win64\.zip|SHA256SUMS\.txt)$`)
	giteeAttachPath  = regexp.MustCompile(`^/wq333/AstraVox/attach_files/[0-9]+/download/(Duo-(?:Client|Server)-v` + semverText + `-Win64\.zip|SHA256SUMS\.txt)$`)
	giteeCDNPath     = regexp.MustCompile(`^/attach_file/[0-9]+/(duo-(?:client|server)-v` + semverText + `-win64\.zip|sha256sums\.txt)$`)
)

const semverText = `(?:0|[1-9][0-9]{0,8})\.(?:0|[1-9][0-9]{0,8})\.(?:0|[1-9][0-9]{0,8})`

func validHTTPS(u *url.URL) bool {
	return u.Scheme == "https" && u.User == nil && u.Host != ""
}

func allowedRedirect(r *http.Request, via []*http.Request) error {
	if len(via) == 0 || len(via) > 5 || !validHTTPS(r.URL) {
		return invalidRelease
	}
	first := via[0].URL
	target := r.URL
	switch {
	case first.String() == latestURL:
		return invalidRelease
	case strings.HasPrefix(first.String(), releasesAPI+"/assets/"):
		if target.Host != "release-assets.githubusercontent.com" && target.Host != "objects.githubusercontent.com" {
			return invalidRelease
		}
		return nil
	case validHTTPS(first) && first.Host == "gitee.com" && giteeReleasePath.MatchString(first.Path):
		if len(via) == 1 && target.Host == "gitee.com" && giteeAttachPath.MatchString(target.Path) {
			return nil
		}
		if len(via) == 2 && target.Host == "foruda.gitee.com" && giteeCDNPath.MatchString(target.Path) {
			return nil
		}
	}
	return invalidRelease
}

var updateHTTP = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
	return allowedRedirect(r, via)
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
	version, tag, name, url, digest string
	size                            int64
}

func newer(a, b string) bool {
	return releaseinfo.Newer(a, b)
}

func (c candidate) packageID() releaseinfo.Package {
	return releaseinfo.Package{Kind: releaseinfo.Client, Version: c.version, Name: c.name, Digest: c.digest}
}

func sameClient(a, b candidate) bool {
	return releaseinfo.Same(a.packageID(), b.packageID())
}

func selectClient(r release) (candidate, error) {
	tag, ok := strings.CutPrefix(r.Tag, "v")
	if !ok || r.Draft || r.Prerelease || !releaseinfo.ValidVersion(tag) {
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
		if a.ID <= 0 || c.version != "" || !releaseinfo.ValidVersion(v) || newer(v, tag) {
			return candidate{}, invalidRelease
		}
		digest, ok := strings.CutPrefix(a.Digest, "sha256:")
		raw, err := hex.DecodeString(digest)
		if !ok || err != nil || len(raw) != sha256.Size || a.Size < 1 || a.Size > maxPackage {
			return candidate{}, invalidRelease
		}
		c = candidate{
			version: v, tag: r.Tag, name: a.Name, digest: digest, size: a.Size,
			url: releasesAPI + "/assets/" + strconv.FormatInt(a.ID, 10),
		}
	}
	if c.version == "" {
		return c, invalidRelease
	}
	return c, nil
}

type reportProgress func(phase string, received, total int64)

const checkAttemptTimeout = 20 * time.Second
const downloadAttemptTimeout = 120 * time.Second

func fetchBytes(ctx context.Context, client *http.Client, address, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AstraVox/"+clientVersion)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("更新服务返回 %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) == 0 || int64(len(b)) > limit {
		return nil, errors.New("更新响应不完整或过大")
	}
	return b, nil
}

func giteeDownloadURL(tag, name string) string {
	return giteeDownloadBase + tag + "/" + name
}

func giteeClient(ctx context.Context, client *http.Client) (candidate, error) {
	data, err := fetchBytes(ctx, client, giteeLatestURL, "application/json", maxMetadata)
	if err != nil {
		return candidate{}, err
	}
	var r struct {
		Tag        string `json:"tag_name"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if json.Unmarshal(data, &r) != nil || r.Prerelease {
		return candidate{}, invalidRelease
	}
	tagVersion, ok := strings.CutPrefix(r.Tag, "v")
	if !ok || !releaseinfo.ValidVersion(tagVersion) {
		return candidate{}, invalidRelease
	}
	var name, version string
	for _, a := range r.Assets {
		kind, v, ok := releaseinfo.ParsePackageName(a.Name)
		if !ok || kind != releaseinfo.Client {
			continue
		}
		if name != "" || newer(v, tagVersion) {
			return candidate{}, invalidRelease
		}
		name, version = a.Name, v
	}
	if name == "" {
		return candidate{}, invalidRelease
	}
	// Gitee metadata does not expose a digest or size. The checksum manifest
	// beside the archive is this source's integrity record; size is a display
	// hint learned from the archive response.
	manifest, err := fetchBytes(ctx, client, giteeDownloadURL(r.Tag, "SHA256SUMS.txt"), "", maxManifest)
	if err != nil {
		return candidate{}, err
	}
	packages, err := releaseinfo.ParseChecksums(manifest)
	if err != nil {
		return candidate{}, err
	}
	pkg, err := releaseinfo.Select(packages, releaseinfo.Client)
	if err != nil || pkg.Name != name || pkg.Version != version {
		return candidate{}, invalidRelease
	}
	return candidate{
		version: pkg.Version, tag: r.Tag, name: pkg.Name, digest: pkg.Digest,
		url: giteeDownloadURL(r.Tag, pkg.Name),
	}, nil
}

func githubClient(ctx context.Context, client *http.Client) (candidate, error) {
	data, err := fetchBytes(ctx, client, latestURL, "application/vnd.github+json", maxMetadata)
	if err != nil {
		return candidate{}, err
	}
	var r release
	if json.Unmarshal(data, &r) != nil {
		return candidate{}, invalidRelease
	}
	return selectClient(r)
}

// latestClient treats a valid answer from either source as final. GitHub is
// only contacted when Gitee fails to provide a complete, valid release.
func latestClient(ctx context.Context, client *http.Client) (candidate, error) {
	for _, resolve := range []func(context.Context, *http.Client) (candidate, error){giteeClient, githubClient} {
		if ctx.Err() != nil {
			return candidate{}, errSourceUnavailable
		}
		attempt, cancel := context.WithTimeout(ctx, checkAttemptTimeout)
		c, err := resolve(attempt, client)
		cancel()
		if err == nil {
			return c, nil
		}
	}
	return candidate{}, errSourceUnavailable
}

func downloadArchive(ctx context.Context, client *http.Client, c candidate, report reportProgress) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AstraVox/"+clientVersion)
	req.Header.Set("Accept", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("更新服务返回 %d", resp.StatusCode)
	}
	limit := int64(maxPackage)
	if c.size > 0 {
		limit = c.size
	}
	if resp.ContentLength > maxPackage || c.size > 0 && resp.ContentLength > 0 && resp.ContentLength != c.size {
		return nil, errIntegrity
	}
	total := c.size
	if total == 0 && resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	var data bytes.Buffer
	var dest io.Writer = &data
	if report != nil {
		// A release-provided size or Content-Length is only a display total.
		// Integrity comes from the byte limit, exact length when known and hash.
		var last time.Time
		report("downloading", 0, total)
		dest = io.MultiWriter(&data, progressWriter(func() {
			received := int64(data.Len())
			if received <= limit && (received == limit || time.Since(last) >= 80*time.Millisecond) {
				report("downloading", received, total)
				last = time.Now()
			}
		}))
	}
	_, err = io.Copy(dest, io.LimitReader(resp.Body, limit+1))
	b := data.Bytes()
	if err != nil || len(b) == 0 || int64(len(b)) > limit || c.size > 0 && int64(len(b)) != c.size {
		return nil, errors.New("下载不完整或文件过大")
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != c.digest {
		return nil, errIntegrity
	}
	return b, nil
}

// io.MultiWriter calls this after appending the chunk to the archive buffer.
type progressWriter func()

func (tick progressWriter) Write(b []byte) (int, error) { tick(); return len(b), nil }

// downloadClient pins the package chosen by check. Each source resolves its
// own download and checksum. A source that no longer carries exactly that
// package cannot be mixed with another source's metadata or bytes.
func downloadClient(ctx context.Context, client *http.Client, selected candidate, report reportProgress) ([]byte, error) {
	conflict, badDigest := false, false
	for _, resolve := range []func(context.Context, *http.Client) (candidate, error){giteeClient, githubClient} {
		if ctx.Err() != nil {
			return nil, errSourceUnavailable
		}
		if report != nil {
			report("preparing", 0, 0)
		}
		attempt, cancel := context.WithTimeout(ctx, downloadAttemptTimeout)
		c, err := resolve(attempt, client)
		if err == nil && newer(c.version, selected.version) {
			cancel()
			return nil, errReleaseChanged
		}
		if err == nil && !sameClient(c, selected) {
			conflict = true
			err = errReleaseChanged
		}
		if err == nil {
			var b []byte
			b, err = downloadArchive(attempt, client, c, report)
			if err == nil {
				cancel()
				return b, nil
			}
			badDigest = badDigest || errors.Is(err, errIntegrity)
		}
		cancel()
	}
	if conflict {
		return nil, errReleaseChanged
	}
	if badDigest {
		return nil, invalidRelease
	}
	return nil, errSourceUnavailable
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
		b, err := downloadClient(ctx, u.client, u.next, report)
		if err != nil {
			return err
		}
		size := int64(len(b))
		if report != nil {
			report("verifying", size, size)
		}
		if _, err = unpackClient(b, u.next.digest); err != nil {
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
