package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net"
	"os"
	"time"

	"github.com/pion/transport/v5"
	"github.com/pion/transport/v5/stdnet"
	"github.com/pion/webrtc/v4"
)

const (
	fileChunk  = 16 << 10
	fileQueue  = 512 << 10
	stallLimit = 30 * time.Second
)

type filePipe struct {
	dc       *webrtc.DataChannel
	incoming chan webrtc.DataChannelMessage
	low      chan struct{}
	lost     chan struct{}
}

func signalFile(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// Integration tests use real loopback UDP sockets without enumerating adapters.
type fileLoopback struct{ stdnet.Net }

func (*fileLoopback) Interfaces() ([]*transport.Interface, error) {
	nic := transport.NewInterface(net.Interface{Index: 1, Name: "lo", MTU: 65536, Flags: net.FlagUp | net.FlagLoopback})
	nic.AddAddress(&net.IPNet{IP: net.IPv4(127, 0, 0, 1), Mask: net.CIDRMask(8, 32)})
	return []*transport.Interface{nic}, nil
}

// Use a separate, reliable, ordered DataChannel. No media, TURN, or fallback
// to the chat connection. Gather candidates only after explicit acceptance.
func (t *transfer) connect(src *os.File, dst *incomingFile, loopback bool) error {
	var se webrtc.SettingEngine
	se.SetICETimeouts(6*time.Second, 14*time.Second, 2*time.Second)
	se.SetSTUNGatherTimeout(3 * time.Second)
	se.SetSCTPMaxReceiveBufferSize(1 << 20)
	se.SetSCTPMaxMessageSize(fileChunk)
	cfg := webrtc.Configuration{}
	if loopback {
		se.SetNet(&fileLoopback{})
		se.SetIncludeLoopbackCandidate(true)
	} else {
		cfg.ICEServers = []webrtc.ICEServer{{URLs: []string{"stun:stun.cloudflare.com:3478"}}}
	}
	pc, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(cfg)
	if err != nil {
		return errNoLink
	}
	defer pc.Close()
	ctx, stop := context.WithCancel(t.ctx)
	defer stop()
	id, negotiated := uint16(0), true
	dc, err := pc.CreateDataChannel("astravox.file.v1", &webrtc.DataChannelInit{ID: &id, Negotiated: &negotiated})
	if err != nil {
		return errNoLink
	}
	p := filePipe{dc: dc, incoming: make(chan webrtc.DataChannelMessage, 32), low: make(chan struct{}, 1), lost: make(chan struct{}, 1)}
	open := make(chan struct{}, 1)
	dc.OnOpen(func() { signalFile(open) })
	dc.OnError(func(error) { signalFile(p.lost) })
	dc.OnClose(func() { signalFile(p.lost) })
	dc.SetBufferedAmountLowThreshold(fileQueue / 2)
	dc.OnBufferedAmountLow(func() { signalFile(p.low) })
	dc.OnMessage(func(m webrtc.DataChannelMessage) {
		select {
		case p.incoming <- m:
		case <-ctx.Done():
		}
	})
	pc.OnConnectionStateChange(func(state webrtc.PeerConnectionState) {
		if state == webrtc.PeerConnectionStateFailed {
			signalFile(p.lost)
		}
	})
	pc.OnDataChannel(func(other *webrtc.DataChannel) { other.Close() })
	if err = t.handshake(pc); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(18 * time.Second):
		return errNoLink
	case <-p.lost:
		return errNoLink
	case <-open:
	}
	t.status("progress", 0, "")
	if t.sending {
		return t.upload(&p, src)
	}
	return t.download(&p, dst)
}
func (t *transfer) handshake(pc *webrtc.PeerConnection) error {
	remote := func(action string, kind webrtc.SDPType) error {
		sdp, err := t.wait(action, 15*time.Second)
		if err != nil {
			return err
		}
		if pc.SetRemoteDescription(webrtc.SessionDescription{Type: kind, SDP: sdp}) != nil {
			return errNoLink
		}
		return nil
	}
	if !t.sending {
		if err := remote("offer", webrtc.SDPTypeOffer); err != nil {
			return err
		}
	}
	var local webrtc.SessionDescription
	var err error
	if t.sending {
		local, err = pc.CreateOffer(nil)
	} else {
		local, err = pc.CreateAnswer(nil)
	}
	if err != nil {
		return errNoLink
	}
	gathered := webrtc.GatheringCompletePromise(pc)
	if pc.SetLocalDescription(local) != nil {
		return errNoLink
	}
	select {
	case <-t.ctx.Done():
		return t.ctx.Err()
	case <-gathered:
	case <-time.After(5 * time.Second):
	}
	desc := pc.LocalDescription()
	if desc == nil || t.ctx.Err() != nil || t.emit(desc.Type.String(), desc.SDP) != nil {
		return errNoLink
	}
	if t.sending {
		return remote("answer", webrtc.SDPTypeAnswer)
	}
	return nil
}

