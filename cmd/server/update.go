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
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"duo"
	releaseinfo "duo/internal/release"
)

const releaseBase = "https://github.com/Mortal-Coder/AstraVox/releases/"
const giteeLatestURL = "https://gitee.com/api/v5/repos/wq333/AstraVox/releases/latest"
const giteeDownloadBase = "https://gitee.com/wq333/AstraVox/releases/download/"
const exeName = "DuoServer.exe"
const maxArchive = 32 << 20
const maxReleaseMetadata = 2 << 20
const checkAttemptTimeout = 20 * time.Second
const downloadAttemptTimeout = 120 * time.Second

var installedVersion = duo.ServerVersion()
var serverFiles = []string{"README.txt", "THIRD-PARTY.txt", "SHA256SUMS.txt", "install.bat", "start.bat", "stop.bat", "restart.bat", "uninstall.bat", "upgrade.bat", exeName}
var checksumRedirect = regexp.MustCompile("^" + regexp.QuoteMeta(releaseBase) + `download/(v[0-9]+\.[0-9]+\.[0-9]+)/SHA256SUMS\.txt$`)
var giteeReleasePath = regexp.MustCompile(`^/wq333/AstraVox/releases/download/v` + serverSemver + `/(Duo-(?:Client|Server)-v` + serverSemver + `-Win64\.zip|SHA256SUMS\.txt)$`)
var giteeAttachPath = regexp.MustCompile(`^/wq333/AstraVox/attach_files/[0-9]+/download/(Duo-(?:Client|Server)-v` + serverSemver + `-Win64\.zip|SHA256SUMS\.txt)$`)
var giteeCDNPath = regexp.MustCompile(`^/attach_file/[0-9]+/(duo-(?:client|server)-v` + serverSemver + `-win64\.zip|sha256sums\.txt)$`)

const serverSemver = `(?:0|[1-9][0-9]{0,8})\.(?:0|[1-9][0-9]{0,8})\.(?:0|[1-9][0-9]{0,8})`

type candidate struct{ version, name, digest, tag string }

func newer(a, b string) bool {
	return releaseinfo.Newer(a, b)
}

func parseRelease(data []byte, tag string) (candidate, error) {
	packages, err := releaseinfo.ParseChecksums(data)
	if err != nil {
		return candidate{}, errors.New("服务端校验清单有误")
	}
	p, err := releaseinfo.Select(packages, releaseinfo.Server)
	if err != nil {
		return candidate{}, errors.New("正式版中没有唯一的服务端安装包")
	}
	return candidate{p.Version, p.Name, p.Digest, tag}, nil
}

func (c candidate) packageID() releaseinfo.Package {
	return releaseinfo.Package{Kind: releaseinfo.Server, Version: c.version, Name: c.name, Digest: c.digest}
}

func sameServer(a, b candidate) bool {
	return releaseinfo.Same(a.packageID(), b.packageID())
}

// The release workflow publishes checksums next to the archives. Resolve
// latest once, then pin the download to that tag even if latest changes.
func fetchGitHubAsset(ctx context.Context, address string, limit int64) ([]byte, string, error) {
	tag := ""
	client := &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || r.URL.User != nil || len(via) > 3 {
			return errors.New("无效的下载重定向")
		}
		if len(via) == 1 && address == releaseBase+"latest/download/SHA256SUMS.txt" {
			m := checksumRedirect.FindStringSubmatch(r.URL.String())
			if m == nil {
				return errors.New("无法确认正式版标签，请检查仓库地址")
			}
			tag = m[1]
			return nil
		}
		if r.URL.Host != "release-assets.githubusercontent.com" && r.URL.Host != "objects.githubusercontent.com" {
			return errors.New("无效的附件来源")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("GitHub 返回 %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) == 0 || int64(len(b)) > limit {
		return nil, "", errors.New("下载内容不完整或过大")
	}
	return b, tag, nil
}

func giteeRedirect(r *http.Request, via []*http.Request) error {
	u := r.URL
	if len(via) == 0 || len(via) > 2 || u.Scheme != "https" || u.User != nil {
		return errors.New("无效的 Gitee 下载重定向")
	}
	first := via[0].URL
	if first.Scheme != "https" || first.User != nil || first.Host != "gitee.com" || !giteeReleasePath.MatchString(first.Path) {
		return errors.New("无效的 Gitee 附件来源")
	}
	if len(via) == 1 && u.Host == "gitee.com" && giteeAttachPath.MatchString(u.Path) {
		return nil
	}
	if len(via) == 2 && u.Host == "foruda.gitee.com" && giteeCDNPath.MatchString(u.Path) {
		return nil
	}
	return errors.New("无效的 Gitee 下载重定向")
}

func fetchGiteeAsset(ctx context.Context, address string, limit int64) ([]byte, error) {
	client := &http.Client{CheckRedirect: giteeRedirect}
	req, err := http.NewRequestWithContext(ctx, "GET", address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Gitee 返回 %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) == 0 || int64(len(b)) > limit {
		return nil, errors.New("下载内容不完整或过大")
	}
	return b, nil
}

func giteeRelease(ctx context.Context) (candidate, error) {
	data, err := fetchGiteeAsset(ctx, giteeLatestURL, maxReleaseMetadata)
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
		return candidate{}, errors.New("Gitee 发布信息有误")
	}
	tagVersion, ok := strings.CutPrefix(r.Tag, "v")
	if !ok || !releaseinfo.ValidVersion(tagVersion) {
		return candidate{}, errors.New("Gitee 正式版标签有误")
	}
	var name, version string
	for _, a := range r.Assets {
		kind, v, ok := releaseinfo.ParsePackageName(a.Name)
		if !ok || kind != releaseinfo.Server {
			continue
		}
		if name != "" || newer(v, tagVersion) {
			return candidate{}, errors.New("Gitee 正式版包含无效的服务端安装包")
		}
		name, version = a.Name, v
	}
	if name == "" {
		return candidate{}, errors.New("Gitee 正式版中没有服务端安装包")
	}
	manifest, err := fetchGiteeAsset(ctx, giteeDownloadBase+r.Tag+"/SHA256SUMS.txt", 16384)
	if err != nil {
		return candidate{}, err
	}
	c, err := parseRelease(manifest, r.Tag)
	if err != nil || c.name != name || c.version != version {
		return candidate{}, errors.New("Gitee 服务端校验清单与安装包不符")
	}
	return c, nil
}

