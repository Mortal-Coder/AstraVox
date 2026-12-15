package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"duo"
)

const releaseBase = "https://github.com/Mortal-Coder/AstraVox/releases/"
const exeName = "DuoServer.exe"
const maxArchive = 32 << 20

var installedVersion = duo.ServerVersion()
var serverFiles = []string{"README.txt", "THIRD-PARTY.txt", "SHA256SUMS.txt", "install.bat", "start.bat", "stop.bat", "restart.bat", "uninstall.bat", "upgrade.bat", exeName}
var serverLine = regexp.MustCompile(`^([a-f0-9]{64})  (Duo-Server-v((?:0|[1-9][0-9]{0,7})\.(?:0|[1-9][0-9]{0,7})\.(?:0|[1-9][0-9]{0,7}))-Win64\.zip)$`)
var checksumRedirect = regexp.MustCompile("^" + regexp.QuoteMeta(releaseBase) + `download/(v[0-9]+\.[0-9]+\.[0-9]+)/SHA256SUMS\.txt$`)

type candidate struct{ version, name, digest, tag string }

func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		l, _ := strconv.Atoi(x[i])
		r, _ := strconv.Atoi(y[i])
		if l != r {
			return l > r
		}
	}
	return false
}

func parseRelease(data []byte, tag string) (candidate, error) {
	var c candidate
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if !strings.Contains(line, "Duo-Server-") {
			continue
		}
		parts := serverLine.FindStringSubmatch(line)
		if parts == nil || c.name != "" {
			return candidate{}, errors.New("服务端校验清单有误")
		}
		c = candidate{parts[3], parts[2], parts[1], tag}
	}
	if c.name == "" {
		return c, errors.New("正式版中没有服务端安装包")
	}
	return c, nil
}

// The release workflow publishes checksums next to the archives. Resolve
// latest once, then pin the download to that tag even if latest changes.
func fetchAsset(url string, limit int64) ([]byte, string, error) {
	tag := ""
	client := &http.Client{Timeout: 120 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || r.URL.User != nil || len(via) > 3 {
			return errors.New("无效的下载重定向")
		}
		if len(via) == 1 && url == releaseBase+"latest/download/SHA256SUMS.txt" {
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
	resp, err := client.Get(url)
	if err != nil {
		return nil, "", fmt.Errorf("无法下载 GitHub Release，请检查网络和代理: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) == 0 || int64(len(b)) > limit {
		return nil, "", errors.New("下载内容不完整或过大")
	}
	return b, tag, nil
}

func checkRelease() (candidate, error) {
	fmt.Printf("当前服务端 v%s，正在检查 GitHub 最新正式版…\n", installedVersion)
	b, tag, err := fetchAsset(releaseBase+"latest/download/SHA256SUMS.txt", 16384)
	if err != nil {
		return candidate{}, err
	}
	if tag == "" {
		return candidate{}, errors.New("缺少正式版标签")
	}
	c, err := parseRelease(b, tag)
	if err != nil {
		return c, err
	}
	fmt.Printf("Release %s · 服务端 v%s\n", tag, c.version)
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
	data, _, err := fetchAsset(releaseBase+"download/"+c.tag+"/"+c.name, maxArchive)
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
