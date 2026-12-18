package main

import (
	"context"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/ice/v4"
	"github.com/pion/stun/v4"
	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
)

// Keep the exact ICE gathering socket active during the manual exchange.
// Binding indications need no response and do not compete with the ICE reader.
type refreshNet struct {
	transport.Net
	ctx      context.Context
	sent     atomic.Int32
	interval time.Duration
}
type refreshSocket struct {
	transport.UDPConn
	owner *refreshNet
	once  sync.Once
}

func (n *refreshNet) ListenUDP(network string, addr *net.UDPAddr) (transport.UDPConn, error) {
	sock, err := n.Net.ListenUDP(network, addr)
	if err != nil {
		return nil, err
	}
	return &refreshSocket{UDPConn: sock, owner: n}, nil
}
func (s *refreshSocket) WriteTo(p []byte, dst net.Addr) (int, error) {
	n, err := s.UDPConn.WriteTo(p, dst)
	if err == nil && stun.IsMessage(p) && p[0] == 0 && p[1] == 1 {
		s.once.Do(func() {
			msg := &stun.Message{Raw: p}
			// Peer checks have USERNAME; never refresh to an address from a card.
			if msg.Decode() != nil || msg.Contains(stun.AttrUsername) {
				return
			}
			go func() {
				tick := time.NewTicker(s.owner.interval)
				defer tick.Stop()
				for {
					select {
					case <-s.owner.ctx.Done():
						return
					case <-tick.C:
						m, e := stun.Build(stun.TransactionID, stun.NewType(stun.MethodBinding, stun.ClassIndication), stun.Fingerprint)
						if e != nil {
							return
						}
						if _, e = s.UDPConn.WriteTo(m.Raw, dst); e != nil {
							return
						}
						s.owner.sent.Add(1)
					}
				}
			}()
		})
	}
	return n, err
}

func gatherLive(ctx, refresh context.Context, server, mode string, netw *refreshNet) (*ice.Agent, card, error) {
	if mode == "loop" || mode == "direct" {
		return gather(ctx, server, mode)
	}
	base, err := stdnet.NewNet()
	if err != nil {
		return nil, card{}, err
	}
	netw.Net = base
	netw.ctx = refresh
	netw.interval = 10 * time.Second
	return gather(ctx, server, mode, ice.WithNet(netw))
}

type pairStats struct {
	Network, Local, Remote, State    string
	Nominated                        bool
	Sent, Inbound, Answers, Answered uint64
}
type iceReport struct {
	Pairs                                      []pairStats
	Sent, Inbound, Answers, Answered, Repeated uint64
}

func iceStats(a *ice.Agent) iceReport {
	var out iceReport
	candidates := map[string]ice.CandidateStats{}
	for _, c := range slices.Concat(a.GetLocalCandidatesStats(), a.GetRemoteCandidatesStats()) {
		candidates[c.ID] = c
	}
	for _, p := range a.GetCandidatePairsStats() {
		l, r := candidates[p.LocalCandidateID], candidates[p.RemoteCandidateID]
		q := pairStats{l.NetworkType.String(), l.CandidateType.String(), r.CandidateType.String(), p.State.String(), p.Nominated,
			p.RequestsSent, p.RequestsReceived, p.ResponsesReceived, p.ResponsesSent}
		out.Pairs = append(out.Pairs, q)
		out.Sent += q.Sent
		out.Inbound += q.Inbound
		out.Answers += q.Answers
		out.Answered += q.Answered
		if q.Sent > 1 {
			out.Repeated += q.Sent - 1
		}
	}
	return out
}
func (p iceReport) explanation() (string, string) {
	switch {
	case len(p.Pairs) == 0:
		return "no-pair", "没有形成候选地址对，请检查双方是否有相同的 IP 协议。"
	case p.Answers > 0:
		return "not-selected", "收到了检查响应，但没有选定路径。请比较两端配对状态。"
	case p.Inbound > 0:
		return "inbound-only", "收到队友的检查请求，本端发出的检查未收到有效响应。请对照另一端报告。"
	case p.Sent > 0:
		return "no-return", "已发出连接检查，本端未收到队友的有效请求或响应。请对照双方报告，不能据此判断 NAT 类型。"
	default:
		return "no-checks", "形成了候选对，但未记录到发出的检查请求。"
	}
}
