package shared

import (
	"strings"
	"testing"
)

func TestValidChat(t *testing.T) {
	for _, c := range []struct {
		text       string
		code, want bool
	}{
		{"", false, false}, {" \n  ", false, false}, {"\xff", false, false},
		{strings.Repeat("🐱", 300), false, true}, {strings.Repeat("好", 301), true, false},
		{"0123-AB", true, true}, {"x\ny", false, true}, {"x\ny", true, false},
		{"<svg onload=alert(1)>", false, true}, {"x\ty", true, false},
		{"x\u202ey", false, false}, {"x\u2069y", true, false}, {"x\u2028y", true, false},
	} {
		if ValidChat(c.text, c.code) != c.want {
			t.Errorf("unexpected validity for %q (code=%t)", c.text, c.code)
		}
	}
}
