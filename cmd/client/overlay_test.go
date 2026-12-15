package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http/httptest"
	"testing"
)

func TestOverlayFrame(t *testing.T) {
	var data bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	img.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 128})
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	f := decodeFrame(data.Bytes(), "tr")
	if f == nil || !bytes.Equal(f.pixels, []byte{0, 0, 128, 128}) {
		t.Fatal(f)
	}
	if decodeFrame(data.Bytes(), "invalid") != nil || decodeFrame([]byte("x"), "tl") != nil {
		t.Fatal("invalid frame")
	}
	data.Reset()
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2049, 1))); err != nil {
		t.Fatal(err)
	}
	if decodeFrame(data.Bytes(), "tl") != nil {
		t.Fatal("size limit")
	}
	req := httptest.NewRequest("POST", "http://localhost/overlay", nil)
	w := httptest.NewRecorder()
	overlayRequest(w, req)
	if w.Code != 403 {
		t.Fatal("missing auth")
	}
}
