package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

var stageName = regexp.MustCompile(`^\.duo-update-[0-9]+$`)
var writeError = errors.New("无法写入客户端目录，请解压到个人可写文件夹后重试")

// The helper is a copy of the running client. It never executes a downloaded
// helper, a shell or a path from the network.
func installUpdate(archive []byte, digest string) error {
	exe, err := os.Executable()
	if err != nil || !strings.EqualFold(filepath.Base(exe), "Duo.exe") {
		return errors.New("请保留文件名 Duo.exe 后再升级")
	}
	if err = launchInstaller(exe, archive, digest, os.Getpid()); err != nil {
		return err
	}
	quitApp()
	return nil
}

func launchInstaller(exe string, archive []byte, digest string, pid int) error {
	stage, err := os.MkdirTemp(filepath.Dir(exe), ".duo-update-")
	if err != nil {
		return writeError
	}
	success := false
	defer func() {
		if !success {
			os.RemoveAll(stage)
		}
	}()
	helper := filepath.Join(stage, "Apply.exe")
	body, err := os.ReadFile(exe)
	if err != nil || os.WriteFile(helper, body, 0700) != nil || os.WriteFile(filepath.Join(stage, "client.zip"), archive, 0600) != nil {
		return writeError
	}
	cmd := exec.Command(helper, "--apply-duo-update", strconv.Itoa(pid), digest)
	cmd.Dir = stage
	if err = cmd.Start(); err != nil {
		return errors.New("无法启动更新程序，请手动安装最新客户端")
	}
	success = true
	cmd.Process.Release()
	return nil
}

func updaterMode() bool {
	if len(os.Args) != 4 || os.Args[1] != "--apply-duo-update" {
		return false
	}
	exe, err := os.Executable()
	stage := filepath.Dir(exe)
	if err != nil || filepath.Base(exe) != "Apply.exe" || !stageName.MatchString(filepath.Base(stage)) {
		return true
	}
	pid, err := strconv.ParseUint(os.Args[2], 10, 32)
	if err != nil || pid == 0 {
		return true
	}
	if err = withInstallProgress(func(report installProgress) error {
		return applyUpdate(stage, uint32(pid), os.Args[3], report)
	}); err != nil {
		alert("更新未完成。请重新启动原目录的 Duo.exe。若启动失败，请从 GitHub Releases 完整解压客户端。备份位置为 " + filepath.Join(stage, "previous"))
	}
	return true
}

func applyUpdate(stage string, pid uint32, digest string, report installProgress) error {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err == nil {
		defer windows.CloseHandle(handle)
		if result, e := windows.WaitForSingleObject(handle, 30000); e != nil || result != windows.WAIT_OBJECT_0 {
			return errors.New("client still running")
		}
	} else if !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return err
	}
	report("正在校验安装包", 0)
	dir := filepath.Dir(stage)
	target := filepath.Join(dir, "Duo.exe")
	helper := filepath.Join(stage, "Apply.exe")
	old, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	running, err := os.ReadFile(helper)
	if err != nil || !bytes.Equal(old, running) {
		return invalidRelease
	}
	b, err := os.ReadFile(filepath.Join(stage, "client.zip"))
	if err != nil || len(b) > maxPackage {
		return invalidRelease
	}
	files, err := unpackClient(b, digest)
	if err != nil {
		return err
	}
	err = replaceClient(stage, files, func() error {
		cmd := exec.Command(target, "--duo-updated", filepath.Base(stage))
		cmd.Dir = dir
		if err := cmd.Start(); err != nil {
			return err
		}
		cmd.Process.Release()
		return nil
	}, report)
	if err == nil {
		os.RemoveAll(filepath.Join(stage, "previous"))
		os.Remove(filepath.Join(stage, "client.zip"))
	}
	return err
}

// Only remove the helper after its process has exited. Never recursively
// remove a command-line supplied directory.
func cleanupInstaller() {
	if len(os.Args) != 3 || os.Args[1] != "--duo-updated" || !stageName.MatchString(os.Args[2]) {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Join(filepath.Dir(exe), os.Args[2])
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return
	}
	for i := 0; i < 60; i++ {
		if err = os.Remove(filepath.Join(dir, "Apply.exe")); err == nil || os.IsNotExist(err) {
			if os.Remove(dir) == nil {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
}
