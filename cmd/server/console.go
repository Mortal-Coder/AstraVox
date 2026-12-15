//go:build !windows

package main

import "errors"

func prepareFiles(exe string) error    { return errors.New("仅 Windows 支持升级") }
func manage(path, action string) error { return errors.New("请在 Windows 上管理系统服务") }
