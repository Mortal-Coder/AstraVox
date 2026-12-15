package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseCheck(t *testing.T) {
	sum := strings.Repeat("f", 64)
	good := sum + "  Duo-Server-v1.10.0-Win64.zip\r\n"
	c, err := parseRelease([]byte(sum+"  Duo-Client-v2.0.0-Win64.zip\n"+good), "v2.0.0")
	if err != nil || c.version != "1.10.0" || !newer(c.version, "1.9.1") || newer(c.version, c.version) || newer("1.9.0", c.version) {
		t.Fatal(c, err)
	}
	for _, bad := range []string{good + good, good[1:], strings.Replace(good, "1.10.0", "1.10.0-beta", 1), strings.Replace(good, "Duo-Server", "../Duo-Server", 1), ""} {
		if _, err := parseRelease([]byte(bad), "v2.0.0"); err == nil {
			t.Fatal("invalid manifest")
		}
	}
}

func TestServerPackage(t *testing.T) {
	for _, extra := range []string{"", "../server.json", "server.json", "invite.txt", exeName} {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for _, name := range append(append([]string{}, serverFiles...), extra) {
			if name == "" {
				continue
			}
			f, e := z.Create("Duo-Server/" + name)
			if e != nil {
				t.Fatal(e)
			}
			fmt.Fprint(f, "test")
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if unpack(buf.Bytes(), "bad", t.TempDir()) == nil {
			t.Fatal("bad hash")
		}
		err := unpack(buf.Bytes(), fmt.Sprintf("%x", sha256.Sum256(buf.Bytes())), t.TempDir())
		if (err == nil) != (extra == "") {
			t.Fatal(extra, err)
		}
	}
}

type testControl struct{ active, failStart bool }

func (s *testControl) running() (bool, error) { return s.active, nil }
func (s *testControl) setRunning(on bool) error {
	if on && s.failStart {
		s.failStart = false
		return errors.New("startup failure")
	}
	s.active = on
	return nil
}

func TestUpgradeRollback(t *testing.T) {
	for _, mode := range []string{"running", "stopped", "fail-start", "fail-copy", "fail-prepare"} {
		t.Run(mode, func(t *testing.T) {
			dir, stage := t.TempDir(), t.TempDir()
			write := func(dir, name, value string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			for _, name := range serverFiles {
				write(dir, name, "old")
				if name != exeName || mode != "fail-copy" {
					write(stage, name, "new")
				}
			}
			write(dir, "invite.txt", "room")
			write(dir, "server.json", "secret")
			before := mode != "stopped"
			s := &testControl{active: before, failStart: mode == "fail-start"}
			err := replaceServer(s, dir, stage, func(string) error {
				if mode == "fail-prepare" {
					return errors.New("prepare")
				}
				return nil
			})
			bad := strings.HasPrefix(mode, "fail")
			if bad != (err != nil) || before != s.active {
				t.Fatal(err, s.active)
			}
			verify := func(name, value string) {
				b, e := os.ReadFile(filepath.Join(dir, name))
				if e != nil || string(b) != value {
					t.Fatal(name, string(b), e)
				}
			}
			verify("invite.txt", "room")
			verify("server.json", "secret")
			for _, name := range serverFiles {
				if bad {
					verify(name, "old")
				} else {
					verify(name, "new")
				}
			}
		})
	}
}
