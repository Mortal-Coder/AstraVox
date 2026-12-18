package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"duo"
	"duo/internal/shared"
	"github.com/coder/websocket"
	"github.com/pion/transport/v5/stdnet"
	"github.com/pion/webrtc/v4"
	"golang.org/x/net/netutil"
	"golang.org/x/time/rate"
)

type config struct {
	IP                string
	Port              uint16
	Secret, Cert, Key string
}

func setup(dir string, interactive bool) (config, error) {
	var c config
	file := filepath.Join(dir, "server.json")
	b, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(b, &c)
		return c, err
	}
	if !os.IsNotExist(err) || !interactive {
		return c, err
	}
	fmt.Print("星语 | 请输入云服务器公网 IPv4 地址 / Public IPv4: ")
	ip, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	c.IP = strings.TrimSpace(ip)
	c.Port = 48320
	c.Secret = shared.Token()
	if addr, e := netip.ParseAddr(c.IP); e != nil || !addr.Is4() || addr.IsUnspecified() || addr.IsMulticast() {
		return c, fmt.Errorf("无效的 IPv4 地址")
	}
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return c, err
	}
	t := &x509.Certificate{SerialNumber: big.NewInt(time.Now().UnixNano()), NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(10, 0, 0), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: []string{"duo.invalid"}}
	der, err := x509.CreateCertificate(rand.Reader, t, t, k.Public(), k)
	if err != nil {
		return c, err
	}
	key, err := x509.MarshalECPrivateKey(k)
	if err != nil {
		return c, err
	}
	c.Cert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	c.Key = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: key}))
	b, err = json.MarshalIndent(c, "", "  ")
	if err != nil {
		return c, err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return c, err
	}
	_, err = f.Write(b)
	return c, errors.Join(err, f.Close())
}

func credentials(c config) (tls.Certificate, string, error) {
	cert, err := tls.X509KeyPair([]byte(c.Cert), []byte(c.Key))
	if err != nil {
		return cert, "", err
	}
	addr := fmt.Sprintf("%s:%d", c.IP, c.Port)
	invite := shared.Invite{Addr: addr, Pin: shared.Pin(cert.Certificate[0]), Secret: c.Secret}
	if _, err = shared.Parse(invite.String()); err != nil {
		return cert, "", fmt.Errorf("请检查 server.json 中的 IP、Port 和 Secret")
	}
	return cert, invite.String(), nil
}

func run(ctx context.Context, dir string, ready chan<- struct{}, stats bool) error {
	c, err := setup(dir, ready == nil)
	if err != nil {
		return err
	}
	cert, invite, err := credentials(c)
	if err != nil {
		return err
	}
	var bind net.IP
	if ip := net.ParseIP(c.IP); ip.IsLoopback() {
		bind = ip
	}
	udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: bind, Port: int(c.Port)})
	if err != nil {
		return err
	}
	defer udp.Close()
	traffic := &counter{PacketConn: udp}
	if stats {
		go traffic.report()
	}
	mux := webrtc.NewICEUDPMux(nil, traffic)
	defer mux.Close()
	var se webrtc.SettingEngine
	// Loopback tests need only the explicitly bound socket, no interface enumeration.
	if bind != nil {
		se.SetNet(&stdnet.Net{})
	}
	se.SetLite(true)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4})
	se.SetICEUDPMux(mux)
	se.SetIncludeLoopbackCandidate(bind != nil)
	err = se.SetICEAddressRewriteRules(webrtc.ICEAddressRewriteRule{External: []string{c.IP}, AsCandidateType: webrtc.ICECandidateTypeHost})
	if err != nil {
		return err
	}
	me := &webrtc.MediaEngine{}
	err = me.RegisterCodec(webrtc.RTPCodecParameters{RTPCodecCapability: opus, PayloadType: 111}, webrtc.RTPCodecTypeAudio)
	if err != nil {
		return err
	}
	room := &Room{api: webrtc.NewAPI(webrtc.WithMediaEngine(me), webrtc.WithSettingEngine(se)), members: make(map[*Peer]bool)}
	archive, dbErr := openArchive(filepath.Join(dir, "chat-data"), invite)
	if dbErr != nil {
		log.Print("聊天数据库不可用，请检查 chat-data 目录权限并以管理员身份执行 install.bat，已保留语音服务")
	} else {
		room.archive = archive
		defer archive.db.Close()
		worker, stopCleanup := context.WithCancel(ctx)
		defer stopCleanup()
		go archive.maintain(worker)
	}
	limiter := rate.NewLimiter(6, 15)
	textLimiter := rate.NewLimiter(5, 15)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := limiter
		if r.URL.Path == "/messages" {
			limit = textLimiter
		} else if r.URL.Path != "/room" {
			http.NotFound(w, r)
			return
		}
		if !limit.Allow() {
			http.Error(w, "Busy", 429)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+c.Secret)) != 1 {
			http.Error(w, "Denied", 403)
			return
		}
		if r.URL.Path == "/messages" {
			if archive == nil {
				http.Error(w, "Unavailable", 503)
				return
			}
			select {
			case archive.slots <- struct{}{}:
				defer func() { <-archive.slots }()
			default:
				http.Error(w, "Busy", 429)
				return
			}
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		// HTTP server shutdown doesn't close upgraded WebSockets.
		stop := context.AfterFunc(ctx, func() { ws.CloseNow() })
		defer stop()
		ws.SetReadLimit(32768)
		if r.URL.Path == "/messages" {
			room.messages(ws)
			return
		}
		room.serve(ws)
	})
	srv := http.Server{Handler: handler, ReadHeaderTimeout: 6 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}}
	tcp, err := net.Listen("tcp4", fmt.Sprintf(":%d", c.Port))
	if err != nil {
		return err
	}
	defer tcp.Close()
	if err = os.WriteFile(filepath.Join(dir, "invite.txt"), []byte(invite+"\r\n"), 0600); err != nil {
		return err
	}
	log.Printf("星语 %s | %s:%d | TCP + UDP | 邀请码已写入 invite.txt", duo.ServerVersion(), c.IP, c.Port)
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()
	if ready != nil {
		close(ready)
	} else {
		fmt.Println("控制台模式，请保持窗口运行。使用 install.bat 可注册系统服务。")
	}
	err = srv.Serve(tls.NewListener(netutil.LimitListener(tcp, 24), srv.TLSConfig))
	if ctx.Err() != nil && errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func main() {
	path, err := os.Executable()
	if err == nil && len(os.Args) > 1 && os.Args[1] == "service" {
		err = manage(path, "service")
		if err != nil {
			os.Exit(1)
		}
		return
	}
	if err == nil {
		err = os.Chdir(filepath.Dir(path))
	}
	if err == nil {
		switch {
		case len(os.Args) == 1:
			err = run(context.Background(), ".", nil, false)
		case os.Args[1] == "-stats":
			err = run(context.Background(), ".", nil, true)
		case os.Args[1] == "version":
			fmt.Println(duo.ServerVersion())
		case os.Args[1] == "check":
			_, err = checkRelease()
		default:
			err = manage(path, os.Args[1])
		}
	}
	if err != nil {
		log.Print(err)
		if len(os.Args) == 1 {
			fmt.Println("按 Enter 退出 / Press Enter")
			fmt.Scanln()
		}
		os.Exit(1)
	}
}
