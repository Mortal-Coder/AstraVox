package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalUI(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const host = "127.0.0.1:8484"
	const origin = "http://" + host
	a := &app{host: host, token: "demo", stun: "stun:127.0.0.1:3478", quit: cancel}
	for _, c := range []struct {
		method, path, site, from, auth string
		status                         int
	}{
		{"GET", "/", host, "", "", 200},
		{"GET", "/app.js", host, "", "", 200},
		{"GET", "/rtc.js", host, "", "", 200},
		{"GET", "/style.css", host, "", "", 200},
		{"GET", "/main.go", host, "", "", 404},
		{"GET", "/", "untrusted.invalid", "", "", 403},
		{"POST", "/exit", host, origin, "", 403},
		{"POST", "/exit", host, "http://untrusted.invalid", "Bearer demo", 403},
		{"POST", "/heartbeat", host, origin, "Bearer demo", 200},
		{"POST", "/exit", host, origin, "Bearer demo", 204},
	} {
		if ctx.Err() != nil {
			t.Fatal("early exit")
		}
		req := httptest.NewRequest(c.method, origin+c.path, nil)
		req.Host = c.site
		req.Header.Set("Origin", c.from)
		req.Header.Set("Authorization", c.auth)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, req)
		if w.Code != c.status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%+v got %v", c, w.Code)
		}
		if c.path == "/heartbeat" && (!strings.Contains(w.Body.String(), a.stun) || a.last.Load() == 0) {
			t.Fatal("missing local settings")
		}
	}
	if ctx.Err() == nil {
		t.Fatal("expected exit")
	}
}

func TestUIHasNoRemoteAssets(t *testing.T) {
	for _, name := range []string{"index.html", "app.js", "rtc.js", "style.css"} {
		body, e := ui.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		for _, url := range []string{"https://", "turn:", "turns:"} {
			if strings.Contains(string(body), url) {
				t.Errorf("%s contains %s", name, url)
			}
		}
	}
}
