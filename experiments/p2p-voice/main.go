// Local UI launcher only. The two browsers own all media and signaling.
package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/pion/stun/v4"
)

//go:embed index.html style.css app.js rtc.js
var ui embed.FS

type app struct {
	host, token, stun string
	last              atomic.Int64
	quit              context.CancelFunc
}

func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; media-src 'self' blob:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(self), display-capture=()")
	if r.Host != a.host {
		http.Error(w, "invalid host", 403)
		return
	}
	if r.Method == "GET" {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		switch name {
		case "index.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		case "style.css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case "app.js", "rtc.js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		default:
			http.NotFound(w, r)
			return
		}
		data, _ := ui.ReadFile(name)
		_, _ = w.Write(data)
		return
	}
	if r.Method != "POST" || r.Header.Get("Origin") != "http://"+a.host || r.Header.Get("Authorization") != "Bearer "+a.token {
		http.Error(w, "invalid origin or token", 403)
		return
	}
	switch r.URL.Path {
	case "/heartbeat":
		a.last.Store(time.Now().Unix())
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"stun": a.stun})
	case "/exit":
		w.WriteHeader(http.StatusNoContent)
		a.quit()
	default:
		http.NotFound(w, r)
	}
}

func main() {
	stunAddr := flag.String("stun", "stun.cloudflare.com:3478", "UDP STUN host:port")
	noBrowser := flag.Bool("no-browser", false, "only print local URL")
	flag.Parse()
	u, err := stun.ParseURI("stun:" + *stunAddr)
	if err != nil || u.Host == "" || strings.ContainsAny(*stunAddr, "/?#@ \t\r\n") {
		fmt.Fprintln(os.Stderr, "invalid STUN address")
		os.Exit(2)
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, quit := context.WithCancel(context.Background())
	defer quit()
	a := &app{host: ln.Addr().String(), token: rand.Text(), stun: u.String(), quit: quit}
	a.last.Store(time.Now().Unix())
	srv := &http.Server{Handler: a, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second}
	go func() {
		if e := srv.Serve(ln); e != nil && e != http.ErrServerClosed {
			quit()
		}
	}()
	url := "http://" + a.host + "/#" + a.token
	fmt.Println("AstraVox P2P Voice", url)
	if !*noBrowser {
		command, args := "xdg-open", []string{url}
		if runtime.GOOS == "windows" {
			command, args = "rundll32.exe", []string{"url.dll,FileProtocolHandler", url}
		}
		if runtime.GOOS == "darwin" {
			command = "open"
		}
		cmd := exec.Command(command, args...)
		if cmd.Start() == nil {
			go cmd.Wait()
		}
	}
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-ticker.C:
			if time.Now().Unix()-a.last.Load() > 240 {
				quit()
			}
		}
	}
	stop, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(stop)
}
