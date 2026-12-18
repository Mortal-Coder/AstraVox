package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
	"net"
	"slices"
	"time"
)

const (
	packetBytes = 40
	interval    = 20 * time.Millisecond
	probes      = 1500
	drain       = 1500 * time.Millisecond
)

type metrics struct {
	SeriesMS                                      []*float64
	PeerFinished, FinishConfirmed                 bool
	IncomingLossPct                               *float64 `json:",omitempty"`
	ElapsedMS                                     int64
	Sent, Replies, Received, Duplicate, Reordered int
	MinMS, MeanMS, P50MS, P95MS, MaxMS, JitterMS  float64
	LossPct                                       *float64 `json:",omitempty"`
}
type samples struct {
	rtt      []time.Duration
	sent     []time.Time
	received []bool
	highest  int
	m        metrics
}

func newSamples(n int) *samples {
	return &samples{rtt: make([]time.Duration, n), sent: make([]time.Time, n), received: make([]bool, n), highest: -1}
}
func (s *samples) ack(i int, now time.Time) {
	if i < 0 || i >= s.m.Sent {
		return
	}
	if s.rtt[i] > 0 {
		s.m.Duplicate++
		return
	}
	if i < s.highest {
		s.m.Reordered++
	}
	s.highest = max(i, s.highest)
	s.rtt[i] = max(time.Nanosecond, now.Sub(s.sent[i]))
	s.m.Replies++
}
func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }
func (s *samples) snapshot(final bool) metrics {
	m := s.m
	if final && m.Sent > 0 {
		loss := 100 * float64(m.Sent-m.Replies) / float64(m.Sent)
		m.LossPct = &loss
		if m.PeerFinished {
			incoming := 100 * float64(len(s.received)-m.Received) / float64(len(s.received))
			m.IncomingLossPct = &incoming
		}
	}
	if m.Replies == 0 {
		return m
	}
	values := make([]float64, 0, m.Replies)
	const bucket = int(time.Second / interval)
	m.SeriesMS = make([]*float64, (m.Sent+bucket-1)/bucket)
	count := make([]int, len(m.SeriesMS))
	for i, d := range s.rtt[:m.Sent] {
		if d == 0 {
			continue
		}
		v := ms(d)
		j := i / bucket
		if count[j] == 0 {
			m.SeriesMS[j] = new(float64)
		}
		count[j]++
		*m.SeriesMS[j] += (v - *m.SeriesMS[j]) / float64(count[j])
		if len(values) > 0 {
			m.JitterMS += math.Abs(v - values[len(values)-1])
		}
		values = append(values, v)
		m.MeanMS += v
	}
	slices.Sort(values)
	m.MinMS = values[0]
	m.MaxMS = values[len(values)-1]
	m.P50MS = values[(len(values)-1)/2]
	m.P95MS = values[(95*len(values)-1)/100]
	m.MeanMS /= float64(m.Replies)
	m.JitterMS /= float64(max(1, m.Replies-1))
	return m
}

// Directional authentication prevents the other direction's frames and
// stale sessions from being counted as replies. No voice or file content.
type key [32]byte

func derive(a, b card) key { return sha256.Sum256([]byte("AVP2/" + a.Password + "/" + b.Password)) }
func packet(k key, kind byte, seq int) []byte {
	p := make([]byte, packetBytes)
	copy(p, "AVP2")
	p[4] = kind
	binary.BigEndian.PutUint32(p[5:9], uint32(seq))
	mac := hmac.New(sha256.New, k[:])
	mac.Write(p[:24])
	copy(p[24:], mac.Sum(nil))
	return p
}

type event struct {
	kind byte
	seq  int
	at   time.Time
}

func parse(k key, p []byte, n int) (event, bool) {
	if len(p) != packetBytes || string(p[:4]) != "AVP2" {
		return event{}, false
	}
	seq := int(binary.BigEndian.Uint32(p[5:9]))
	if seq < 0 || seq >= n || !hmac.Equal(packet(k, p[4], seq), p) {
		return event{}, false
	}
	return event{p[4], seq, time.Now()}, true
}

// Both directions use independent local monotonic clocks. Each side sends
// one probe every 20 ms and echoes at most once for each peer sequence.
func measure(ctx context.Context, c net.Conn, local, remote card, n int, report func(metrics)) (metrics, error) {
	out, in := derive(local, remote), derive(remote, local)
	send := func(kind byte, i int) error { _, err := c.Write(packet(out, kind, i)); return err }
	s := newSamples(n)
	events := make(chan event, 128)
	done := make(chan struct{})
	defer close(done)
	defer func() { _ = c.SetReadDeadline(time.Now()) }()
	go func() {
		defer close(events)
		var buf [2048]byte
		for {
			size, err := c.Read(buf[:])
			if err != nil {
				return
			}
			e, valid := parse(in, buf[:size], n)
			if !valid {
				continue
			}
			select {
			case events <- e:
			case <-done:
				return
			}
		}
	}()
	start := time.Now()
	tick := time.NewTicker(interval)
	defer tick.Stop()
	var finish <-chan time.Time
	var lastHello, lastResponse, timeReported, lastFinish, lastAck time.Time
	active := false
	for {
		select {
		case <-ctx.Done():
			return s.snapshot(false), ctx.Err()
		case e, ok := <-events:
			if !ok {
				return s.snapshot(false), errors.New("数据通道已断开")
			}
			switch e.kind {
			case 'H':
				if e.at.Sub(lastResponse) > 60*time.Millisecond {
					if err := send('R', 0); err != nil {
						return s.snapshot(false), err
					}
					lastResponse = e.at
				}
			case 'F':
				s.m.PeerFinished = true
				if e.at.Sub(lastAck) > 50*time.Millisecond {
					if err := send('E', 0); err != nil {
						return s.snapshot(false), err
					}
					lastAck = e.at
				}
			case 'E':
				if s.m.Sent == n {
					s.m.FinishConfirmed = true
				}
			case 'R':
				active = true
			case 'Q':
				active = true
				if !s.received[e.seq] {
					s.received[e.seq] = true
					s.m.Received++
					if err := send('A', e.seq); err != nil {
						return s.snapshot(false), err
					}
				}
			case 'A':
				s.ack(e.seq, e.at)
			}
		case <-tick.C:
			now := time.Now()
			if !active {
				if now.Sub(start) > 5*time.Second {
					return s.snapshot(false), errors.New("ICE 已连接，但探测握手超时")
				}
				if now.Sub(lastHello) >= 100*time.Millisecond {
					if err := send('H', 0); err != nil {
						return s.snapshot(false), err
					}
					lastHello = now
				}
				continue
			}
			if i := s.m.Sent; i < n {
				s.sent[i] = now
				if err := send('Q', i); err != nil {
					return s.snapshot(false), err
				}
				s.m.Sent++
			}
			s.m.ElapsedMS = now.Sub(start).Milliseconds()
			// Neither side drains while the other peer is still sending.
			if s.m.Sent == n {
				if !s.m.FinishConfirmed && now.Sub(lastFinish) >= 100*time.Millisecond {
					if err := send('F', 0); err != nil {
						return s.snapshot(false), err
					}
					lastFinish = now
				}
				if finish == nil && s.m.PeerFinished && s.m.FinishConfirmed {
					finish = time.After(drain)
				}
			}
			if now.Sub(timeReported) >= 400*time.Millisecond {
				report(s.snapshot(false))
				timeReported = now
			}
		case <-finish:
			m := s.snapshot(true)
			if m.Replies == 0 || m.Received == 0 {
				return m, errors.New("未收到双向探测数据")
			}
			return m, nil
		}
	}
}
