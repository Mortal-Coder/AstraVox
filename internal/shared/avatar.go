package shared

import (
	"bytes"
	"encoding/base64"
	"image/jpeg"
	"strings"
)

// Only fixed-size thumbnails and local preset identifiers can cross the room.
func ValidAvatar(s string) bool {
	switch s {
	case "", "cat0", "cat1", "cat2", "cat3", "cat4":
		return true
	}
	raw, ok := strings.CutPrefix(s, "data:image/jpeg;base64,")
	if !ok || len(s) > 8192 {
		return false
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || base64.StdEncoding.EncodeToString(b) != raw {
		return false
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width != 96 || cfg.Height != 96 {
		return false
	}
	_, err = jpeg.Decode(bytes.NewReader(b))
	return err == nil
}
