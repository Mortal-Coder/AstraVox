//go:build !windows

package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"os"
	"path/filepath"
)

// The Linux browser harness has no Windows profile. Only enable persistence
// inside an explicitly supplied temporary test directory with a test key.
func localChatStore() *historyStore {
	dir, key := os.Getenv("DUO_TEST_CHAT_DIR"), os.Getenv("DUO_TEST_CHAT_KEY")
	if dir == "" || key == "" {
		return &historyStore{}
	}
	digest := sha256.Sum256([]byte(key))
	block, _ := aes.NewCipher(digest[:])
	aead, _ := cipher.NewGCMWithRandomNonce(block)
	return &historyStore{dir: filepath.Join(dir, os.Getenv("DUO_TEST_PORT")), crypt: func(data []byte, encrypt bool) ([]byte, error) {
		if encrypt {
			return aead.Seal(nil, nil, data, nil), nil
		}
		return aead.Open(nil, nil, data, nil)
	}}
}
