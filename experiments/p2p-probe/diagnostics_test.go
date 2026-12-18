package main

import (
	"context"
	"encoding/json"
	"github.com/pion/ice/v4"
	"github.com/pion/stun/v4"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func loopSock(t *testing.T, host string) *net.UDPConn {
	t.Helper()
	c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.ParseIP(host)})
	if e != nil {
		t.Skipf("loopback is unavailable: %v", e)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// Simulate a STUN server that optionally honors CHANGE-REQUEST. Echo the
// actual observed port so a source-port mismatch would invalidate 'same'.
func serveSTUN(c, other *net.UDPConn, changed bool) {
	var buf [1536]byte
	for {
		n, from, err := c.ReadFromUDP(buf[:])
		if err != nil {
			return
		}
		req := &stun.Message{Raw: buf[:n]}
		if req.Decode() != nil || req.Type != stun.BindingRequest {
			continue
		}
		port := from.Port
		if changed {
			port = 2000 + port%1000
		}
		params := []stun.Setter{stun.NewTransactionIDSetter(req.TransactionID), stun.BindingSuccess, &stun.XORMappedAddress{IP: from.IP, Port: port}}
		src := c
		if other != nil {
			alt := other.LocalAddr().(*net.UDPAddr)
			params = append(params, &stun.OtherAddress{IP: alt.IP, Port: alt.Port})
			if change, e := req.Get(stun.AttrChangeRequest); e == nil && len(change) == 4 && change[3] == 6 {
				src = other
			}
		}
		reply, err := stun.Build(append(params, stun.Fingerprint)...)
		if err == nil {
			_, _ = src.WriteToUDP(reply.Raw, from)
		}
	}
}
func TestSameSocketSTUN(t *testing.T) {
	for _, changed := range []bool{true, false} {
		a := loopSock(t, "127.0.0.1")
		b := loopSock(t, "127.0.0.2")
		if a.LocalAddr().(*net.UDPAddr).Port == b.LocalAddr().(*net.UDPAddr).Port {
			b = loopSock(t, "127.0.0.2")
		}
		go serveSTUN(a, b, false)
		go serveSTUN(b, nil, changed)
		r := runFamily(t.Context(), "udp4", []string{a.LocalAddr().String(), b.LocalAddr().String()})
		want := "same"
		if changed {
			want = "port-changed"
		}
		if r.Mapping != want || r.Filtering != "other-address-replied" {
			t.Fatalf("%+v", r)
		}
		data, _ := json.Marshal(r)
		if strings.Contains(string(data), "127.0.0.") {
			t.Fatal("address in report")
		}
		single := runFamily(t.Context(), "udp4", []string{b.LocalAddr().String()})
		if single.Mapping != "insufficient" || single.Filtering != "unsupported" {
			t.Fatal(single)
		}
	}
}
func TestFamiliesAndControls(t *testing.T) {
	a, b := netip.MustParseAddrPort("192.0.2.77:12345"), netip.MustParseAddrPort("[2001:db8::77]:12345")
	if endpointOK(a, "v6") || endpointOK(b, "v4") || !endpointOK(a, "v4") || !endpointOK(b, "v6") {
		t.Fatal("family restriction")
	}
	if compareMappings(a, b, b) != "unstable" || compareMappings(a, b, a) != "address-changed" {
		t.Fatal("control failed")
	}
	for _, mode := range []string{"direct", "loop"} {
		if len(diagnose(t.Context(), mode, "invalid").Checks) != 0 {
			t.Fatal("offline STUN")
		}
	}
	var cases = []struct {
		r    iceReport
		want string
	}{
		{iceReport{}, "no-pair"},
		{iceReport{Sent: 10, Pairs: []pairStats{{}}}, "no-return"},
		{iceReport{Sent: 10, Inbound: 3, Pairs: []pairStats{{}}}, "inbound-only"},
		{iceReport{Answers: 3, Pairs: []pairStats{{}}}, "not-selected"},
	}
	for _, c := range cases {
		if got, _ := c.r.explanation(); got != c.want {
			t.Fatal(got)
		}
	}
}
func TestRefreshOnICEGatheringSocket(t *testing.T) {
	nets := virtualWAN(t, false)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	network := &refreshNet{Net: nets[0], ctx: ctx, interval: 30 * time.Millisecond}
	agent, local, err := gather(ctx, "192.0.2.10:3478", "v4", ice.WithNet(network))
	if err != nil {
		t.Fatal(err)
	}
	defer agent.Close()
	if local.counts().Mapped4 != 1 || local.counts().Host6 != 0 {
		t.Fatal(local.counts())
	}
	deadline := time.Now().Add(time.Second)
	for network.sent.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	if network.sent.Load() < 2 {
		t.Fatal("no refresh packets")
	}
}

// Stall just one sender after most of its packets, beyond the old 1.5 s drain.
type slowSender struct {
	net.Conn
	frames int
}

func (c *slowSender) Write(p []byte) (int, error) {
	if len(p) == packetBytes && p[4] == 'Q' {
		c.frames++
		if c.frames == 24 {
			time.Sleep(2 * time.Second)
		}
	}
	return c.Conn.Write(p)
}
func TestSlowFinish(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	var agents [2]*ice.Agent
	var cards [2]card
	for i := range agents {
		a, c, err := gather(ctx, "", "loop")
		if err != nil {
			t.Fatal(err)
		}
		defer a.Close()
		agents[i], cards[i] = a, c
	}
	type end struct {
		m   metrics
		err error
	}
	results := make(chan end, 2)
	for i := range agents {
		go func() {
			c, _, err := connect(ctx, agents[i], cards[i], cards[1-i])
			if err != nil {
				results <- end{err: err}
				return
			}
			var conn net.Conn = c
			if i == 1 {
				conn = &slowSender{Conn: c}
			}
			m, err := measure(ctx, conn, cards[i], cards[1-i], 30, func(metrics) {})
			results <- end{m, err}
		}()
	}
	for range agents {
		r := <-results
		t.Log(r.m.Sent, r.m.Replies, r.m.Received, r.m.ElapsedMS, r.err)
		if r.err != nil || r.m.Replies != 30 || r.m.Received != 30 || !r.m.PeerFinished || !r.m.FinishConfirmed {
			t.Fatal("premature finish", r.err, r.m)
		}
	}
}
