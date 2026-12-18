package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"duo/internal/shared"
	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const historyLimit = 100
const maxHistoryBytes = 512 << 10

type chatEntry struct {
	Name     string `json:"name"`
	Text     string `json:"text"`
	Self     bool   `json:"self,omitempty"`
	TeamCode bool   `json:"teamCode,omitempty"`
	At       int64  `json:"at"`
}

func (m chatEntry) valid() bool {
	return m.At > 0 && m.At < 8640000000000000 && len(m.Name) > 0 && utf8.RuneCountInString(m.Name) <= 16 &&
		strings.IndexFunc(m.Name, unicode.IsControl) < 0 && shared.ValidChat(m.Text, m.TeamCode)
}

type checkpoint struct {
	Epoch  string `json:"epoch,omitempty"`
	Cursor int64  `json:"cursor,omitempty"`
	Sender string `json:"sender,omitempty"`
}

func deviceID() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }

type historyFile struct {
	checkpoint
	Room    string      `json:"room"`
	Entries []chatEntry `json:"entries"`
}
type historyStore struct {
	dir   string
	crypt func([]byte, bool) ([]byte, error)
	mu    sync.Mutex
}

var badHistory = errors.New("invalid local chat history")

func (s *historyStore) path(room string) string { return filepath.Join(s.dir, room+".bin") }

func (s *historyStore) read(room string) ([]chatEntry, error) {
	h, err := s.load(room)
	return h.Entries, err
}
func (s *historyStore) load(room string) (historyFile, error) {
	f, err := os.Open(s.path(room))
	if os.IsNotExist(err) {
		return historyFile{Room: room}, nil
	}
	if err != nil {
		return historyFile{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxHistoryBytes+1))
	if err != nil || len(data) > maxHistoryBytes {
		return historyFile{}, badHistory
	}
	raw, err := s.crypt(data, false)
	if err != nil {
		return historyFile{}, err
	}
	var h historyFile
	if json.Unmarshal(raw, &h) != nil || h.Room != room || len(h.Entries) > historyLimit {
		return historyFile{}, badHistory
	}
	for _, m := range h.Entries {
		if !m.valid() {
			return historyFile{}, badHistory
		}
	}
	return h, nil
}

// Only sealed bytes are ever written, including during replacement.
func (s *historyStore) save(h historyFile) error {
	room := h.Room
	raw, err := json.Marshal(h)
	if err != nil {
		return err
	}
	data, err := s.crypt(raw, true)
	if err != nil {
		return err
	}
	if len(data) == 0 || len(data) > maxHistoryBytes {
		return badHistory
	}
	if err = os.MkdirAll(s.dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, ".chat-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), s.path(room))
}

type historyReply struct {
	checkpoint
	Type       string      `json:"type"`
	Generation uint32      `json:"generation"`
	Entries    []chatEntry `json:"entries,omitempty"`
	Failed     bool        `json:"failed,omitempty"`
}

func (s *historyStore) apply(room string, m shared.Msg) ([]chatEntry, error) {
	h, err := s.update(room, m)
	return h.Entries, err
}

func (s *historyStore) update(room string, m shared.Msg) (historyFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var empty historyFile
	if room == "" || s.dir == "" || s.crypt == nil {
		return empty, badHistory
	}
	h, err := s.load(room)
	if m.Type == "clear" {
		// Keep a tombstone so reconnecting does not import deleted messages.
		if err == nil && h.Epoch != "" {
			h.Entries = nil
			return h, s.save(h)
		}
		err = os.Remove(s.path(room))
		if os.IsNotExist(err) {
			err = nil
		}
		return empty, err
	}
	if err != nil {
		return empty, err
	}
	switch m.Type {
	case "load":
		if !shared.ValidID(h.Sender) {
			h.Sender = deviceID()
		}
		return h, nil
	case "sync":
		if len(m.Epoch) != 43 || !shared.ValidID(m.Sender) || m.Cursor < 0 || len(m.Items) > 10 {
			return empty, badHistory
		}
		if m.Epoch != h.Epoch {
			h.Cursor = 0
			h.Epoch = m.Epoch
		}
		h.Sender = m.Sender
		if m.Cursor < h.Cursor && m.Code != "begin" {
			return empty, nil
		}
		for _, item := range m.Items {
			if item.Cursor <= h.Cursor {
				continue
			}
			entry := chatEntry{item.Name, item.Text, item.Self, item.TeamCode, item.At}
			if !entry.valid() || item.Cursor > m.Cursor {
				return empty, badHistory
			}
			if m.Remember {
				h.Entries = append(h.Entries, entry)
			}
			h.Cursor = item.Cursor
		}
		h.Cursor = m.Cursor
	case "save":
		entry := chatEntry{m.Name, m.Text, m.Self, m.TeamCode, time.Now().UnixMilli()}
		if !entry.valid() {
			return empty, badHistory
		}
		h.Entries = append(h.Entries, entry)
	default:
		return empty, badHistory
	}
	if len(h.Entries) > historyLimit {
		h.Entries = h.Entries[len(h.Entries)-historyLimit:]
	}
	return empty, s.save(h)
}

// Local authenticated socket, independent of the server, voice and hotkeys.
// Process commands in order so that a late save cannot undo a subsequent clear.
func (s *historyStore) serve(ws *websocket.Conn) {
	var generation uint32
	var room string
	for {
		var m shared.Msg
		if err := wsjson.Read(context.Background(), ws, &m); err != nil {
			return
		}
		if m.Type == "load" {
			generation = m.ChatID
			inv, err := shared.Parse(m.Invite)
			room = ""
			if err == nil {
				room = shared.Pin([]byte("AstraVox/chat/v1/" + inv.String()))
			}
		}
		if m.ChatID != generation || generation == 0 {
			continue
		}
		h, err := s.update(room, m)
		if (m.Type == "sync" || m.Type == "save") && err == nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err = wsjson.Write(ctx, ws, historyReply{checkpoint: h.checkpoint, Type: m.Type, Generation: generation, Entries: h.Entries, Failed: err != nil})
		cancel()
		if err != nil {
			return
		}
	}
}
