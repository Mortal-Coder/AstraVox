// AstraVox P2P probe. All UI and control traffic stays on the loopback adapter.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed index.html
var page []byte

const defaultSTUN = "stun.cloudflare.com:3478"

type result struct {
	Version, Stage, Mode, Session, Path, Message string
	StartedUTC                                   time.Time
	Local, Peer                                  counts
	GatherMS, ConnectMS                          float64
	Target, IntervalMS, PacketBytes              int
	metrics
}
type snapshot struct {
	Result result
	Code   string
	Server string
}
type session struct {
	mu     sync.Mutex
	state  snapshot
	user   string
	peer   chan card
	cancel context.CancelFunc
}

func (s *session) view() snapshot          { s.mu.Lock(); defer s.mu.Unlock(); return s.state }
func (s *session) update(fn func(*result)) { s.mu.Lock(); defer s.mu.Unlock(); fn(&s.state.Result) }
func (s *session) fail(msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Code = ""
	s.state.Result.Stage = "failed"
	s.state.Result.Message = msg
}
func (s *session) join(code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Result.Stage != "waiting" {
		return errors.New("请先生成本机连接码")
	}
	peer, err := decodeCard(code, s.user, s.state.Result.Mode)
	if err != nil {
		return err
	}
	s.state.Result.Stage = "connecting"
	s.peer <- peer
	return nil
}
func (s *session) run(ctx context.Context, mode, server string) {
	start := time.Now()

	gathering, stop := context.WithTimeout(ctx, 10*time.Second)
	a, local, err := gather(gathering, server, mode)
	stop()
	s.update(func(r *result) { r.GatherMS = ms(time.Since(start)) })
	if err != nil {
		s.fail("未能收集地址，请检查网卡或尝试关闭 STUN。")
		return
	}
	defer a.Close()
	if mode == "mapped" {
		local.Hosts = nil
	}
	if local.counts() == (counts{}) {
		s.fail("没有取得公网映射，请检查 STUN 与 UDP，或改用自动模式。")
		return
	}
	s.mu.Lock()
	s.state.Result.Stage = "waiting"
	s.state.Result.Local = local.counts()
	s.user = local.User
	s.state.Code = local.encode()
	s.mu.Unlock()
	var peer card
	select {
	case <-ctx.Done():
		return
	case <-time.After(2 * time.Minute):
		s.fail("连接码已过期，请双方重新生成。")
		return
	case peer = <-s.peer:
	}
	first, second := local.User, peer.User
	if first > second {
		first, second = second, first
	}
	id := sha256.Sum256([]byte(first + second))
	s.update(func(r *result) { r.Peer = peer.counts(); r.Session = hex.EncodeToString(id[:6]) })
	start = time.Now()
	connecting, stop := context.WithTimeout(ctx, 40*time.Second)
	conn, path, err := connect(connecting, a, local, peer)
	stop()
	s.update(func(r *result) { r.ConnectMS = ms(time.Since(start)); r.Path = path })
	if err != nil {
		s.fail("未建立 UDP 直连。请确认双方都已点击连接，重新交换新码，检查 UDP、防火墙或换一个网络。")
		return
	}
	s.mu.Lock()
	s.state.Code = ""
	s.state.Result.Stage = "testing"
	s.mu.Unlock()
	testing, stop := context.WithTimeout(ctx, 45*time.Second)
	defer stop()
	publish := func(m metrics) { s.update(func(r *result) { r.metrics = m }) }
	m, err := measure(testing, conn, local, peer, probes, publish)
	if err != nil {
		publish(m)
		s.fail("直连后双向探测未完成，请确认对方仍在运行并检查网络。")
		return
	}
	s.update(func(r *result) { r.metrics = m; r.Stage = "done" })
}

type app struct {
	mu                  sync.Mutex
	server, token, host string
	current             *session
	last                atomic.Int64
	quit                context.CancelFunc
}

func (a *app) clear() {
	if a.current != nil {
		a.current.cancel()
		a.current = nil
	}
}
func (a *app) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
	if r.Host != a.host {
		http.Error(w, "invalid host", 403)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(page)
		return
	}
	if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+a.token || r.Header.Get("Origin") != "http://"+a.host {
		http.Error(w, "请从程序打开的页面操作", 403)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		http.Error(w, "连接码过长", 400)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.last.Store(time.Now().Unix())
	switch r.URL.Path {
	case "/start":
		mode := string(body)
		if mode != "auto" && mode != "direct" && mode != "mapped" && mode != "loop" {
			http.Error(w, "无效模式", 400)
			return
		}
		a.clear()
		ctx, cancel := context.WithCancel(context.Background())
		s := &session{cancel: cancel, peer: make(chan card, 1), state: snapshot{Server: a.server, Result: result{
			Version: "AVP1", StartedUTC: time.Now().UTC(), Stage: "gathering", Mode: mode, Target: probes, IntervalMS: int(interval.Milliseconds()), PacketBytes: packetBytes}}}
		a.current = s
		go s.run(ctx, mode, a.server)
	case "/connect":
		if a.current == nil {
			http.Error(w, "请先生成本机连接码", 400)
			return
		}
		if err := a.current.join(string(body)); err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	case "/reset":
		a.clear()
	case "/exit":
		a.clear()
		a.quit()
	case "/state":
	default:
		http.NotFound(w, r)
		return
	}
	state := snapshot{Server: a.server, Result: result{Stage: "idle"}}
	if a.current != nil {
		state = a.current.view()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(state)
}

func main() {
	stun := flag.String("stun", defaultSTUN, "UDP STUN host:port")
	noBrowser := flag.Bool("no-browser", false, "print local URL only")
	flag.Parse()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, quit := context.WithCancel(context.Background())
	defer quit()
	a := &app{server: *stun, token: rand.Text(), host: ln.Addr().String(), quit: quit}
	a.last.Store(time.Now().Unix())
	url := "http://" + a.host + "/#" + a.token
	fmt.Println("AstraVox P2P Probe", url)
	srv := &http.Server{Handler: a, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 6 * time.Second, WriteTimeout: 6 * time.Second, IdleTimeout: 12 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			quit()
		}
	}()
	if !*noBrowser {
		name, args := "xdg-open", []string{url}
		if runtime.GOOS == "windows" {
			name = "rundll32.exe"
			args = []string{"url.dll,FileProtocolHandler", url}
		}
		if runtime.GOOS == "darwin" {
			name = "open"
		}
		cmd := exec.Command(name, args...)
		if cmd.Start() == nil {
			go cmd.Wait()
		}
	}
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-ticker.C:
			if time.Now().Unix()-a.last.Load() > 180 {
				quit()
			}
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	a.mu.Lock()
	a.clear()
	a.mu.Unlock()
}
