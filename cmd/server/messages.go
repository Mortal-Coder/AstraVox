package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"duo/internal/shared"
	"github.com/coder/websocket"
	"golang.org/x/time/rate"
)

// Follow the committed log, rather than maintaining a second per-client queue.
// Subscribe before querying so a commit at the end of catch-up cannot be lost.
func (a *archive) follow(ctx context.Context, ws *websocket.Conn, hello shared.Msg) {
	defer ws.CloseNow()
	var head int64
	if err := a.db.QueryRow("SELECT coalesce(max(id),0) FROM messages").Scan(&head); err != nil {
		return
	}
	after := hello.Cursor
	if hello.Epoch != a.epoch || after < 0 || after > head {
		after = 0
	}
	if shared.Write(ws, shared.Msg{Type: "begin", Epoch: a.epoch, Cursor: after}) != nil {
		return
	}
	synced := false
	for ctx.Err() == nil {
		a.mu.Lock()
		changed := a.changed
		a.mu.Unlock()
		items, err := a.page(after, hello.Sender)
		if err != nil {
			return
		}
		if len(items) > 0 {
			after = items[len(items)-1].Cursor
			page := shared.Msg{Type: "messages", Items: items, Epoch: a.epoch, Cursor: after}
			if !synced {
				data, _ := json.Marshal(page)
				if a.bandwidth.WaitN(ctx, len(data)) != nil {
					return
				}
			}
			if shared.Write(ws, page) != nil {
				return
			}
		}
		if !synced && (after >= head || len(items) == 0) {
			if shared.Write(ws, shared.Msg{Type: "synced", Cursor: after, Epoch: a.epoch}) != nil {
				return
			}
			synced = true
		}
		if len(items) < pageSize {
			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
		}
	}
}
func (r *Room) messages(ws *websocket.Conn) {
	hello, err := shared.Read(ws, 10*time.Second)
	name := strings.TrimSpace(hello.Name)
	if err != nil || hello.Type != "subscribe" || !validNickname(name) || !shared.ValidID(hello.Sender) {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var files *fileEndpoint
	if hello.Files && shared.ValidChat(name, true) {
		files = r.files.join(name)
		defer r.files.leave(files)
		go files.write(ctx, ws)
	}
	fileLimit := rate.NewLimiter(2, 8)
	go r.archive.follow(ctx, ws, hello)
	limit := rate.NewLimiter(1, 4)
	flood := rate.NewLimiter(8, 20)
	for {
		m, err := shared.Read(ws, 35*time.Second)
		if err != nil || !flood.Allow() {
			return
		}
		if m.Type == "ping" {
			if shared.Write(ws, shared.Msg{Type: "pong"}) != nil {
				return
			}
			continue
		}
		if m.Type == "file" && files != nil && m.File != nil {
			if fileLimit.Allow() {
				r.files.route(files, *m.File)
			}
			continue
		}
		if m.Type != "post" || !shared.ValidID(m.Nonce) {
			return
		}
		reply := shared.Msg{Type: "chatError", Nonce: m.Nonce}
		switch {
		case !limit.Allow():
			reply.Code = "slow"
		case !shared.ValidChat(m.Text, m.TeamCode):
			reply.Code = "invalid"
		default:
			text := strings.TrimSpace(m.Text)
			id, fresh, err := r.archive.add(hello.Sender, m.Nonce, name, text, m.TeamCode)
			if err != nil {
				reply.Code = "storage"
				break
			}
			reply.Type = "sent"
			reply.Cursor = id
			if fresh {
				// Older clients only listen for live messages on their voice socket.
				event := shared.Msg{Type: "chat", Name: name, Text: text, TeamCode: m.TeamCode}
				r.mu.Lock()
				for p, active := range r.members {
					if active && p.chat {
						p.queueChat(event)
					}
				}
				r.mu.Unlock()
			}
		}
		if shared.Write(ws, reply) != nil {
			return
		}
	}
}
