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
	Reason                                       string
	Network                                      networkInfo
	ICE                                          iceReport
	RefreshSent                                  int32
	WaitMS                                       float64
	ConnectUTC                                   *time.Time `json:",omitempty"`
	FinishedUTC                                  *time.Time `json:",omitempty"`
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
func (s *session) fail(reason, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Code = ""
	s.state.Result.Stage = "failed"
	s.state.Result.Message = msg
	s.state.Result.Reason = reason
	s.state.Result.FinishedUTC = utc()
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
func utc() *time.Time { t := time.Now().UTC(); return &t }
func (s *session) run(ctx context.Context, mode, server string) {
	start := time.Now()
	ctx, end := context.WithCancel(ctx)
	defer end()
	ready := make(chan struct{})
	go func() {
		defer close(ready)
		limits, cancel := context.WithTimeout(ctx, 11*time.Second)
		defer cancel()
		netInfo := diagnose(limits, mode, server)
		s.update(func(r *result) { r.Network = netInfo })
	}()
	if mode == "diagnose" {
		<-ready
		s.update(func(r *result) {
			r.GatherMS = ms(time.Since(start))
			r.Stage = "done"
			r.FinishedUTC = utc()
			r.Target = 0
		})
		return
	}
	keep, release := context.WithCancel(ctx)
	defer release()
	var live refreshNet
	gathering, stop := context.WithTimeout(ctx, 10*time.Second)
	a, local, err := gatherLive(gathering, keep, server, mode, &live)
	stop()
	s.update(func(r *result) { r.GatherMS = ms(time.Since(start)) })
	if err != nil {
		<-ready
		s.fail("gather-failed", "未能收集可用地址，请检查所选协议、网卡和 STUN。")
		return
	}
	defer a.Close()
	if mode == "mapped" {
		local.Hosts = nil
	}
	if local.counts() == (counts{}) {
		<-ready
		s.fail("no-mapping", "没有取得公网映射，请检查 STUN 与 UDP，或改用自动模式。")
		return
	}
	s.mu.Lock()
	s.state.Result.Stage = "waiting"
	waiting := time.Now()
	s.state.Result.Local = local.counts()
	s.user = local.User
	s.state.Code = local.encode()
	s.mu.Unlock()
	var peer card
	select {
	case <-ctx.Done():
		return
	case <-time.After(2 * time.Minute):
		s.fail("expired", "连接码已过期，请双方重新生成。")
		return
	case peer = <-s.peer:
	}
	first, second := local.User, peer.User
	if first > second {
		first, second = second, first
	}
	id := sha256.Sum256([]byte(first + second))
	s.update(func(r *result) {
		r.Peer = peer.counts()
		r.Session = hex.EncodeToString(id[:6])
		r.WaitMS = ms(time.Since(waiting))
		r.ConnectUTC = utc()
	})
	start = time.Now()
	connecting, stop := context.WithTimeout(ctx, 40*time.Second)
	watchDone := make(chan struct{})
	snapshotChecks := func() {
		checks := iceStats(a)
		s.update(func(r *result) { r.ICE = checks; r.RefreshSent = live.sent.Load(); r.ConnectMS = ms(time.Since(start)) })
	}
	go func() {
		defer close(watchDone)
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-connecting.Done():
				return
			case <-tick.C:
				snapshotChecks()
			}
		}
	}()
	conn, path, err := connect(connecting, a, local, peer)
	timedOut := connecting.Err() == context.DeadlineExceeded
	stop()
	release()
	<-watchDone
	snapshotChecks()
	s.update(func(r *result) { r.Path = path })
	if err != nil {
		<-ready
		reason, msg := s.view().Result.ICE.explanation()
		if timedOut {
			msg = "连接检查超时。" + msg
		} else {
			reason = "ice-error"
			msg = "ICE 建连出错，请重新交换连接码。"
		}
		s.fail(reason, msg)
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
		<-ready
		s.fail("measurement-incomplete", "直连成功，但双向采样或收尾未完成，本轮不计算完整丢包率。")
		return
	}
	s.update(func(r *result) { r.metrics = m; r.Stage = "done"; r.FinishedUTC = utc() })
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
		if mode != "auto" && mode != "direct" && mode != "mapped" && mode != "loop" && mode != "v4" && mode != "v6" && mode != "diagnose" {
			http.Error(w, "无效模式", 400)
			return
		}
		a.clear()
		ctx, cancel := context.WithCancel(context.Background())
		s := &session{cancel: cancel, peer: make(chan card, 1), state: snapshot{Server: a.server, Result: result{
			Version: "AVP2", StartedUTC: time.Now().UTC(), Stage: "gathering", Mode: mode, Target: probes, IntervalMS: int(interval.Milliseconds()), PacketBytes: packetBytes}}}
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
	stun := flag.String("stun", defaultSTUN+","+secondSTUN, "one or two comma-separated UDP STUN host:port endpoints")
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
