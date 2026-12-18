package main

import (
	"context"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/pion/stun/v4"
)

const secondSTUN = "stun.l.google.com:19302"

// The report contains no raw endpoints or interface names.
type adapter struct {
	Kind             string
	V4, V6, PublicV6 int
}
type networkInfo struct {
	Adapters      []adapter
	AdapterStatus string
	Checks        []familyReport
}
type observation struct {
	Source    string
	Status    string
	ElapsedMS int64
}
type familyReport struct {
	Family             string
	STUN               []observation
	Mapping, Filtering string
}

func interfaces() networkInfo {
	info := networkInfo{AdapterStatus: "ok"}
	list, err := net.Interfaces()
	if err != nil {
		info.AdapterStatus = "unavailable"
		return info
	}
	for _, dev := range list {
		if dev.Flags&net.FlagUp == 0 || dev.Flags&net.FlagLoopback != 0 {
			continue
		}
		a := adapter{Kind: "unclassified"}
		name := strings.ToLower(dev.Name)
		for _, key := range []string{"tun", "tap", "clash", "mihomo", "vpn", "wireguard", "virtual", "vethernet", "vmnet", "tailscale", "zerotier", "wsl", "docker", "utun", "虚拟", "meta adapter"} {
			if strings.Contains(name, key) {
				a.Kind = "possible-virtual"
				break
			}
		}
		if a.Kind == "unclassified" && dev.Flags&net.FlagPointToPoint != 0 {
			a.Kind = "possible-virtual"
		}
		if a.Kind == "unclassified" {
			for _, key := range []string{"ethernet", "wi-fi", "wlan", "以太网", "无线局域网", "en0", "eth"} {
				if strings.Contains(name, key) {
					a.Kind = "possible-physical"
					break
				}
			}
		}
		addrs, err := dev.Addrs()
		if err != nil {
			info.AdapterStatus = "partial"
			continue
		}
		for _, addr := range addrs {
			p, err := netip.ParsePrefix(addr.String())
			if err != nil {
				continue
			}
			ip := p.Addr().Unmap()
			if !ip.IsGlobalUnicast() {
				continue
			}
			if ip.Is4() {
				a.V4++
			} else {
				a.V6++
				if global6.Contains(ip) {
					a.PublicV6++
				}
			}
		}
		info.Adapters = append(info.Adapters, a)
	}
	return info
}

var global6 = netip.MustParsePrefix("2000::/3")

func networks(mode string) []string {
	switch mode {
	case "v4", "loop":
		return []string{"udp4"}
	case "v6":
		return []string{"udp6"}
	}
	return []string{"udp4", "udp6"}
}
func servers(primary string) []string {
	var out []string
	for _, server := range strings.Split(primary, ",") {
		if s := strings.TrimSpace(server); s != "" && len(out) < 2 {
			out = append(out, s)
		}
	}
	return out
}
func diagnose(ctx context.Context, mode, primary string) networkInfo {
	info := interfaces()
	if mode == "direct" || mode == "loop" {
		return info
	}
	families := networks(mode)
	type item struct {
		i int
		r familyReport
	}
	ch := make(chan item, len(families))
	for i, f := range families {
		go func() { ch <- item{i, runFamily(ctx, f, servers(primary))} }()
	}
	info.Checks = make([]familyReport, len(families))
	for range families {
		v := <-ch
		info.Checks[v.i] = v.r
	}
	return info
}
func resolve(ctx context.Context, family, server string) (netip.AddrPort, error) {
	host, port, err := net.SplitHostPort(server)
	if err != nil {
		return netip.AddrPort{}, err
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return netip.AddrPort{}, net.InvalidAddrError("port")
	}
	dns, stop := context.WithTimeout(ctx, 1300*time.Millisecond)
	defer stop()
	ips, err := net.DefaultResolver.LookupNetIP(dns, "ip"+family[3:], host)
	if err != nil || len(ips) == 0 {
		return netip.AddrPort{}, net.InvalidAddrError("resolve")
	}
	return netip.AddrPortFrom(ips[0].Unmap(), uint16(n)), nil
}

type binding struct {
	mapped, other netip.AddrPort
	status        string
}

func endpoint(ip net.IP, port int) netip.AddrPort {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok || port <= 0 || port > 65535 {
		return netip.AddrPort{}
	}
	return netip.AddrPortFrom(addr.Unmap(), uint16(port))
}