func githubRelease(ctx context.Context) (candidate, error) {
	b, tag, err := fetchGitHubAsset(ctx, releaseBase+"latest/download/SHA256SUMS.txt", 16384)
	if err != nil {
		return candidate{}, err
	}
	if tag == "" {
		return candidate{}, errors.New("缺少正式版标签")
	}
	return parseRelease(b, tag)
}

// A valid answer from Gitee is final. GitHub is only queried after Gitee
// fails to provide a complete release and checksum manifest.
func latestServer(ctx context.Context) (candidate, error) {
	for _, resolve := range []func(context.Context) (candidate, error){giteeRelease, githubRelease} {
		if ctx.Err() != nil {
			return candidate{}, errors.New("无法从 Gitee 或 GitHub 检查服务端更新，请检查网络后重试")
		}
		attempt, cancel := context.WithTimeout(ctx, checkAttemptTimeout)
		c, err := resolve(attempt)
		cancel()
		if err == nil {
			return c, nil
		}
	}
	return candidate{}, errors.New("无法从 Gitee 或 GitHub 检查服务端更新，请检查网络后重试")
}

func checkRelease() (candidate, error) {
	fmt.Printf("当前服务端 v%s，正在检查最新正式版（优先 Gitee，失败时使用 GitHub）…\n", installedVersion)
	c, err := latestServer(context.Background())
	if err != nil {
		return c, err
	}
	fmt.Printf("Release %s · 服务端 v%s\n", c.tag, c.version)
	if !newer(c.version, installedVersion) {
		fmt.Println("没有更高的服务端版本。")
	} else {
		fmt.Println("有可用的服务端更新。")
	}
	return c, nil
}

