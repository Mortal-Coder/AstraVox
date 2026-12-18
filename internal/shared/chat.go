package shared

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Messages are plain text. A team code is one copyable line.
func ValidChat(text string, code bool) bool {
	if text == "" || !utf8.ValidString(text) || strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > 300 {
		return false
	}
	for _, c := range text {
		if c == '\n' && !code {
			continue
		}
		if unicode.IsControl(c) || c == '\u2028' || c == '\u2029' || (c >= 0x202a && c <= 0x202e) || (c >= 0x2066 && c <= 0x2069) {
			return false
		}
	}
	return true
}
