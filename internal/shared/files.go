package shared

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxFileSize int64 = 2 << 30

// IDs last for one text connection. Never send the durable history device ID.
type FilePeer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Only these fields cross the signaling server. Peer is the destination on
// input and is replaced by the authenticated connection ID before forwarding.
type FileSignal struct {
	Action   string `json:"action"`
	ID       string `json:"id"`
	Peer     string `json:"peer"`
	Filename string `json:"filename,omitempty"`
	Size     int64  `json:"size,omitempty"`
	SDP      string `json:"sdp,omitempty"`
}

func SafeFilename(name string) bool {
	if !utf8.ValidString(name) || len(name) == 0 || len(name) > 240 || strings.TrimSpace(name) != name || strings.HasSuffix(name, ".") || strings.ContainsAny(name, "/\\:*\"?<>|") {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return false
		}
	}
	stem, _, _ := strings.Cut(name, ".")
	stem = strings.ToUpper(strings.TrimSpace(stem))
	switch stem {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return false
	}
	if strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT") {
		digit := stem[3:]
		if utf8.RuneCountInString(digit) == 1 && strings.Contains("0123456789¹²³", digit) {
			return false
		}
	}
	return true
}

func (f FileSignal) Valid() bool {
	if !ValidID(f.ID) || !ValidID(f.Peer) {
		return false
	}
	switch f.Action {
	case "invite":
		return f.SDP == "" && SafeFilename(f.Filename) && f.Size >= 0 && f.Size <= MaxFileSize
	case "offer", "answer":
		// The file PeerConnection has exactly one data-only media section.
		return f.Filename == "" && f.Size == 0 && len(f.SDP) <= 12000 && strings.HasPrefix(f.SDP, "v=0\r\n") && strings.Count(f.SDP, "\nm=") == 1 && strings.Contains(f.SDP, "\nm=application ") && strings.Contains(f.SDP, "webrtc-datachannel")
	case "accept", "reject", "cancel", "busy":
		return f.Filename == "" && f.Size == 0 && f.SDP == ""
	}
	return false
}
