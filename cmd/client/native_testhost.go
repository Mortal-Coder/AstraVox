//go:build !windows

// Linux harness only. Tests supply simulated button states on stdin.
package main

import (
	"fmt"
	"os"
	"sync/atomic"
)

const devMode = true

var fakeKey atomic.Uint32

func alert(s string) { fmt.Println(s) }
func launch(s string) error {
	fmt.Println(s)
	if os.Getenv("DUO_TEST_PORT") != "" {
		go func() {
			var k uint32
			for {
				if _, err := fmt.Fscan(os.Stdin, &k); err != nil {
					return
				}
				if k == 999 {
					action("toggle")
				} else if k == 998 {
					action("deafen")
				} else {
					fakeKey.Store(k)
				}
			}
		}()
	}
	return nil
}

var tempInvite atomic.Value

func saveInvite(s string) error   { tempInvite.Store(s); return nil }
func loadInvite() (string, error) { s, _ := tempInvite.Load().(string); return s, nil }

func restoreHidden()           {}
func pressed(key uintptr) bool { return fakeKey.Load() == uint32(key) }
func hideWindow() bool         { return false }
func raiseExisting() bool      { return false }

func bindHotkeys(s string) string { return "" }
func openSettings(close bool)     {}
func quitApp()                    {}

func updaterMode() bool                  { return false }
func cleanupInstaller()                  {}
func installUpdate([]byte, string) error { return invalidRelease }
func refreshOverlay() bool               { return true }

func notifyChat(count uint32) {}
