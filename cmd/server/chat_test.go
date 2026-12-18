package main

import (
	"duo/internal/shared"
	"testing"
)

func chatPeer(name string, seat int) *Peer {
	return &Peer{chat: true, name: name, seat: seat, events: make(chan shared.Msg, eventBacklog)}
}
func nextChatEvent(t *testing.T, p *Peer) shared.Msg {
	t.Helper()
	select {
	case m := <-p.events:
		return m
	default:
		t.Fatal("missing event for", p.name)
		return shared.Msg{}
	}
}
func TestRoomChat(t *testing.T) {
	for _, n := range []int{2, 4, 5} {
		room := &Room{capacity: n, members: map[*Peer]bool{}}
		sender := chatPeer("小北", n-1)
		room.members[sender] = true
		for i := 0; i < n-1; i++ {
			room.members[chatPeer("玩家", i)] = true
		}
		room.notifyLocked()
		room.chatMessage(sender, shared.Msg{Type: "chat", ChatID: 23, Text: "  0003-AB  ", TeamCode: true, Name: "伪造", Self: true, Slot: 88, ChatPeers: 88, Invite: "secret"}, true)
		for p := range room.members {
			if roster := nextChatEvent(t, p); roster.Type != "peer" || roster.ChatPeers != n-1 {
				t.Fatal(roster)
			}
			msg := nextChatEvent(t, p)
			if msg.Type != "chat" || msg.Name != sender.name || !msg.TeamCode || msg.Text != "0003-AB" || msg.Invite != "" {
				t.Fatal(msg)
			}
			if p == sender {
				if !msg.Self || msg.ChatID != 23 || msg.ChatPeers != n-1 {
					t.Fatal(msg)
				}
			} else if msg.Self || msg.ChatID != 0 || msg.ChatPeers != 0 || msg.Slot != n-2 {
				t.Fatal(msg)
			}
		}
	}
}
func TestChatMixedRoom(t *testing.T) {
	a, b, legacy, slow, joining := chatPeer("a", 0), chatPeer("b", 1), chatPeer("old", 2), chatPeer("busy", 3), chatPeer("new", 4)
	legacy.chat = false
	room := &Room{capacity: 5, members: map[*Peer]bool{a: true, b: true, legacy: true, slow: true, joining: false}}
	room.notifyLocked()
	for p, n := range map[*Peer]int{a: 2, b: 2, legacy: 0, slow: 2} {
		if m := nextChatEvent(t, p); m.ChatPeers != n {
			t.Fatal(m)
		}
	}
	for len(slow.events) < eventBacklog-4 {
		slow.events <- shared.Msg{}
	}
	send := func(s string, allowed bool, code string) {
		t.Helper()
		room.chatMessage(a, shared.Msg{Text: s, ChatID: 7}, allowed)
		m := nextChatEvent(t, a)
		if m.ChatID != 7 || m.Code != code || (code != "" && m.Type != "chatError") || (code == "" && m.ChatPeers != 1) {
			t.Fatal(m)
		}
	}
	send(" ", true, "invalid")
	send("abc", false, "slow")
	send("ok", true, "")
	if m := nextChatEvent(t, b); m.Text != "ok" {
		t.Fatal(m)
	}
	room.members[b] = false
	send("alone", true, "unavailable")
	room.members[a] = false
	send("offline", true, "offline")
	if len(b.events)+len(legacy.events)+len(joining.events) != 0 || len(slow.events) != eventBacklog-4 {
		t.Fatal("unexpected delivery")
	}
	room.members[joining] = true
	room.notifyLocked()
	if m := nextChatEvent(t, joining); m.Type != "peer" || len(joining.events) != 0 {
		t.Fatal("history replayed")
	}
}
