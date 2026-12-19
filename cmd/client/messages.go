package main

import (
	"context"
	"time"

	"duo/internal/shared"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// A text connection never opens the microphone or negotiates a WebRTC seat.
// Keep heartbeats outside WebView2 so minimized windows stay connected.
func textChannel(local *websocket.Conn) {
	fail := func(code string) { shared.Write(local, shared.Msg{Type: "error", Code: code}) }
	hello, err := shared.Read(local, 10*time.Second)
	if err != nil || hello.Type != "subscribe" || !shared.ValidID(hello.Sender) {
		return
	}
	inv, err := shared.Parse(hello.Invite)
	if err != nil {
		fail("invalid")
		return
	}
	remote, code := dial(inv, "/messages")
	if remote == nil {
		fail(code)
		return
	}
	defer remote.CloseNow()
	files := newFileSession(local, remote)
	defer files.stop()
	if shared.Write(remote, shared.Msg{Type: "subscribe", Files: true, Name: hello.Name, Sender: hello.Sender, Epoch: hello.Epoch, Cursor: hello.Cursor}) != nil {
		return
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer remote.CloseNow()
		for {
			var m shared.Msg
			if wsjson.Read(context.Background(), local, &m) != nil {
				return
			}
			if m.Type == "fileCommand" {
				files.command(m)
				continue
			}
			if m.Type != "post" || !shared.ValidID(m.Nonce) || !shared.ValidChat(m.Text, m.TeamCode) {
				continue
			}
			if shared.Write(remote, shared.Msg{Type: "post", Text: m.Text, TeamCode: m.TeamCode, Nonce: m.Nonce}) != nil {
				return
			}
		}
	}()
	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if shared.Write(remote, shared.Msg{Type: "ping"}) != nil {
					remote.CloseNow()
					return
				}
			}
		}
	}()
	var epoch string
	for {
		m, err := shared.Read(remote, 32*time.Second)
		if err != nil {
			return
		}
		switch m.Type {
		case "fileUsers":
			files.roster(m)
			continue
		case "file":
			if m.File != nil && m.File.Valid() {
				files.signal(*m.File)
			}
			continue
		case "pong":
			continue
		case "begin":
			if epoch != "" || len(m.Epoch) != 43 || m.Cursor < 0 {
				return
			}
			epoch = m.Epoch
		case "messages", "synced":
			if epoch == "" || m.Epoch != epoch || len(m.Items) > 10 {
				return
			}
			for _, item := range m.Items {
				if !shared.ValidChat(item.Text, item.TeamCode) || item.Cursor <= 0 || item.At <= 0 || item.At >= 8640000000000000 || len([]rune(item.Name)) > 16 {
					return
				}
			}
		case "sent", "chatError":
			if !shared.ValidID(m.Nonce) {
				return
			}
		default:
			return
		}
		if shared.Write(local, m) != nil {
			return
		}
	}
}
