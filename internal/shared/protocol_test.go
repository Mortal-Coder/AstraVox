package shared

import (
	"strings"
	"testing"
)

func TestInvite(t *testing.T) {
	i := Invite{Addr: "192.0.2.1:48320", Pin: Pin([]byte("certificate")), Secret: Token()}
	if got, e := Parse(" " + i.String() + "\r\n"); e != nil || got != i {
		t.Fatal("round trip")
	}
	for _, s := range []string{"", "duo1", i.String() + "/", strings.Replace(i.String(), i.Addr, "example.org:443", 1), strings.Replace(i.String(), i.Addr, "0.0.0.0:80", 1), strings.Replace(i.String(), "48320", "0", 1), i.String()[:80], strings.Replace(i.String(), i.Secret, "bad", 1)} {
		if _, e := Parse(s); e == nil {
			t.Error("accepted malformed invite")
		}
	}
}
