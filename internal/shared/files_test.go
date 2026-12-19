package shared

import (
	"strings"
	"testing"
)

func TestFileEnvelope(t *testing.T) {
	for _, name := range []string{"", "../private", "a/b", `C:\temp\x`, "file.txt:stream", "..", "name.", "name ", "CON.txt", "COM1.txt", "Lpt²", "AUX", "a\u202Eexe.abc", "safe\n.exe", strings.Repeat("a", 241)} {
		if SafeFilename(name) {
			t.Errorf("accepted %q", name)
		}
	}
	f := FileSignal{ID: strings.Repeat("1", 32), Peer: strings.Repeat("2", 32), Action: "invite", Size: MaxFileSize, Filename: "队友 01.zip"}
	if !f.Valid() {
		t.Fatal("valid file invitation rejected")
	}
	f.Size++
	if f.Valid() {
		t.Fatal("oversized file")
	}
	f.Size = -1
	if f.Valid() {
		t.Fatal("negative length")
	}
	f.Size = 10
	f.SDP = "unwanted"
	if f.Valid() {
		t.Fatal("mixed invitation and signaling")
	}
	f = FileSignal{ID: f.ID, Peer: f.Peer, Action: "offer", SDP: "v=0\r\nm=application 9 UDP/DTLS/SCTP webrtc-datachannel\r\nm=audio 9 RTP/AVP 0\r\n"}
	if f.Valid() {
		t.Fatal("mixed media")
	}
}
