package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
)

// The two peers gather before exchanging cards. No rendezvous service or TURN.
// Only send UDP host and server-reflexive endpoints, never arbitrary SDP.
const maxEndpoints = 16
const prefix = "AVP1."

type card struct {
	Mode     string           `json:"t"`
	User     string           `json:"u"`
	Password string           `json:"p"`
	Hosts    []netip.AddrPort `json:"h,omitempty"`
	Mapped   []netip.AddrPort `json:"m,omitempty"`
}
type counts struct {
	Host   int
	Mapped int
}

func (c card) counts() counts { return counts{len(c.Hosts), len(c.Mapped)} }
func (c card) encode() string {
	b, _ := json.Marshal(c)
	return prefix + base64.RawURLEncoding.EncodeToString(b)
}

var letters = regexp.MustCompile("^[A-Za-z]+$")
var invalidCard = errors.New("连接码无效或不完整，请让对方重新复制整段连接码")

func endpointOK(ap netip.AddrPort, mode string) bool {
	ip := ap.Addr()
	if mode == "loop" {
		return ip == netip.MustParseAddr("127.0.0.1") && ap.Port() >= 1024
	}
	return ip.Zone() == "" && ip.IsGlobalUnicast() && !ip.Is4In6() && ap.Port() >= 1024
}
func decodeCard(s, own, mode string) (card, error) {
	if len(s) > 4096 {
		return card{}, invalidCard
	}
	s = strings.Join(strings.Fields(s), "")
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, prefix))
	var c card
	if !strings.HasPrefix(s, prefix) || err != nil || json.Unmarshal(data, &c) != nil ||
		len(c.User) != 16 || len(c.Password) != 32 || !letters.MatchString(c.User) || !letters.MatchString(c.Password) ||
		len(c.Hosts)+len(c.Mapped) == 0 || len(c.Hosts)+len(c.Mapped) > maxEndpoints {
		return card{}, invalidCard
	}
	if c.Mode != mode {
		return card{}, errors.New("请双方选择相同探测方式，再生成新码")
	}
	if (mode == "direct" || mode == "loop") && len(c.Mapped) > 0 || mode == "mapped" && len(c.Hosts) > 0 {
		return card{}, invalidCard
	}
	if c.User == own {
		return card{}, errors.New("这是本机的连接码，请粘贴队友的连接码")
	}
	for _, list := range [][]netip.AddrPort{c.Hosts, c.Mapped} {
		for _, ap := range list {
			if !endpointOK(ap, mode) {
				return card{}, invalidCard
			}
		}
	}
	return c, nil
}

// Local diagnostics bind real UDP sockets on 127.0.0.1 only. Avoid
// enumerating or advertising any physical adapter in this mode.
type loopOnly struct{ stdnet.Net }

func (*loopOnly) Interfaces() ([]*transport.Interface, error) {
	dev := transport.NewInterface(net.Interface{Index: 1, Name: "lo", Flags: net.FlagUp | net.FlagLoopback})
	dev.AddAddress(&net.IPNet{IP: net.IPv4(127, 0, 0, 1), Mask: net.CIDRMask(8, 32)})
	return []*transport.Interface{dev}, nil
}

func gather(ctx context.Context, server, mode string, options ...ice.AgentOption) (*ice.Agent, card, error) {
	var c card
	c.Mode = mode
	if mode == "loop" || mode == "direct" {
		server = ""
	}
	if mode == "loop" {
		options = append(options, ice.WithIncludeLoopback(), ice.WithNet(&loopOnly{}))
	}
	types := []ice.CandidateType{ice.CandidateTypeHost}
	if server != "" {
		u, err := stun.ParseURI("stun:" + server)
		if err != nil {
			return nil, c, errors.New("STUN 地址无效")
		}
		options = append(options, ice.WithUrls([]*stun.URI{u}))
		types = append(types, ice.CandidateTypeServerReflexive)
	}
	options = append(options, ice.WithCandidateTypes(types), ice.WithNetworkTypes([]ice.NetworkType{ice.NetworkTypeUDP4, ice.NetworkTypeUDP6}),
		ice.WithMulticastDNSMode(ice.MulticastDNSModeDisabled), ice.WithSTUNGatherTimeout(4*time.Second),
		ice.WithFailedTimeout(45*time.Second), ice.WithDisconnectedTimeout(6*time.Second))
	a, err := ice.NewAgentWithOptions(options...)
	if err != nil {
		return nil, c, err
	}
	success := false
	defer func() {
		if !success {
			_ = a.Close()
		}
	}()
	done := make(chan struct{})
	if err = a.OnCandidate(func(x ice.Candidate) {
		if x == nil {
			close(done)
		}
	}); err != nil {
		return nil, c, err
	}
	if err = a.GatherCandidates(); err != nil {
		return nil, c, err
	}
	select {
	case <-ctx.Done():
		return nil, c, ctx.Err()
	case <-done:
	}
	c.User, c.Password, err = a.GetLocalUserCredentials()
	if err != nil {
		return nil, c, err
	}
	candidates, err := a.GetLocalCandidates()
	if err != nil {
		return nil, c, err
	}
	for _, x := range candidates {
		ip, e := netip.ParseAddr(x.Address())
		if e != nil {
			continue
		}
		ap := netip.AddrPortFrom(ip.Unmap(), uint16(x.Port()))
		if !endpointOK(ap, mode) {
			continue
		}
		switch x.Type() {
		case ice.CandidateTypeHost:
			c.Hosts = append(c.Hosts, ap)
		case ice.CandidateTypeServerReflexive:
			c.Mapped = append(c.Mapped, ap)
		}
	}
	if len(c.Mapped) > maxEndpoints {
		c.Mapped = c.Mapped[:maxEndpoints]
	}
	if n := maxEndpoints - len(c.Mapped); len(c.Hosts) > n {
		c.Hosts = c.Hosts[:n]
	}
	if len(c.Mapped)+len(c.Hosts) == 0 {
		return nil, c, errors.New("没有可用网络接口")
	}
	success = true
	return a, c, nil
}

func connect(ctx context.Context, a *ice.Agent, local, remote card) (*ice.Conn, string, error) {
	for _, ap := range remote.Hosts {
		x, err := ice.NewCandidateHost(&ice.CandidateHostConfig{Network: "udp", Address: ap.Addr().String(), Port: int(ap.Port()), Component: 1})
		if err != nil {
			return nil, "", err
		}
		if err = a.AddRemoteCandidate(x); err != nil {
			return nil, "", err
		}
	}
	for _, ap := range remote.Mapped {
		x, err := ice.NewCandidateServerReflexive(&ice.CandidateServerReflexiveConfig{Network: "udp", Address: ap.Addr().String(), Port: int(ap.Port()), Component: 1})
		if err != nil {
			return nil, "", err
		}
		if err = a.AddRemoteCandidate(x); err != nil {
			return nil, "", err
		}
	}
	// Each end independently arrives at the opposite role.
	dial := a.Accept
	if local.User < remote.User {
		dial = a.Dial
	}
	conn, err := dial(ctx, remote.User, remote.Password)
	if err != nil {
		return nil, "", err
	}
	pair, err := a.GetSelectedCandidatePair()
	if err != nil || pair == nil {
		return nil, "", errors.New("ICE 无选中路径")
	}
	return conn, fmt.Sprintf("%s · %s → %s", pair.Local.NetworkType(), pair.Local.Type(), pair.Remote.Type()), nil
}
