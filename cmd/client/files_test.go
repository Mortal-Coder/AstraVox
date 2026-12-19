package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"duo/internal/shared"
	"github.com/pion/webrtc/v4"
)

// Wire just the two SDP envelopes in memory. The actual payload must reach a
// different PeerConnection over real UDP, DTLS and SCTP on both Windows and Linux.
func TestFileDataChannel(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	dir := t.TempDir()
	name := "游戏录像 01.bin"
	payload := make([]byte, 2<<20+37)
	rand.Read(payload)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, payload, 0600); err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := incomingAt(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.cleanup()
	job := func(sender bool) *transfer {
		return &transfer{ctx: ctx, info: shared.FileSignal{ID: deviceID(), Peer: deviceID(), Filename: name, Size: int64(len(payload))}, sending: sender,
			session: &fileSession{ui: func(shared.Msg) error { return nil }}, inbox: make(chan shared.FileSignal, 2)}
	}
	a, b := job(true), job(false)
	wire := func(other *transfer) func(shared.Msg) error {
		return func(m shared.Msg) error {
			if m.Type != "file" || m.File == nil || !m.File.Valid() || m.File.SDP == "" || m.File.Size != 0 || m.File.Filename != "" {
				t.Error("unexpected data in signaling")
				return errNoLink
			}
			other.inbox <- *m.File
			return nil
		}
	}
	a.session.remote = wire(b)
	b.session.remote = wire(a)
	results := make(chan error, 2)
	go func() { results <- a.connect(src, nil, true) }()
	go func() { results <- b.connect(nil, dst, true) }()
	for range 2 {
		if err := <-results; err != nil {
			t.Error(err)
			cancel()
		}
	}
	if t.Failed() {
		return
	}
	if b.info.Filename != "游戏录像 01 (1).bin" {
		t.Fatal("overwriting existing file")
	}
	got, err := os.ReadFile(filepath.Join(dir, b.info.Filename))
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatal("data mismatch", err)
	}
	if runtime.GOOS == "windows" {
		mark, err := os.ReadFile(filepath.Join(dir, b.info.Filename) + ":Zone.Identifier")
		if err != nil || !strings.Contains(string(mark), "ZoneId=3") {
			t.Fatal("missing Internet zone marker", err)
		}
	}
}
func TestFileRejectAndCleanup(t *testing.T) {
	for _, which := range []string{"digest", "size", "oversize", "cancel"} {
		t.Run(which, func(t *testing.T) {
			dir := t.TempDir()
			dst, err := incomingAt(dir)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			tr := transfer{ctx: ctx, info: shared.FileSignal{Size: 3, Filename: "x.dat"}}
			p := filePipe{incoming: make(chan webrtc.DataChannelMessage, 2)}
			chunk := []byte("123")
			switch which {
			case "size":
				chunk = chunk[:2]
			case "oversize":
				chunk = []byte("1234")
			case "cancel":
				cancel()
			}
			p.incoming <- webrtc.DataChannelMessage{Data: chunk}
			p.incoming <- webrtc.DataChannelMessage{IsString: true, Data: []byte("bad")}
			if err = tr.download(&p, dst); err != errVerify && err != context.Canceled {
				t.Fatal(err)
			}
			dst.cleanup()
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal("partial file left", err)
			}
		})
	}
}
func TestFileConsent(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tr := &transfer{ctx: ctx, info: shared.FileSignal{ID: deviceID(), Peer: deviceID()}, inbox: make(chan shared.FileSignal, 4)}
	s := fileSession{active: tr, peers: map[string]string{tr.info.Peer: "A"}}
	f := tr.info
	f.Action = "accept"
	f.Peer = deviceID()
	s.signal(f)
	if len(tr.inbox) > 0 {
		t.Fatal("unrelated peer accepted")
	}
	f.Peer = tr.info.Peer
	s.signal(f)
	s.command(shared.Msg{Code: "reject", File: &f})
	if _, err := tr.wait("local-accept", time.Second); err != errDeclined {
		t.Fatal("remote action cannot confer local consent", err)
	}
}
