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

const (
	maxCapacity  = 5
	eventBacklog = 24
)

func validCapacity(capacity int) bool {
	return capacity == 2 || capacity == 4 || capacity == maxCapacity
}

type Room struct {
	files    fileHub
	archive  *archive
	mu       sync.Mutex
	api      *webrtc.API
	members  map[*Peer]bool
	capacity int
}
type Peer struct {
	separate bool
	chat     bool
	profiles bool
	avatar   string
	ws       *websocket.Conn
	name     string
	muted    bool
	seat     int
	out      [maxCapacity - 1]output
	events   chan shared.Msg
	source   *byte
}

type output struct {
	track    *webrtc.TrackLocalStaticRTP
	timeline timeline
}

// Remove the listener's own seat from the room order. Empty seats keep their
// tracks, so a departure never moves another voice to a different stream.
func (p *Peer) slot(other *Peer) int {
	if other.seat > p.seat {
		return other.seat - 1
	}
	return other.seat
}

func (r *Room) reserve(p *Peer, capacity int) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !validCapacity(capacity) {
		return "offer"
	}
	if len(r.members) == 0 {
		r.capacity = capacity
	}
	if r.capacity != capacity {
		return fmt.Sprintf("room%d", r.capacity)
	}
	if len(r.members) >= capacity {
		return "full"
	}
	var taken [maxCapacity]bool
	for member := range r.members {
		taken[member.seat] = true
	}
	for taken[p.seat] {
		p.seat++
	}
	r.members[p] = false
	return ""
}

func validOffer(sdp string, capacity int) bool {
	if !validCapacity(capacity) {
		return false
	}
	media := strings.Split(strings.ReplaceAll(sdp, "\r\n", "\n"), "\nm=")
	if len(media) != capacity {
		return false
	}
	for i, section := range media[1:] {
		if !strings.HasPrefix(section, "audio ") {
			return false
		}
		direction := "sendrecv"
		if i > 0 {
			direction = "recvonly"
		}
		if !strings.Contains(section+"\n", "\na="+direction+"\n") {
			return false
		}
	}
	return true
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
					out := &to.out[to.slot(from)]
					copyPacket := *pkt
					out.timeline.translate(from.source, &copyPacket)
					_ = out.track.WriteRTP(&copyPacket)
				}
			}
		}
		r.mu.Unlock()
	}
}

// Send images separately from frequent mute notices. Only capable clients
// receive these, and a sender can never choose its own slot or display name.
func (p *Peer) sendAvatar(from *Peer) {
	if !p.profiles || p == from {
		return
	}
	select {
	case p.events <- shared.Msg{Type: "avatar", Name: from.name, Slot: p.slot(from), Avatar: from.avatar}:
	default:
		go p.ws.CloseNow()
	}
}
func (r *Room) setAvatar(p *Peer, value string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p.avatar == value {
		return
	}
	p.avatar = value
	if r.members[p] {
		for to, ready := range r.members {
			if ready {
				to.sendAvatar(p)
			}
		}
	}
}

func (r *Room) notifyLocked() {
	for p, ready := range r.members {
		if !ready {
			continue
		}
		event := shared.Msg{Type: "peer", Capacity: r.capacity}
		for other, active := range r.members {
			if active && other != p {
				if (p.chat || p.separate) && (other.chat || other.separate) {
					event.ChatPeers++
				}
				if r.capacity == 2 {
					// Keep the original wire representation for older two-seat clients.
					event.Name = other.name
					event.Muted = other.muted
				} else {
					event.Peers = append(event.Peers, shared.Member{Slot: p.slot(other), Name: other.name, Muted: other.muted})
				}
			}
		}
		select {
		case p.events <- event:
		default:
			go p.ws.CloseNow()
		}
	}
}
func validNickname(name string) bool {
	return strings.TrimSpace(name) != "" && len([]rune(name)) <= 16 && strings.IndexFunc(name, unicode.IsControl) < 0
}
func (r *Room) serve(ws *websocket.Conn) {
	hello, err := shared.Read(ws, 12*time.Second)
	capacity := hello.Capacity
	if capacity == 0 {
		capacity = 2
	}
	name := strings.TrimSpace(hello.Name)
	if err != nil || hello.Type != "offer" || !validNickname(name) || !validOffer(hello.SDP, capacity) {
		shared.Write(ws, shared.Msg{Type: "error", Code: "offer"})
		return
	}
	separate := hello.Separate && r.archive != nil
	p := &Peer{separate: separate, chat: hello.Chat && !separate, profiles: hello.Profiles, source: new(byte), ws: ws, name: name, muted: hello.Muted, events: make(chan shared.Msg, eventBacklog)}
	if code := r.reserve(p, capacity); code != "" {
		shared.Write(ws, shared.Msg{Type: "error", Code: code})
		return
	}
	defer func() {
		r.mu.Lock()
		delete(r.members, p)
		r.notifyLocked()
		log.Printf("离开 | %d/%d", len(r.members), capacity)
		r.mu.Unlock()
	}()
	pc, err := r.api.NewPeerConnection(webrtc.Configuration{})
	if err != nil {
		return
	}
	defer pc.Close()
	for i := 0; i < capacity-1; i++ {
		track, err := webrtc.NewTrackLocalStaticRTP(opus, fmt.Sprintf("voice%d", i), fmt.Sprintf("duo%d", i))
		if err != nil {
			return
		}
		p.out[i].track = track
		sender, err := pc.AddTrack(track)
		if err != nil {
			return
		}
		go func() {
			for {
				if _, _, err := sender.ReadRTCP(); err != nil {
					return
				}
			}
		}()
	}
	var input sync.Once
	pc.OnTrack(func(tr *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		if tr.Kind() == webrtc.RTPCodecTypeAudio {
			input.Do(func() { r.forward(p, tr) })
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
			if r.members[p] {
				return
			}
			r.members[p] = true
			log.Printf("已接通 | %d/%d", len(r.members), capacity)
			r.notifyLocked()
			for other, ready := range r.members {
				if !ready || other == p {
					continue
				}
				if other.avatar != "" {
					p.sendAvatar(other)
				}
				if p.avatar != "" {
					other.sendAvatar(p)
				}
			}
		} else if s == webrtc.PeerConnectionStateDisconnected || s == webrtc.PeerConnectionStateClosed {
			r.members[p] = false
			r.notifyLocked()
		}
	})
	if err = answer(pc, ws, hello.SDP, separate); err != nil {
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
	avatars := rate.NewLimiter(1, 3)
	chats := rate.NewLimiter(1, 4)
	chatFlood := rate.NewLimiter(8, 20)
	for {
		m, e := shared.Read(ws, 18*time.Second)
		if e != nil {
			return
		}
		// Separate chat from the existing mute / ping budget, including PTT bursts.
		if m.Type == "chat" && p.chat {
			if !chatFlood.Allow() {
				return
			}
			r.chatMessage(p, m, chats.Allow())
			continue
		}
		if !budget.Allow() {
			return
		}
		switch m.Type {
		case "avatar":
			if p.profiles && avatars.Allow() && shared.ValidAvatar(m.Avatar) {
				r.setAvatar(p, m.Avatar)
			}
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
func answer(pc *webrtc.PeerConnection, ws *websocket.Conn, sdp string, separate bool) error {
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
	return shared.Write(ws, shared.Msg{Type: "answer", Separate: separate, Chat: true, Profiles: true, SDP: desc.SDP})
}
