package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/logging"
	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5/vnet"
)

func TestCard(t *testing.T) {
	a := card{Mode: "auto", User: strings.Repeat("a", 16), Password: strings.Repeat("X", 32), Hosts: []netip.AddrPort{netip.MustParseAddrPort("192.168.0.1:45000")}}
	if _, e := decodeCard(a.encode(), "other", "auto"); e != nil {
		t.Fatal(e)
	}
	if _, e := decodeCard(a.encode(), a.User, "auto"); e == nil {
		t.Fatal("self")
	}
	if _, err := decodeCard(a.encode(), "", "direct"); err == nil {
		t.Fatal("mixed modes")
	}
	a.Mode = "mapped"
	if _, err := decodeCard(a.encode(), "", "mapped"); err == nil {
		t.Fatal("host in mapped mode")
	}
	a.Mode = "auto"
	for _, bad := range []string{"", "AVP2.x", "AVP2.e30", strings.Repeat("a", 4100)} {
		if _, err := decodeCard(bad, "", "auto"); err == nil {
			t.Fatal("accepted invalid card")
		}
	}
	for _, ip := range []string{"127.0.0.1:3333", "8.8.8.8:53", "[::1]:6000", "224.0.0.1:8000", "169.254.0.1:5000"} {
		a.Hosts[0] = netip.MustParseAddrPort(ip)
		if _, err := decodeCard(a.encode(), "", "auto"); err == nil {
			t.Fatal(ip)
		}
	}
	if _, err := decodeCard(prefix+base64.RawURLEncoding.EncodeToString([]byte(`{"h":[1]}`)), "", "auto"); err == nil {
		t.Fatal("bad address")
	}
}
func TestMetric(t *testing.T) {
	s := newSamples(4)
	now := time.Now()
	for i := range s.sent {
		s.sent[i] = now
	}
	s.m.Sent = 4
	s.ack(1, now.Add(20*time.Millisecond))
	s.ack(1, now.Add(22*time.Millisecond))
	s.ack(0, now.Add(10*time.Millisecond))
	s.ack(3, now.Add(30*time.Millisecond))
	m := s.snapshot(true)
	if m.Reordered != 1 || m.Duplicate != 1 || m.P95MS != 30 || m.P50MS != 20 || m.MeanMS != 20 || m.JitterMS != 10 || *m.LossPct != 25 || s.snapshot(false).LossPct != nil {
		t.Fatal(m)
	}
	var k key
	p := packet(k, 'Q', 2)
	p[4] = 'A'
	if _, ok := parse(k, p, 4); ok {
		t.Fatal("invalid tag")
	}
	if _, ok := parse(k, packet(k, 'Q', 5), 4); ok {
		t.Fatal("out of bounds")
	}
}

