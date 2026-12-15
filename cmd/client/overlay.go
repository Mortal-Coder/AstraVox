package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"sync/atomic"
)

type overlayFrame struct {
	width, height int
	pixels        []byte
	corner        string
}

var latestFrame atomic.Pointer[overlayFrame]

func overlayRequest(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" || r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Authorization") != "Bearer "+ticket {
		http.Error(w, "forbidden", 403)
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "frame too large", 413)
		return
	}
	var f *overlayFrame
	if len(data) > 0 {
		f = decodeFrame(data, r.Header.Get("X-Corner"))
		if f == nil {
			http.Error(w, "invalid overlay", 400)
			return
		}
	}
	latestFrame.Store(f)
	if !refreshOverlay() {
		http.Error(w, "overlay unavailable", 503)
		return
	}
	w.WriteHeader(204)
}

func decodeFrame(data []byte, corner string) *overlayFrame {
	switch corner {
	case "tl", "tr", "bl", "br":
	default:
		return nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 2048 || cfg.Height > 640 || cfg.Width*cfg.Height > 500000 {
		return nil
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	img := image.NewRGBA(src.Bounds())
	draw.Draw(img, img.Bounds(), src, image.Point{}, draw.Src)
	// UpdateLayeredWindow consumes premultiplied BGRA.
	b := img.Pix
	for i := 0; i < len(b); i += 4 {
		b[i], b[i+2] = b[i+2], b[i]
	}
	return &overlayFrame{cfg.Width, cfg.Height, b, corner}
}
