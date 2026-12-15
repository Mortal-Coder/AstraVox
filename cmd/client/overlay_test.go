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

func TestOverlayPosition(t *testing.T) {
	for _, invalid := range []string{"", "custom", "-1,5", "5,10001", "5", "1,2,3", "5,", "0.5,0", "1234,x"} {
		if _, ok := overlayPosition(invalid); ok {
			t.Fatal("invalid coordinate", invalid)
		}
	}
	b := travel{min: point{-1920, -50}, span: point{1800, 1000}}
	if b.origin("tl") != (point{-1904, -34}) || b.origin("br") != (point{-136, 934}) {
		t.Fatal("corner fallback")
	}
	if b.relative(point{-3000, 1200}) != "0,10000" {
		t.Fatal("offscreen drag")
	}
	if b.origin("5000,5000") != (point{-1020, 450}) {
		t.Fatal("center")
	}
	for _, size := range []point{{0, 0}, {1, 1}, {1920, 1080}, {7680, 4320}} {
		b.span = size
		for x := int32(0); x <= size[0]; x++ {
			p := point{b.min[0] + x, b.min[1] + size[1]/3}
			if b.origin(b.relative(p)) != p {
				t.Fatal(size, p)
			}
		}
	}
}

func TestOverlayHit(t *testing.T) {
	f := &overlayFrame{width: 3, height: 2, pixels: make([]byte, 24)}
	f.pixels[3] = 1
	f.pixels[23] = 255
	for _, pt := range []point{{-1, 1}, {0, -1}, {3, 0}, {0, 2}, {1, 0}, {0, 1}, {1, 1}} {
		if f.hit(pt) {
			t.Fatal("outside or transparent", pt)
		}
	}
	if !f.hit(point{0, 0}) || !f.hit(point{2, 1}) || (*overlayFrame)(nil).hit(point{}) {
		t.Fatal("visible edges or missing frame")
	}
}
