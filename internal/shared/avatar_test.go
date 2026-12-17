package shared

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"strings"
	"testing"
)

func TestAvatar(t *testing.T) {
	thumb := func(w int) string {
		var b bytes.Buffer
		if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, 96)), nil); err != nil {
			t.Fatal(err)
		}
		return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
	}
	for _, value := range []string{"", "cat0", "cat3", "cat4", thumb(96)} {
		if !ValidAvatar(value) {
			t.Fatal("rejected thumbnail")
		}
	}
	for _, value := range []string{"cat5", "https://example.org", "data:image/svg+xml,x", "data:image/jpeg;base64,AAAA", thumb(95), thumb(96) + strings.Repeat("A", 8192)} {
		if ValidAvatar(value) {
			t.Fatal("invalid thumbnail")
		}
	}
}
