package main

import (
	"duo/internal/shared"
	"strings"
	"testing"
)

func TestFileSignalIsolation(t *testing.T) {
	var h fileHub
	a, b, c := h.join("A"), h.join("B"), h.join("B")
	drain := func() {
		for _, u := range []*fileEndpoint{a, b, c} {
			for len(u.out) > 0 {
				<-u.out
			}
		}
	}
	drain()
	f := shared.FileSignal{Action: "invite", Peer: b.ID, ID: strings.Repeat("e", 32), Filename: "data.zip", Size: 34}
	h.route(a, f)
	if len(a.out) != 0 || len(c.out) != 0 || len(b.out) != 1 {
		t.Fatal("not a unicast")
	}
	out := <-b.out
	if out.File.Peer != a.ID || out.File.ID != f.ID || out.File.Size != 34 {
		t.Fatal("identity not bound")
	}
	f.Filename = "../unsafe"
	h.route(a, f)
	if len(b.out) != 0 {
		t.Fatal("unsafe invitation")
	}
	h.leave(b)
	drain()
	other := h.join("B")
	drain()
	<-other.out // initial roster
	if b.ID == other.ID {
		t.Fatal("reused session")
	}
	f.Filename = "data.zip"
	h.route(a, f)
	if len(a.out) != 1 || (<-a.out).File.Action != "busy" || len(other.out) != 0 {
		t.Fatal("stale destination")
	}
}
