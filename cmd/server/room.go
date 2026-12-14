package main

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode"

	"duo/internal/shared"
	"github.com/coder/websocket"
	"github.com/pion/rtp"
	"github.com/pion/webrtc/v4"
	"golang.org/x/time/rate"
)

var opus = webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus, ClockRate: 48000, Channels: 2, SDPFmtpLine: "minptime=10;useinbandfec=1;maxaveragebitrate=32000;stereo=0"}

type Room struct {
	mu      sync.Mutex
	api     *webrtc.API
	members map[*Peer]bool
}
type Peer struct {
	ws       *websocket.Conn
	name     string
	muted    bool
	out      *webrtc.TrackLocalStaticRTP
	events   chan shared.Msg
	timeline timeline
	source   *byte
}

// Continue the listener's SRTP packet index across partner changes.
// Preserve packet gaps so Opus can conceal a lost packet.
type timeline struct {
	source              *byte
	lastSeq, seqDelta   uint16
	lastTime, timeDelta uint32
}

func (t *timeline) translate(src *byte, p *rtp.Packet) {
	if t.source != src {
		if t.source != nil {
			t.seqDelta = t.lastSeq + 1 - p.SequenceNumber
			t.timeDelta = t.lastTime + 960 - p.Timestamp
			p.Marker = true
		}
		t.source = src
	}
	p.SequenceNumber += t.seqDelta
	p.Timestamp += t.timeDelta
	t.lastSeq = p.SequenceNumber
	t.lastTime = p.Timestamp
}
func (r *Room) forward(from *Peer, track *webrtc.TrackRemote) {
	limit := rate.NewLimiter(100, 50)
	for {
		pkt, _, err := track.ReadRTP()
		if err != nil {
			return
		}
		if len(pkt.Payload) > 650 || !limit.Allow() {
			continue
		}
		pkt.Header = rtp.Header{Version: 2, SequenceNumber: pkt.SequenceNumber, Timestamp: pkt.Timestamp, Marker: pkt.Marker}
		r.mu.Lock()
		if r.members[from] && !from.muted {
			for to, ready := range r.members {
				if ready && to != from {
					to.timeline.translate(from.source, pkt)
					_ = to.out.WriteRTP(pkt)
				}
			}
		}
		r.mu.Unlock()
	}
}
func (r *Room) notifyLocked() {
	for p, ready := range r.members {
		if !ready {
			continue
		}
		event := shared.Msg{Type: "peer"}
		for other, active := range r.members {
			if active && other != p {
				event.Name = other.name
				event.Muted = other.muted
			}
		}
		select {
		case p.events <- event:
		default:
			go p.ws.CloseNow()
		}
	}
}
func (r *Room) serve(ws *websocket.Conn) {
	hello, err := shared.Read(ws, 12*time.Second)
	name := strings.TrimSpace(hello.Name)
	if err != nil || hello.Type != "offer" || name == "" || len([]rune(name)) > 16 || strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.Count(hello.SDP, "\nm=") != 1 || !strings.Contains(hello.SDP, "m=audio ") {
		shared.Write(ws, shared.Msg{Type: "error", Code: "offer"})
		return
	}
	p := &Peer{source: new(byte), ws: ws, name: name, muted: hello.Muted, events: make(chan shared.Msg, 12)}
	r.mu.Lock()
	if len(r.members) >= 2 {
		r.mu.Unlock()
		shared.Write(ws, shared.Msg{Type: "error", Code: "full"})
		return
	}
	r.members[p] = false
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.members, p)
		r.notifyLocked()
		log.Printf("离开 | %d/2", len(r.members))
		r.mu.Unlock()
	}()
	pc, err := r.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return
	}
	defer pc.Close()
	p.out, err = webrtc.NewTrackLocalStaticRTP(opus, "voice", "duo")
	if err != nil {
		return
	}
	sender, err := pc.AddTrack(p.out)
	if err != nil {
		return
	}
	go func() {
		for {
			if _, _, e := sender.ReadRTCP(); e != nil {
				return
			}
		}
	}()
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if tr.Kind() == webrtc.RTPCodecTypeAudio {
			r.forward(p, tr)
		}
	})
	pc.OnConnectionStateChange(func(s webrtc.PeerConnectionState) {
		if s == webrtc.PeerConnectionStateFailed {
			ws.CloseNow()
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if _, ok := r.members[p]; !ok {
			return
		}
		if s == webrtc.PeerConnectionStateConnected {
			r.members[p] = true
			log.Printf("已接通 | %d/2", len(r.members))
			r.notifyLocked()
		} else if s == webrtc.PeerConnectionStateDisconnected || s == webrtc.PeerConnectionStateClosed {
			r.members[p] = false
			r.notifyLocked()
		}
	})
	if err = answer(pc, ws, hello.SDP); err != nil {
		log.Println("协商失败")
		shared.Write(ws, shared.Msg{Type: "error", Code: "offer"})
		return
	}
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case ev := <-p.events:
				if shared.Write(ws, ev) != nil {
					ws.CloseNow()
					return
				}
			case <-stop:
				return
			}
		}
	}()
	budget := rate.NewLimiter(8, 20)
	for {
		m, e := shared.Read(ws, 18*time.Second)
		if e != nil || !budget.Allow() {
			return
		}
		switch m.Type {
		case "mute":
			r.mu.Lock()
			// A long mute must not look like a burst of lost SRTP packets.
			if p.muted && !m.Muted {
				p.source = new(byte)
			}
			p.muted = m.Muted
			r.notifyLocked()
			r.mu.Unlock()
		case "ping":
			if shared.Write(ws, shared.Msg{Type: "pong"}) != nil {
				return
			}
		default:
			return
		}
	}
}
func answer(pc *webrtc.PeerConnection, ws *websocket.Conn, sdp string) error {
	if err := pc.SetRemoteDescription(webrtc.SessionDescription{Type: webrtc.SDPTypeOffer, SDP: sdp}); err != nil {
		return err
	}
	ans, err := pc.CreateAnswer(nil)
	if err != nil {
		return err
	}
	done := webrtc.GatheringCompletePromise(pc)
	if err = pc.SetLocalDescription(ans); err != nil {
		return err
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		return fmt.Errorf("ICE timeout")
	}
	desc := pc.LocalDescription()
	if desc == nil || !strings.Contains(desc.SDP, "a=candidate:") {
		return fmt.Errorf("no interface")
	}
	return shared.Write(ws, shared.Msg{Type: "answer", SDP: desc.SDP})
}