// Send only to a configured endpoint. An OTHER-ADDRESS is used to validate
// the origin of a changed reply, never as a destination supplied by a peer.
func bindTest(ctx context.Context, c *net.UDPConn, dst, expected netip.AddrPort, change byte) binding {
	req, err := stun.Build(stun.TransactionID, stun.BindingRequest)
	if err != nil {
		return binding{status: "build-error"}
	}
	if change != 0 {
		req.Add(stun.AttrChangeRequest, []byte{0, 0, 0, change})
	}
	if err := stun.Fingerprint.AddTo(req); err != nil {
		return binding{status: "build-error"}
	}
	buf := make([]byte, 2048)
	for _, wait := range []time.Duration{400 * time.Millisecond, 800 * time.Millisecond} {
		if ctx.Err() != nil {
			return binding{status: "deadline"}
		}
		deadline := time.Now().Add(wait)
		if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
			deadline = d
		}
		if c.SetDeadline(deadline) != nil {
			return binding{status: "socket-error"}
		}
		if _, err := c.WriteToUDPAddrPort(req.Raw, dst); err != nil {
			return binding{status: "send-error"}
		}
		for ctx.Err() == nil {
			n, from, err := c.ReadFromUDPAddrPort(buf)
			if err != nil {
				if e, ok := err.(net.Error); ok && e.Timeout() {
					break
				}
				return binding{status: "read-error"}
			}
			if from != expected && from != dst {
				continue
			}
			m := &stun.Message{Raw: buf[:n]}
			if m.Decode() != nil || m.TransactionID != req.TransactionID {
				continue
			}
			if m.Contains(stun.AttrFingerprint) && stun.Fingerprint.Check(m) != nil {
				continue
			}
			if m.Type == stun.BindingError {
				return binding{status: "server-rejected"}
			}
			if m.Type != stun.BindingSuccess {
				continue
			}
			if from != expected {
				return binding{status: "unchanged-origin"}
			}
			var x stun.XORMappedAddress
			if x.GetFrom(m) != nil {
				return binding{status: "no-mapping"}
			}
			mapped := endpoint(x.IP, x.Port)
			if !mapped.IsValid() || mapped.Addr().Is4() != dst.Addr().Is4() {
				return binding{status: "invalid-mapping"}
			}
			b := binding{status: "ok", mapped: mapped}
			var other stun.OtherAddress
			if other.GetFrom(m) == nil {
				b.other = endpoint(other.IP, other.Port)
			}
			return b
		}
	}
	if ctx.Err() != nil {
		return binding{status: "deadline"}
	}
	return binding{status: "timeout"}
}
func compareMappings(a, b, again netip.AddrPort) string {
	if !a.IsValid() || !b.IsValid() || !again.IsValid() {
		return "insufficient"
	}
	if a != again {
		return "unstable"
	}
	if a == b {
		return "same"
	}
	if a.Addr() != b.Addr() {
		return "address-changed"
	}
	return "port-changed"
}

// Filtering uses a fresh socket so the mapping comparison cannot open a
// pinhole for a changed origin. Timeouts by themselves are inconclusive.
func filterTest(ctx context.Context, family string, local net.IP, dst netip.AddrPort) string {
	c, err := net.ListenUDP(family, &net.UDPAddr{IP: local})
	if err != nil {
		return "inconclusive"
	}
	defer c.Close()
	baseline := bindTest(ctx, c, dst, dst, 0)
	other := baseline.other
	if baseline.status != "ok" {
		return "inconclusive"
	}
	if !other.IsValid() || other.Addr().Is4() != dst.Addr().Is4() || other.Addr() == dst.Addr() || other.Port() == dst.Port() {
		return "unsupported"
	}
	r := bindTest(ctx, c, dst, other, 6)
	if r.status == "ok" {
		return "other-address-replied"
	}
	if r.status != "timeout" {
		return "inconclusive"
	}
	r = bindTest(ctx, c, dst, netip.AddrPortFrom(dst.Addr(), other.Port()), 2)
	if r.status == "ok" {
		return "other-port-replied"
	}
	if r.status == "timeout" && bindTest(ctx, c, dst, dst, 0).status == "ok" {
		return "changed-reply-not-seen"
	}
	return "inconclusive"
}
func runFamily(ctx context.Context, family string, targets []string) familyReport {
	r := familyReport{Family: family, Mapping: "insufficient", Filtering: "unavailable"}
	var sock *net.UDPConn
	var first, second, check, filterDst netip.AddrPort
	for i, server := range targets {
		start := time.Now()
		dst, err := resolve(ctx, family, server)
		obs := observation{Source: string(rune('A' + i)), Status: "unresolved"}
		if err == nil && sock == nil {
			obs.Status = "no-route"
			// Pin both tests to the same source interface and UDP port.
			if route, e := net.DialUDP(family, nil, net.UDPAddrFromAddrPort(dst)); e == nil {
				ip := route.LocalAddr().(*net.UDPAddr).IP
				route.Close()
				sock, _ = net.ListenUDP(family, &net.UDPAddr{IP: ip})
				if sock != nil {
					defer sock.Close()
				}
			}
		}
		if err == nil && sock != nil {
			b := bindTest(ctx, sock, dst, dst, 0)
			obs.Status = b.status
			if b.status == "ok" {
				if b.other.IsValid() {
					filterDst = dst
				}
				if !first.IsValid() {
					first = b.mapped
					check = dst
				} else if dst.Addr() != check.Addr() {
					second = b.mapped
				}
			}
		}
		obs.ElapsedMS = time.Since(start).Milliseconds()
		r.STUN = append(r.STUN, obs)
	}
	if first.IsValid() {
		r.Filtering = "unsupported"
	}
	if second.IsValid() {
		again := bindTest(ctx, sock, check, check, 0)
		r.Mapping = compareMappings(first, second, again.mapped)
	}
	if filterDst.IsValid() {
		r.Filtering = filterTest(ctx, family, sock.LocalAddr().(*net.UDPAddr).IP, filterDst)
	}
	return r
}
