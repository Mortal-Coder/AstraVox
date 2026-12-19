// Package shared defines the narrow signaling protocol. Audio goes over SRTP only.
package shared

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/netip"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

var enc = base64.RawURLEncoding

func Token() string          { var b [32]byte; rand.Read(b[:]); return enc.EncodeToString(b[:]) }
func Pin(cert []byte) string { b := sha256.Sum256(cert); return enc.EncodeToString(b[:]) }

type Invite struct{ Addr, Pin, Secret string }

func (i Invite) String() string { return "duo1/" + i.Addr + "/" + i.Pin + "/" + i.Secret }
func Parse(s string) (Invite, error) {
	a := strings.Split(strings.TrimSpace(s), "/")
	err := errors.New("invalid invitation")
	if len(a) != 4 || a[0] != "duo1" {
		return Invite{}, err
	}
	addr, e := netip.ParseAddrPort(a[1])
	if e != nil || !addr.Addr().Is4() || addr.Port() == 0 || addr.Addr().IsUnspecified() || addr.Addr().IsMulticast() {
		return Invite{}, err
	}
	for _, v := range a[2:] {
		b, e := enc.DecodeString(v)
		if e != nil || len(b) != 32 || enc.EncodeToString(b) != v {
			return Invite{}, err
		}
	}
	return Invite{a[1], a[2], a[3]}, nil
}

// Slot is the index of this speaker's audio track at the receiving client.
type Member struct {
	Slot  int    `json:"slot"`
	Name  string `json:"name"`
	Muted bool   `json:"muted"`
}

// ChatItem is a committed room message. Only its sender receives the retry token.
type ChatItem struct {
	Cursor   int64  `json:"cursor"`
	At       int64  `json:"at"`
	Name     string `json:"name"`
	Text     string `json:"text"`
	TeamCode bool   `json:"teamCode,omitempty"`
	Self     bool   `json:"self,omitempty"`
	Nonce    string `json:"nonce,omitempty"`
}

type Msg struct {
	Files     bool        `json:"files,omitempty"`
	File      *FileSignal `json:"file,omitempty"`
	FilePeers []FilePeer  `json:"filePeers,omitempty"`
	Separate  bool        `json:"separate,omitempty"`
	Epoch     string      `json:"epoch,omitempty"`
	Cursor    int64       `json:"cursor,omitempty"`
	Nonce     string      `json:"nonce,omitempty"`
	Sender    string      `json:"sender,omitempty"`
	Items     []ChatItem  `json:"items,omitempty"`
	Chat      bool        `json:"chat,omitempty"`
	ChatPeers int         `json:"chatPeers,omitempty"`
	Text      string      `json:"text,omitempty"`
	TeamCode  bool        `json:"teamCode,omitempty"`
	Self      bool        `json:"self,omitempty"`
	ChatID    uint32      `json:"chatID,omitempty"`
	Profiles  bool        `json:"profiles,omitempty"`
	Slot      int         `json:"slot,omitempty"`
	Avatar    string      `json:"avatar,omitempty"`
	Capacity  int         `json:"capacity,omitempty"`
	Peers     []Member    `json:"peers,omitempty"`
	Type      string      `json:"type"`
	Code      string      `json:"code,omitempty"`
	SDP       string      `json:"sdp,omitempty"`
	Name      string      `json:"name,omitempty"`
	Muted     bool        `json:"muted,omitempty"`
	Invite    string      `json:"invite,omitempty"`
	Remember  bool        `json:"remember,omitempty"`
}

func Write(c *websocket.Conn, m Msg) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return wsjson.Write(ctx, c, m)
}
func Read(c *websocket.Conn, d time.Duration) (Msg, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	var m Msg
	err := wsjson.Read(ctx, c, &m)
	return m, err
}
