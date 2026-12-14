package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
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

func setup() (config, error) {
	var c config
	b, err := os.ReadFile("server.json")
	if err == nil {
		err = json.Unmarshal(b, &c)
		return c, err
	}
	if !os.IsNotExist(err) {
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
	return c, os.WriteFile("server.json", b, 0600)
}

func run() error {
	c, err := setup()
	if err != nil {
		return err
	}
	cert, err := tls.X509KeyPair([]byte(c.Cert), []byte(c.Key))
	if err != nil {
		return err
	}
	addr := fmt.Sprintf("%s:%d", c.IP, c.Port)
	invite := shared.Invite{Addr: addr, Pin: shared.Pin(cert.Certificate[0]), Secret: c.Secret}
	if _, err = shared.Parse(invite.String()); err != nil {
		return fmt.Errorf("请检查 server.json 中的 IP、Port 和 Secret")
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
	if len(os.Args) > 1 && os.Args[1] == "-stats" {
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
	limiter := rate.NewLimiter(6, 15)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/room" || !limiter.Allow() || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+c.Secret)) != 1 {
			http.Error(w, "Denied", 403)
			return
		}
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer ws.CloseNow()
		ws.SetReadLimit(32768)
		room.serve(ws)
	})
	srv := http.Server{Handler: handler, ReadHeaderTimeout: 6 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8192, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13}}
	tcp, err := net.Listen("tcp4", fmt.Sprintf(":%d", c.Port))
	if err != nil {
		return err
	}
	defer tcp.Close()
	if err = os.WriteFile("invite.txt", []byte(invite.String()+"\r\n"), 0600); err != nil {
		return err
	}
	log.Printf("星语 1.1.0 | %s | TCP + UDP | 等待入房（默认双人，可选四人） | 邀请码已写入 invite.txt，请保持此窗口运行", addr)
	return srv.Serve(tls.NewListener(netutil.LimitListener(tcp, 24), srv.TLSConfig))
}
func main() {
	path, err := os.Executable()
	if err == nil {
		err = os.Chdir(filepath.Dir(path))
	}
	if err == nil {
		err = run()
	}
	if err != nil {
		log.Print(err)
		fmt.Println("按 Enter 退出 / Press Enter")
		fmt.Scanln()
		os.Exit(1)
	}
}