func (t *transfer) upload(p *filePipe, f *os.File) error {
	h := sha256.New()
	buf := make([]byte, fileChunk)
	last := time.Now()
	for n := int64(0); n < t.info.Size; {
		if t.ctx.Err() != nil {
			return t.ctx.Err()
		}
		for p.dc.BufferedAmount() >= fileQueue {
			select {
			case <-t.ctx.Done():
				return t.ctx.Err()
			case <-p.lost:
				return errInterrupted
			case <-time.After(stallLimit):
				return errTimeout
			case <-p.low:
			}
		}
		chunk := buf[:min(int64(len(buf)), t.info.Size-n)]
		if _, err := io.ReadFull(f, chunk); err != nil {
			return errRead
		}
		h.Write(chunk)
		if p.dc.Send(chunk) != nil {
			return errInterrupted
		}
		n += int64(len(chunk))
		if time.Since(last) >= 200*time.Millisecond {
			t.status("progress", max(0, n-int64(p.dc.BufferedAmount())), "")
			last = time.Now()
		}
	}
	if _, err := f.Read(buf[:1]); err != io.EOF {
		return errRead
	}
	if t.ctx.Err() != nil {
		return t.ctx.Err()
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if p.dc.SendText(digest) != nil {
		return errInterrupted
	}
	t.status("verifying", t.info.Size, "")
	// Only the receiver's post-commit receipt counts as successful delivery.
	select {
	case <-t.ctx.Done():
		return t.ctx.Err()
	case <-p.lost:
		return errInterrupted
	case <-time.After(stallLimit):
		return errTimeout
	case ack := <-p.incoming:
		if !ack.IsString || string(ack.Data) != "saved:"+digest {
			return errVerify
		}
	}
	return nil
}

func (t *transfer) download(p *filePipe, f *incomingFile) error {
	h := sha256.New()
	last := time.Now()
	timeout := time.NewTimer(stallLimit)
	defer timeout.Stop()
	var n int64
	for {
		var m webrtc.DataChannelMessage
		select {
		case <-t.ctx.Done():
			return t.ctx.Err()
		case <-p.lost:
			return errInterrupted
		case <-timeout.C:
			return errTimeout
		case m = <-p.incoming:
		}
		if t.ctx.Err() != nil {
			return t.ctx.Err()
		}
		if m.IsString {
			if n != t.info.Size || string(m.Data) != hex.EncodeToString(h.Sum(nil)) {
				return errVerify
			}
			t.status("verifying", n, "")
			name, err := f.commit(t.info.Filename)
			if err != nil {
				return errSave
			}
			t.info.Filename = name
			if p.dc.SendText("saved:"+string(m.Data)) == nil {
				// Let the sender consume the receipt and close its channel.
				select {
				case <-p.lost:
				case <-t.ctx.Done():
				case <-time.After(2 * time.Second):
				}
			}
			return nil
		}
		if len(m.Data) == 0 || len(m.Data) > fileChunk || n+int64(len(m.Data)) > t.info.Size {
			return errVerify
		}
		if _, err := f.Write(m.Data); err != nil {
			return errSave
		}
		h.Write(m.Data)
		n += int64(len(m.Data))
		timeout.Reset(stallLimit)
		if time.Since(last) >= 200*time.Millisecond {
			t.status("progress", n, "")
			last = time.Now()
		}
	}
}