// An isolated WAN with one STUN responder and two distinct, port-restricted
// NATs. No external IP, interface, or real STUN service is used in these tests.
func virtualWAN(t *testing.T, symmetric bool) [2]*vnet.Net {
	t.Helper()
	must := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	logger := logging.NewDefaultLoggerFactory()
	wan, e := vnet.NewRouter(&vnet.RouterConfig{CIDR: "0.0.0.0/0", LoggerFactory: logger})
	must(e)
	outside, e := vnet.NewNet(&vnet.NetConfig{StaticIPs: []string{"192.0.2.10"}})
	must(e)
	must(wan.AddNet(outside))
	var peers [2]*vnet.Net
	for i := range peers {
		nat := &vnet.NATType{MappingBehavior: vnet.EndpointIndependent, FilteringBehavior: vnet.EndpointAddrPortDependent}
		if symmetric {
			nat.MappingBehavior = vnet.EndpointAddrPortDependent
		}
		lan, e := vnet.NewRouter(&vnet.RouterConfig{StaticIPs: []string{fmt.Sprintf("198.51.100.%d", 10+i)}, CIDR: fmt.Sprintf("10.%d.0.0/24", i), NATType: nat, LoggerFactory: logger})
		must(e)
		peers[i], e = vnet.NewNet(&vnet.NetConfig{StaticIPs: []string{fmt.Sprintf("10.%d.0.9", i)}})
		must(e)
		must(lan.AddNet(peers[i]))
		must(wan.AddRouter(lan))
	}
	must(wan.Start())
	t.Cleanup(func() { _ = wan.Stop() })
	sock, e := outside.ListenPacket("udp4", "192.0.2.10:3478")
	must(e)
	t.Cleanup(func() { _ = sock.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, addr, err := sock.ReadFrom(buf)
			if err != nil {
				return
			}
			req := &stun.Message{Raw: buf[:n]}
			if req.Decode() != nil || req.Type != stun.BindingRequest {
				continue
			}
			peer := addr.(*net.UDPAddr)
			reply, err := stun.Build(stun.NewTransactionIDSetter(req.TransactionID), stun.BindingSuccess, &stun.XORMappedAddress{IP: peer.IP, Port: peer.Port}, stun.Fingerprint)
			if err == nil {
				_, _ = sock.WriteTo(reply.Raw, addr)
			}
		}
	}()
	return peers
}
func TestTwoNATs(t *testing.T) {
	n := 60
	if os.Getenv("AVP_FULL") == "1" {
		n = probes
	}
	for _, sym := range []bool{false, true} {
		t.Run(map[bool]string{false: "port-restricted", true: "symmetric"}[sym], func(t *testing.T) {
			nets := virtualWAN(t, sym)
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
			defer cancel()
			var a [2]*ice.Agent
			var cards [2]card
			for i := range nets {
				agent, local, err := gather(ctx, "192.0.2.10:3478", "auto", ice.WithNet(nets[i]))
				if err != nil {
					t.Fatal(err)
				}
				defer agent.Close()
				if len(local.Mapped) == 0 {
					t.Fatal("missing STUN mapping")
				}
				a[i] = agent
				cards[i], err = decodeCard(local.encode(), "", "auto")
				if err != nil {
					t.Fatal(err)
				}
			}
			type outcome struct {
				checks iceReport
				path   string
				m      metrics
				err    error
			}
			results := make(chan outcome, 2)
			for i := range nets {
				go func() {
					deadline, stop := context.WithTimeout(ctx, 3*time.Second)
					defer stop()
					conn, path, err := connect(deadline, a[i], cards[i], cards[1-i])
					var m metrics
					if err == nil {
						m, err = measure(ctx, conn, cards[i], cards[1-i], n, func(metrics) {})
					}
					results <- outcome{iceStats(a[i]), path, m, err}
				}()
			}
			for range nets {
				r := <-results
				t.Log("checks", r.checks.Sent, r.checks.Inbound, r.checks.Answers, r.checks.Answered, r.checks.Repeated)
				if r.checks.Sent == 0 || len(r.checks.Pairs) == 0 {
					t.Errorf("no checks %+v", r.checks)
				}
				if sym && (r.checks.Answers != 0 || r.checks.Repeated == 0) {
					t.Fatal("retry stats", r.checks)
				}
				if !sym && (r.checks.Answers == 0 || r.m.IncomingLossPct == nil || *r.m.IncomingLossPct != 0 || !r.m.FinishConfirmed) {
					t.Fatal("no completion or valid ICE responses", r.checks)
				}
				if sym {
					if r.path != "" || r.err != ice.ErrCanceledByCaller {
						t.Errorf("expected timeout, got %+v", r)
					}
					continue
				}
				b, _ := json.Marshal(r.m)
				t.Log(r.path, string(b))
				if r.err != nil || (!strings.Contains(r.path, "srflx") && !strings.Contains(r.path, "prflx")) || r.m.Replies != n || r.m.Received != n {
					t.Errorf("bad direct path %+v", r)
				}
			}
		})
	}
}
