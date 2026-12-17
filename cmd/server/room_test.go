package main

import (
	"duo/internal/shared"
	"fmt"
	"github.com/pion/rtp"
	"testing"
)

func TestRejoin(t *testing.T) {
	var tl timeline
	a, b := new(byte), new(byte)
	for _, x := range []struct {
		src      *byte
		in, out  uint16
		ts, want uint32
	}{
		{a, 65532, 65532, 0, 0},
		{a, 65534, 65534, 1920, 1920},
		{b, 42112, 65535, 789100, 2880},
		{b, 42113, 0, 790060, 3840},
		{a, 11, 1, 960, 4800},
	} {
		p := &rtp.Packet{Header: rtp.Header{SequenceNumber: x.in, Timestamp: x.ts}}
		tl.translate(x.src, p)
		if p.SequenceNumber != x.out || p.Timestamp != x.want {
			t.Fatalf("got %d/%d, expected %d/%d", p.SequenceNumber, p.Timestamp, x.out, x.want)
		}
	}
}

func TestCapacityAndSlots(t *testing.T) {
	r := Room{members: map[*Peer]bool{}}
	var people [5]Peer
	for i := 0; i < 4; i++ {
		p := &people[i]
		if code := r.reserve(p, 4); code != "" || p.seat != i {
			t.Fatalf("seat %d: %s", i, code)
		}
		p.events = make(chan shared.Msg, 1)
		p.name = fmt.Sprint(i)
		p.muted = i == 1
		r.members[p] = true
	}
	if code := r.reserve(&people[4], 4); code != "full" {
		t.Fatal("fifth admission", code)
	}
	if code := r.reserve(&people[4], 2); code != "room4" {
		t.Fatal("wrong mode", code)
	}
	r.notifyLocked()
	for p := range r.members {
		msg := <-p.events
		if len(msg.Peers) != 3 || msg.Capacity != 4 {
			t.Fatalf("unexpected roster: %+v", msg)
		}
		seen := [3]bool{}
		for _, entry := range msg.Peers {
			if seen[entry.Slot] {
				t.Fatal("duplicate slot")
			}
			seen[entry.Slot] = true
			idx := entry.Slot
			if idx >= p.seat {
				idx++
			}
			if entry.Name != people[idx].name || entry.Muted != people[idx].muted {
				t.Fatal("bad track map", p.name, entry)
			}
		}
	}
	delete(r.members, &people[1])
	if code := r.reserve(&people[4], 4); code != "" || people[4].seat != 1 {
		t.Fatal("seat not reused")
	}
	clear(r.members)
	if code := r.reserve(&Peer{}, 2); code != "" {
		t.Fatal("empty room cannot switch")
	}
	if code := r.reserve(&Peer{}, 4); code != "room2" {
		t.Fatal("unexpected expansion")
	}
}

func TestFiveCapacityAndSlots(t *testing.T) {
	r := Room{members: map[*Peer]bool{}}
	var people [6]Peer
	for i := 0; i < 5; i++ {
		p := &people[i]
		if code := r.reserve(p, 5); code != "" || p.seat != i {
			t.Fatalf("seat %d: %s", i, code)
		}
		p.events = make(chan shared.Msg, 1)
		p.name = fmt.Sprint(i)
		p.muted = i == 1
		r.members[p] = true
	}
	if code := r.reserve(&people[5], 5); code != "full" {
		t.Fatal("sixth admission", code)
	}
	for _, capacity := range []int{2, 4} {
		if code := r.reserve(&people[5], capacity); code != "room5" {
			t.Fatalf("wrong mode for capacity %d: %s", capacity, code)
		}
	}
	r.notifyLocked()
	for p := range r.members {
		msg := <-p.events
		if len(msg.Peers) != 4 || msg.Capacity != 5 {
			t.Fatalf("unexpected roster: %+v", msg)
		}
		seen := [4]bool{}
		for _, entry := range msg.Peers {
			if entry.Slot < 0 || entry.Slot >= len(seen) || seen[entry.Slot] {
				t.Fatal("invalid or duplicate slot", entry)
			}
			seen[entry.Slot] = true
			idx := entry.Slot
			if idx >= p.seat {
				idx++
			}
			if entry.Name != people[idx].name || entry.Muted != people[idx].muted {
				t.Fatal("bad track map", p.name, entry)
			}
		}
	}
	delete(r.members, &people[2])
	if code := r.reserve(&people[5], 5); code != "" || people[5].seat != 2 {
		t.Fatal("middle seat not reused", code, people[5].seat)
	}
	clear(r.members)
	if code := r.reserve(&Peer{}, 5); code != "" {
		t.Fatal("empty room cannot switch", code)
	}
	if code := r.reserve(&Peer{}, 4); code != "room5" {
		t.Fatal("unexpected contraction", code)
	}
}

func TestOfferLayout(t *testing.T) {
	one := "v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=sendrecv\r\n"
	recv := "m=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=recvonly\r\n"
	five := one + recv + recv + recv
	if !validOffer(one, 2) || !validOffer(one+recv+recv, 4) || !validOffer(five, 5) {
		t.Fatal("valid SDP rejected")
	}
	for _, bad := range []struct {
		sdp      string
		capacity int
	}{
		{one, 5},
		{one + recv, 5},
		{five + recv, 5},
		{one + recv + recv + one, 5},
		{one + recv + one, 4},
		{one + recv + recv + recv, 4},
		{one + recv + "m=video 9\r\na=recvonly\r\n", 2},
	} {
		if validOffer(bad.sdp, bad.capacity) {
			t.Fatal("invalid offer accepted", bad)
		}
	}
	if validOffer(one+recv+recv, 2) || validOffer(five, 4) || validOffer(one, 3) || validOffer(one, 6) {
		t.Fatal("capacity mismatch")
	}
}

func TestAvatarEvents(t *testing.T) {
	room := Room{members: make(map[*Peer]bool), capacity: 4}
	var people [4]*Peer
	for i := range people {
		p := &Peer{profiles: i != 1, name: "same", seat: i, events: make(chan shared.Msg, 8)}
		people[i] = p
		room.members[p] = true
	}
	from := people[2]
	room.setAvatar(from, "cat1")
	room.setAvatar(from, "cat1")
	room.notifyLocked()
	room.setAvatar(from, "")
	for i, to := range people {
		receiving := i == 0 || i == 3
		if receiving {
			select {
			case a := <-to.events:
				if a.Type != "avatar" || a.Slot != to.slot(from) || a.Avatar != "cat1" {
					t.Fatal(a)
				}
			default:
				t.Fatal("missing avatar")
			}
		}
		select {
		case event := <-to.events:
			if event.Type != "peer" || event.Avatar != "" {
				t.Fatal("unexpected roster", event)
			}
		default:
			t.Fatal("no roster")
		}
		if receiving {
			select {
			case a := <-to.events:
				if a.Type != "avatar" || a.Avatar != "" {
					t.Fatal("bad clear", a)
				}
			default:
				t.Fatal("missing clear")
			}
		}
		if len(to.events) != 0 {
			t.Fatal("redundant event")
		}
	}
}
