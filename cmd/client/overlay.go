package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
)

type overlayFrame struct {
	width, height int
	pixels        []byte
	corner        string
}

var latestFrame atomic.Pointer[overlayFrame]

// Mirror layered-window hit testing when checking a queued mouse-down.
func (f *overlayFrame) hit(offset point) bool {
	if f == nil {
		return false
	}
	x, y := int(offset[0]), int(offset[1])
	return x >= 0 && x < f.width && y >= 0 && y < f.height && f.pixels[4*(y*f.width+x)+3] != 0
}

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
	if _, ok := overlayPosition(corner); !ok {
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
	return &overlayFrame{width: cfg.Width, height: cfg.Height, pixels: b, corner: corner}
}

// Coordinates are basis points of the available travel, not absolute pixels.
// A window at the right/bottom edge stays visible as its contents resize.
type point = [2]int32
type travel struct{ min, span point }

func overlayPosition(value string) (point, bool) {
	switch value {
	case "tl":
		return point{}, true
	case "tr":
		return point{10000, 0}, true
	case "bl":
		return point{0, 10000}, true
	case "br":
		return point{10000, 10000}, true
	}
	x, y, ok := strings.Cut(value, ",")
	if !ok {
		return point{}, false
	}
	var pos point
	for i, s := range []string{x, y} {
		n, e := strconv.ParseUint(s, 10, 16)
		if e != nil || n > 10000 {
			return point{}, false
		}
		pos[i] = int32(n)
	}
	return pos, true
}
func (b travel) origin(value string) point {
	pos, _ := overlayPosition(value)
	for i, n := range pos {
		offset := (b.span[i]*n + 5000) / 10000
		if !strings.Contains(value, ",") {
			margin := min(int32(16), b.span[i]/2)
			if n == 0 {
				offset = margin
			} else {
				offset -= margin
			}
		}
		pos[i] = b.min[i] + offset
	}
	return pos
}
func (b travel) clamp(pt point) point {
	for i := range pt {
		pt[i] = b.min[i] + min(b.span[i], max(0, pt[i]-b.min[i]))
	}
	return pt
}
func (b travel) relative(pt point) string {
	pt = b.clamp(pt)
	for i := range pt {
		pt[i] = ((pt[i]-b.min[i])*10000 + b.span[i]/2) / max(1, b.span[i])
	}
	return strconv.Itoa(int(pt[0])) + "," + strconv.Itoa(int(pt[1]))
}
