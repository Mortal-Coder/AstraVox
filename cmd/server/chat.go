package main

import (
	"duo/internal/shared"
	"strings"
)

// Keep space for roster, avatar and mute events. Slow readers can miss chat
// without blocking voice forwarding or forcing anyone to leave the room.
func (p *Peer) queueChat(event shared.Msg) bool {
	if len(p.events) >= cap(p.events)-4 {
		return false
	}
	select {
	case p.events <- event:
		return true
	default:
		return false
	}
}

func (r *Room) chatMessage(from *Peer, msg shared.Msg, allowed bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !from.chat {
		return
	}
	reject := func(code string) { from.queueChat(shared.Msg{Type: "chatError", Code: code, ChatID: msg.ChatID}) }
	if !r.members[from] {
		reject("offline")
		return
	}
	if !allowed {
		reject("slow")
		return
	}
	if !shared.ValidChat(msg.Text, msg.TeamCode) {
		reject("invalid")
		return
	}
	// Relay legacy senders through the same log without holding the audio lock during I/O.
	if r.archive != nil {
		r.mu.Unlock()
		_, _, err := r.archive.add("legacy", shared.Token(), from.name, strings.TrimSpace(msg.Text), msg.TeamCode)
		r.mu.Lock()
		if err != nil {
			reject("storage")
			return
		}
	}
	event := shared.Msg{Type: "chat", Name: from.name, Text: strings.TrimSpace(msg.Text), TeamCode: msg.TeamCode}
	queued := 0
	for to, ready := range r.members {
		if ready && to != from && to.separate {
			queued++
		}
		if ready && to != from && to.chat {
			event.Slot = to.slot(from)
			if to.queueChat(event) {
				queued++
			}
		}
	}
	if queued == 0 && r.archive == nil {
		reject("unavailable")
		return
	}
	event.Slot = 0
	event.Self = true
	event.ChatID = msg.ChatID
	event.ChatPeers = queued
	from.queueChat(event)
}
