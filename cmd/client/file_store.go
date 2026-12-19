package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"duo/internal/shared"
)

type incomingFile struct{ *os.File }

func newIncoming() (*incomingFile, error) {
	dir, err := downloads()
	if err != nil {
		return nil, err
	}
	return incomingAt(dir)
}
func incomingAt(dir string) (*incomingFile, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.CreateTemp(dir, ".astravox-*.part")
	if err != nil {
		return nil, err
	}
	return &incomingFile{f}, nil
}
func (f *incomingFile) cleanup() { f.Close(); os.Remove(f.Name()) }

// Publish only a fully verified file. Hard-link creation is atomic and never
// overwrites an existing target, even if another process races us.
func (f *incomingFile) commit(name string) (string, error) {
	if !shared.SafeFilename(name) || filepath.Base(name) != name || !filepath.IsLocal(name) {
		return "", errSave
	}
	if f.Sync() != nil || f.Close() != nil {
		return "", errSave
	}
	if markDownload(f.Name()) != nil {
		return "", errSave
	}
	ext := filepath.Ext(name)
	for i := 0; i < 1000; i++ {
		dest := name
		if i > 0 {
			dest = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, ext), i, ext)
		}
		err := os.Link(f.Name(), filepath.Join(filepath.Dir(f.Name()), dest))
		if err == nil {
			return dest, nil
		}
		if !os.IsExist(err) {
			return "", errSave
		}
	}
	return "", errSave
}
