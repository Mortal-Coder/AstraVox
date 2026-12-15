package main

import (
	"duo/internal/shared"
	"github.com/coder/websocket"
	"strconv"
	"sync/atomic"
	"time"
)

// Only the local control socket handles these events. No desktop preferences
// or key identifiers are sent to the voice server.
var movedOverlay = make(chan string, 1)
var actions = make(chan string, 16)
var captionTag = "[Duo-" + shared.Token()[:8] + "]"
var trayOK atomic.Bool
var autoHide atomic.Bool
var trayText atomic.Value

func action(s string) {
	select {
	case actions <- s:
	default:
	}
}

var allowedKeys = map[string]uintptr{
	"F6": 0x75, "F7": 0x76, "F8": 0x77, "F9": 0x78, "F10": 0x79,
	"Mouse4": 5, "Mouse5": 6, "Middle": 4, "RCtrl": 0xA3, "Caps": 0x14,
	"V": 0x56, "T": 0x54, "C": 0x43,
}

type press struct {
	key         uintptr
	generation  string
	armed, down bool
	last        time.Time
}

func (p *press) configure(name, id string) {
	*p = press{key: allowedKeys[name], generation: id}
}

// Require a fresh edge, including on reconnect, key changes and wakeup.
func (p *press) poll(now time.Time, held bool) (shared.Msg, bool) {
	if p.key == 0 {
		return shared.Msg{}, false
	}
	if !p.armed {
		p.armed = !held
		return shared.Msg{}, false
	}
	if held == p.down && (!held || now.Sub(p.last) < 120*time.Millisecond) {
		return shared.Msg{}, false
	}
	p.down = held
	p.last = now
	kind := "up"
	if held {
		kind = "down"
	}
	return shared.Msg{Type: kind, Code: p.generation, Name: strconv.FormatInt(now.UnixMilli(), 10)}, true
}
func desktopEvents(ws *websocket.Conn, done <-chan struct{}, config <-chan shared.Msg) {
	var p, duck press
	var ticker *time.Ticker
	var ticks <-chan time.Time
	defer func() {
		if ticker != nil {
			ticker.Stop()
		}
	}()
	for {
		var event shared.Msg
		select {
		case <-done:
			return
		case m := <-config:
			if ticker != nil {
				ticker.Stop()
				ticks = nil
			}
			target := &p
			if m.Type == "duck" {
				target = &duck
			}
			target.configure(m.Name, m.Code)
			if target.key != 0 {
				target.poll(time.Now(), pressed(target.key))
			}
			if p.key != 0 || duck.key != 0 {
				ticker = time.NewTicker(12 * time.Millisecond)
				ticks = ticker.C
			}
			continue
		case <-ticks:
			for _, k := range []*press{&p, &duck} {
				if k.key == 0 {
					continue
				}
				ev, changed := k.poll(time.Now(), pressed(k.key))
				if !changed {
					continue
				}
				if k == &duck {
					ev.Type = "duck" + ev.Type
				}
				if shared.Write(ws, ev) != nil {
					ws.CloseNow()
					return
				}
			}
			continue
		case position := <-movedOverlay:
			event.Type = "overlayMoved"
			event.Code = position
		case cmd := <-actions:
			event.Type = cmd
		}
		if shared.Write(ws, event) != nil {
			ws.CloseNow()
			return
		}
	}
}
