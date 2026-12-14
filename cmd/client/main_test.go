package main

import (
	"github.com/coder/websocket"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCrossOriginRejected(t *testing.T) {
	for _, origin := range []string{"", "http://example.org", "https://127.0.0.1:49182"} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:49182/control", nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		socket(func(*websocket.Conn) { t.Fatal("unauthorized bridge") })(w, r)
		if w.Code != 403 {
			t.Fatal("missing origin protection")
		}
	}
}

func TestPressLifecycle(t *testing.T) {
	var p press
	now := time.Now()
	check := func(held bool, delta int, want string) {
		t.Helper()
		now = now.Add(time.Duration(delta) * time.Millisecond)
		m, ok := p.poll(now, held)
		if ok != (want != "") || m.Type != want || (ok && m.Code != p.generation) {
			t.Fatalf("got %v, want %s", m, want)
		}
	}
	p.configure("F8", "1")
	check(true, 0, "")
	check(false, 5, "")
	check(true, 12, "down")
	check(true, 30, "")
	check(true, 110, "down")
	check(false, 10, "up")
	p.configure("Mouse4", "2")
	check(true, 5, "")
	check(false, 10, "")
	check(true, 12, "down")
	p.configure("invalid", "3")
	check(false, 15, "")
	check(true, 15, "")
}
