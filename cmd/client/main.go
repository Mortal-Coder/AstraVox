package main

import (
	"context"
	"crypto/tls"
	"embed"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"duo/internal/shared"
	"github.com/coder/websocket"
	"golang.org/x/time/rate"
)

//go:embed ui/*
var ui embed.FS
var ticket = shared.Token()

var closeToTray atomic.Bool
var badPin = errors.New("wrong pin")

func main() {
	if updaterMode() {
		return
	}
	go cleanupInstaller()
	port := "49182"
	if devMode && os.Getenv("DUO_TEST_PORT") != "" {
		port = os.Getenv("DUO_TEST_PORT")
	}
	host := "127.0.0.1:" + port
	listener, err := net.Listen("tcp4", host)
	if err != nil {
		if raiseExisting() {
			return
		}
		alert("星语可能已在运行，或本机端口 " + port + " 已被占用。")
		return
	}
	defer listener.Close()
	mux := http.NewServeMux()
	root, _ := fs.Sub(ui, "ui")
	mux.Handle("/", http.FileServerFS(root))
	mux.Handle("/updates/", &updater{client: updateHTTP, install: installUpdate})
	mux.HandleFunc("/overlay", overlayRequest)
	mux.HandleFunc("/version.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Write([]byte("const clientVersion = '" + clientVersion + "';"))
	})
	mux.HandleFunc("/control", socket(control))
	mux.HandleFunc("/call", socket(call))
	mux.HandleFunc("/messages", socket(textChannel))
	mux.HandleFunc("/history", socket(localChatStore().serve))
	srv := http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "Invalid host", 403)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; connect-src 'self' ws://"+host+"; media-src 'self' blob:; img-src 'self' data: blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})}
	go srv.Serve(listener)
	if err = launch("http://" + host + "/#" + ticket); err != nil {
		alert(err.Error())
		return
	}
	if devMode {
		select {}
	}
}
func socket(fn func(*websocket.Conn)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "http://"+r.Host {
			http.Error(w, "Denied", 403)
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		ws.SetReadLimit(32768)
		m, e := shared.Read(ws, 4*time.Second)
		if e != nil || m.Type != "auth" || m.Code != ticket {
			return
		}
		fn(ws)
	}
}
func control(ws *websocket.Conn) {
	code := "native"
	if devMode {
		code = "test"
	}
	saved, _ := loadInvite()
	if shared.Write(ws, shared.Msg{Type: "ready", Code: code, Invite: saved, Name: captionTag, Remember: trayOK.Load()}) != nil {
		return
	}
	done := make(chan struct{})
	defer close(done)
	cfg := make(chan shared.Msg, 8)
	go desktopEvents(ws, done, cfg)
	defer func() {
		latestFrame.Store(nil)
		refreshOverlay()
		closeToTray.Store(false)
		autoHide.Store(false)
		restoreHidden()
	}()
	for {
		m, e := shared.Read(ws, 24*time.Hour)
		if e != nil {
			return
		}
		switch m.Type {
		case "keys":
			failed := bindHotkeys(m.Code)
			if shared.Write(ws, shared.Msg{Type: "keys", Code: failed}) != nil {
				return
			}
		case "settings":
			openSettings(m.Code == "close")
		case "exit":
			quitApp()
		case "watch", "duck":
			select {
			case cfg <- m:
			case <-time.After(time.Second):
				return
			}
		case "rememberText":
			inv, err := shared.Parse(m.Invite)
			if err != nil || saveInvite(inv.String()) != nil {
				shared.Write(ws, shared.Msg{Type: "storage"})
			}
		case "unread":
			if m.ChatID > 0 && m.ChatID <= 1000 {
				notifyChat(m.ChatID)
			}
		case "hide":
			if !hideWindow() {
				shared.Write(ws, shared.Msg{Type: "trayError"})
			}
		case "state":
			if len(m.Name) < 180 {
				trayText.Store(m.Name)
			}
			autoHide.Store(m.Remember)
			closeToTray.Store(m.Code == "tray")
		}
		if m.Type == "forget" {
			if saveInvite("") != nil {
				shared.Write(ws, shared.Msg{Type: "storage"})
			}
		}
	}
}
func dial(i shared.Invite, path string) (*websocket.Conn, string) {
	// Trust only the exact certificate from the out-of-band invitation.
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, InsecureSkipVerify: true, VerifyConnection: func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) != 1 || shared.Pin(cs.PeerCertificates[0].Raw) != i.Pin {
			return badPin
		}
		c := cs.PeerCertificates[0]
		now := time.Now()
		if now.Before(c.NotBefore) || now.After(c.NotAfter) {
			return badPin
		}
		return nil
	}}
	cl := &http.Client{Transport: &http.Transport{TLSClientConfig: cfg}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	ws, resp, e := websocket.Dial(ctx, "wss://"+i.Addr+path, &websocket.DialOptions{HTTPClient: cl, HTTPHeader: http.Header{"Authorization": []string{"Bearer " + i.Secret}}})
	if e != nil {
		if errors.Is(e, badPin) {
			return nil, "pin"
		}
		if resp != nil && resp.StatusCode == 404 {
			return nil, "legacy"
		}
		if resp != nil && resp.StatusCode == 403 {
			return nil, "denied"
		}
		return nil, "network"
	}
	return ws, ""
}
func call(local *websocket.Conn) {
	fail := func(code string) { shared.Write(local, shared.Msg{Type: "error", Code: code}) }
	hello, e := shared.Read(local, 15*time.Second)
	if e != nil || hello.Type != "offer" {
		return
	}
	inv, e := shared.Parse(hello.Invite)
	if e != nil {
		fail("invalid")
		return
	}
	remote, code := dial(inv, "/room")
	if remote == nil {
		fail(code)
		return
	}
	defer remote.CloseNow()
	remember := hello.Remember
	hello.Invite = ""
	hello.Remember = false
	if shared.Write(remote, hello) != nil {
		return
	}
	done := make(chan struct{})
	defer close(done)
	var chatEnabled atomic.Bool
	go relayControls(local, remote, hello.Muted, done, &chatEnabled)
	go func() {
		tick := time.NewTicker(4 * time.Second)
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
	for {
		m, e := shared.Read(remote, 14*time.Second)
		if e != nil {
			return
		}
		switch m.Type {
		case "answer":
			chatEnabled.Store(hello.Chat && m.Chat && !m.Separate)
			if remember && saveInvite(inv.String()) != nil {
				shared.Write(local, shared.Msg{Type: "storage"})
			}
		case "error", "peer":
		case "chat", "chatError":
			if !chatEnabled.Load() {
				continue
			}
			if m.Type == "chat" && !shared.ValidChat(m.Text, m.TeamCode) {
				continue
			}
		case "avatar":
			if !shared.ValidAvatar(m.Avatar) {
				continue
			}
		case "pong":
			continue
		default:
			return
		}
		if shared.Write(local, m) != nil {
			return
		}
		if m.Type == "error" {
			return
		}
	}
}

// Rapid key taps must not exhaust v1.0's signaling budget. Local audio gates
// immediately. In a burst, only the newest mute indicator needs to travel.
func relayControls(local, remote *websocket.Conn, initial bool, done <-chan struct{}, chatEnabled *atomic.Bool) {
	defer remote.CloseNow()
	var latest atomic.Bool
	latest.Store(initial)
	wake := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		budget := rate.NewLimiter(6, 5)
		sent := initial
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-wake:
				if latest.Load() == sent {
					continue
				}
				if budget.Wait(ctx) != nil {
					return
				}
				next := latest.Load()
				if next == sent {
					continue
				}
				if shared.Write(remote, shared.Msg{Type: "mute", Muted: next}) != nil {
					remote.CloseNow()
					return
				}
				sent = next
			}
		}
	}()
	for {
		m, err := shared.Read(local, 24*time.Hour)
		if err != nil {
			return
		}
		if m.Type == "chat" {
			// Older servers close on unknown messages. Never forward without their opt-in.
			if !chatEnabled.Load() || !shared.ValidChat(m.Text, m.TeamCode) {
				continue
			}
			if shared.Write(remote, shared.Msg{Type: "chat", Text: m.Text, TeamCode: m.TeamCode, ChatID: m.ChatID}) != nil {
				return
			}
			continue
		}
		if m.Type == "avatar" {
			if shared.ValidAvatar(m.Avatar) && shared.Write(remote, shared.Msg{Type: "avatar", Avatar: m.Avatar}) != nil {
				return
			}
			continue
		}
		if m.Type != "mute" {
			return
		}
		latest.Store(m.Muted)
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}
