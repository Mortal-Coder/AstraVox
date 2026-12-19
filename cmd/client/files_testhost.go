//go:build !windows

package main

import "os"

// A test process can only select the fixture supplied when it was launched.
func chooseFile() (string, error) {
	if path := os.Getenv("DUO_TEST_FILE"); path != "" {
		return path, nil
	}
	return "", errPickerCancel
}
func downloads() (string, error) {
	if dir := os.Getenv("DUO_TEST_DOWNLOADS"); dir != "" {
		return dir, nil
	}
	return "", errSave
}
func showDownloads()            {}
func markDownload(string) error { return nil }
