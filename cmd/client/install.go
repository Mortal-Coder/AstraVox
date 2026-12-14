package main

import (
	"errors"
	"os"
	"path/filepath"
)

type installProgress func(string, int)

// The staging directory is on the target volume. Keep the old files until the
// complete replacement is in place and the new process has started.
func replaceClient(stage string, files map[string][]byte, start func() error, report installProgress) (err error) {
	dir := filepath.Dir(stage)
	backup := filepath.Join(stage, "previous")
	if err = os.Mkdir(backup, 0700); err != nil {
		return err
	}
	for i, name := range clientFiles {
		if err = os.WriteFile(filepath.Join(stage, name), files[name], 0700); err != nil {
			return err
		}
		report("正在写入更新文件", i+1)
	}
	for i, name := range clientFiles {
		target := filepath.Join(dir, name)
		old := filepath.Join(backup, name)
		info, e := os.Lstat(target)
		exists := e == nil
		if exists {
			if !info.Mode().IsRegular() {
				return errors.New("unexpected file type")
			}
			if err = os.Rename(target, old); err != nil {
				return err
			}
		} else if !os.IsNotExist(e) {
			return e
		}
		// Defers run in reverse order, also covering a failed move of the new file.
		defer func() {
			if err == nil {
				return
			}
			if exists {
				if e := os.Rename(old, target); e != nil {
					err = errors.Join(err, e)
				}
			} else {
				os.Remove(target)
			}
		}()
		if err = os.Rename(filepath.Join(stage, name), target); err != nil {
			return err
		}
		report("正在替换客户端文件", len(clientFiles)+i+1)
	}
	report("正在启动星语", 2*len(clientFiles))
	if err = start(); err == nil {
		report("已启动新版本", 2*len(clientFiles)+1)
	}
	return err
}
