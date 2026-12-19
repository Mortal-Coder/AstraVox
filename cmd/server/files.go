package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sort"
	"sync"

	"duo/internal/shared"
	"github.com/coder/websocket"
)

// One hub per authenticated room. A slow endpoint cannot hold the room lock
// during a network write. Disconnecting invalidates its routing ID immediately.
type fileHub struct {
	mu    sync.Mutex
	users map[string]*fileEndpoint
}
type fileEndpoint struct {
	shared.FilePeer
	out chan shared.Msg
}

func (h *fileHub) join(name string) *fileEndpoint {
	var b [16]byte
	rand.Read(b[:])
	u := &fileEndpoint{shared.FilePeer{ID: hex.EncodeToString(b[:]), Name: name}, make(chan shared.Msg, 32)}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.users == nil {
		h.users = make(map[string]*fileEndpoint)
	}
	h.users[u.ID] = u
	h.roster()
	return u
}
func (h *fileHub) leave(u *fileEndpoint) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.users, u.ID)
	h.roster()
}
func (u *fileEndpoint) queue(m shared.Msg) bool {
	select {
	case u.out <- m:
		return true
	default:
		return false
	}
}
func (h *fileHub) roster() {
	peers := make([]shared.FilePeer, 0, len(h.users))
	for _, u := range h.users {
		peers = append(peers, u.FilePeer)
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].ID < peers[j].ID })
	for _, u := range h.users {
		u.queue(shared.Msg{Type: "fileUsers", Code: u.ID, FilePeers: peers})
	}
}
func (h *fileHub) route(from *fileEndpoint, f shared.FileSignal) {
	if !f.Valid() {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.users[from.ID] != from || f.Peer == from.ID {
		return
	}
	to := h.users[f.Peer]
	target := f.Peer
	f.Peer = from.ID
	if to == nil || !to.queue(shared.Msg{Type: "file", File: &f}) {
		from.queue(shared.Msg{Type: "file", File: &shared.FileSignal{Action: "busy", ID: f.ID, Peer: target}})
	}
}
func (u *fileEndpoint) write(ctx context.Context, ws *websocket.Conn) {
	for {
		select {
		case <-ctx.Done():
			return
		case m := <-u.out:
			if shared.Write(ws, m) != nil {
				ws.CloseNow()
				return
			}
		}
	}
}