func unpack(data []byte, digest string, dir string) error {
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != digest {
		return errors.New("服务端 ZIP 校验失败")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	allowed := map[string]string{}
	for _, name := range serverFiles {
		allowed["Duo-Server/"+name] = name
	}
	budget := uint64(64 << 20)
	for _, f := range z.File {
		name, ok := allowed[f.Name]
		if !ok || !f.Mode().IsRegular() || f.UncompressedSize64 == 0 || f.UncompressedSize64 > budget {
			return errors.New("压缩包包含重复、无效或非预期文件")
		}
		delete(allowed, f.Name)
		budget -= f.UncompressedSize64
		r, e := f.Open()
		if e != nil {
			return e
		}
		b, e := io.ReadAll(io.LimitReader(r, int64(f.UncompressedSize64)+1))
		r.Close()
		if e != nil || uint64(len(b)) != f.UncompressedSize64 {
			return errors.New("文件校验失败")
		}
		if e = os.WriteFile(filepath.Join(dir, name), b, 0700); e != nil {
			return e
		}
	}
	if len(allowed) != 0 {
		return errors.New("服务端包缺少必要文件")
	}
	return nil
}

var errServerReleaseChanged = errors.New("最新发布已变更，请重新检查服务端更新")

// downloadServer pins the package chosen during check and tries each source
// end to end. Bytes from a failed or disagreeing source are never unpacked.
func downloadServer(ctx context.Context, selected candidate) ([]byte, error) {
	resolvers := []func(context.Context) (candidate, error){giteeRelease, githubRelease}
	archives := []func(context.Context, candidate, int64) ([]byte, error){
		func(ctx context.Context, c candidate, limit int64) ([]byte, error) {
			return fetchGiteeAsset(ctx, giteeDownloadBase+c.tag+"/"+c.name, limit)
		},
		func(ctx context.Context, c candidate, limit int64) ([]byte, error) {
			b, _, err := fetchGitHubAsset(ctx, releaseBase+"download/"+c.tag+"/"+c.name, limit)
			return b, err
		},
	}
	conflict, badDigest := false, false
	for i, resolve := range resolvers {
		if ctx.Err() != nil {
			break
		}
		attempt, cancel := context.WithTimeout(ctx, downloadAttemptTimeout)
		c, err := resolve(attempt)
		if err == nil && newer(c.version, selected.version) {
			cancel()
			return nil, errServerReleaseChanged
		}
		if err == nil && !sameServer(c, selected) {
			conflict = true
			err = errServerReleaseChanged
		}
		if err == nil {
			var b []byte
			b, err = archives[i](attempt, c, maxArchive)
			if err == nil {
				sum := sha256.Sum256(b)
				if hex.EncodeToString(sum[:]) != selected.digest {
					badDigest = true
					err = errors.New("服务端 ZIP 校验失败")
				} else {
					cancel()
					return b, nil
				}
			}
		}
		cancel()
	}
	if conflict {
		return nil, errServerReleaseChanged
	}
	if badDigest {
		return nil, errors.New("服务端 ZIP 校验失败")
	}
	return nil, errors.New("无法从 Gitee 或 GitHub 下载服务端更新，请检查网络后重试")
}

type serviceControl interface {
	running() (bool, error)
	setRunning(bool) error
}

func upgrade(s serviceControl, exe string) error {
	c, err := checkRelease()
	if err != nil || !newer(c.version, installedVersion) {
		return err
	}
	fmt.Println("下载并校验", c.name)
	data, err := downloadServer(context.Background(), c)
	if err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	stage, err := os.MkdirTemp(dir, ".stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err = unpack(data, c.digest, stage); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	v, err := exec.CommandContext(ctx, filepath.Join(stage, exeName), "version").Output()
	if err != nil || strings.TrimSpace(string(v)) != c.version {
		return errors.New("服务端版本与压缩包不匹配，取消升级")
	}
	config, err := setup(dir, false)
	if err != nil {
		return err
	}
	if _, _, err = credentials(config); err != nil {
		return err
	}
	return replaceServer(s, dir, stage, prepareFiles)
}

// Preserve both the previous installation and the operator's running/stopped
// state. Only package files move. The room credentials are never staged.
func replaceServer(s serviceControl, dir, stage string, prepare func(string) error) error {
	wasRunning, err := s.running()
	if err != nil {
		return err
	}
	backup, err := os.MkdirTemp(dir, "backup-v"+installedVersion+"-")
	if err != nil {
		return err
	}
	if wasRunning {
		if err = s.setRunning(false); err != nil {
			return err
		}
	}
	fmt.Println("旧版备份目录", backup)
	var saved, installed []string
	rollback := func(cause error) error {
		var problem error
		if wasRunning {
			problem = s.setRunning(false)
		}
		if problem == nil {
			for _, name := range installed {
				problem = errors.Join(problem, os.Remove(filepath.Join(dir, name)))
			}
			for _, name := range saved {
				problem = errors.Join(problem, os.Rename(filepath.Join(backup, name), filepath.Join(dir, name)))
			}
			if wasRunning && problem == nil {
				problem = s.setRunning(true)
			}
		}
		if problem != nil {
			return fmt.Errorf("升级失败 %v，自动回退未完成，请检查 %s: %w", cause, backup, problem)
		}
		return fmt.Errorf("升级失败，已恢复旧版本: %w", cause)
	}
	for _, name := range serverFiles {
		target := filepath.Join(dir, name)
		if info, e := os.Lstat(target); e == nil {
			if !info.Mode().IsRegular() {
				return rollback(fmt.Errorf("不是常规文件 %s", name))
			}
			// SCM can report stopped just before the executable handle is released.
			for i := 0; i < 25; i++ {
				err = os.Rename(target, filepath.Join(backup, name))
				if err == nil {
					break
				}
				time.Sleep(120 * time.Millisecond)
			}
			if err != nil {
				return rollback(err)
			}
			saved = append(saved, name)
		} else if !os.IsNotExist(e) {
			return rollback(e)
		}
		if err = os.Rename(filepath.Join(stage, name), target); err != nil {
			return rollback(err)
		}
		installed = append(installed, name)
	}
	if err = prepare(filepath.Join(dir, exeName)); err != nil {
		return rollback(err)
	}
	if wasRunning {
		if err = s.setRunning(true); err != nil {
			return rollback(err)
		}
	}
	fmt.Println("服务端已升级，已保留配置和原有启停状态。")
	return nil
}
