package main

import (
	"context"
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

type historyFile struct {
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
	f, err := os.Open(s.path(room))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxHistoryBytes+1))
	if err != nil || len(data) > maxHistoryBytes {
		return nil, badHistory
	}
	raw, err := s.crypt(data, false)
	if err != nil {
		return nil, err
	}
	var h historyFile
	if json.Unmarshal(raw, &h) != nil || h.Room != room || len(h.Entries) > historyLimit {
		return nil, badHistory
	}
	for _, m := range h.Entries {
		if !m.valid() {
			return nil, badHistory
		}
	}
	return h.Entries, nil
}

// Only sealed bytes are ever written, including during replacement.
func (s *historyStore) save(room string, entries []chatEntry) error {
	raw, err := json.Marshal(historyFile{room, entries})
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
	Type       string      `json:"type"`
	Generation uint32      `json:"generation"`
	Entries    []chatEntry `json:"entries,omitempty"`
	Failed     bool        `json:"failed,omitempty"`
}

func (s *historyStore) apply(room string, m shared.Msg) ([]chatEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if room == "" || s.dir == "" || s.crypt == nil {
		return nil, badHistory
	}
	if m.Type == "clear" {
		err := os.Remove(s.path(room))
		if os.IsNotExist(err) {
			err = nil
		}
		return nil, err
	}
	entries, err := s.read(room)
	if err != nil || m.Type == "load" {
		return entries, err
	}
	entry := chatEntry{m.Name, m.Text, m.Self, m.TeamCode, time.Now().UnixMilli()}
	if m.Type != "save" || !entry.valid() {
		return nil, badHistory
	}
	entries = append(entries, entry)
	if len(entries) > historyLimit {
		entries = entries[len(entries)-historyLimit:]
	}
	return nil, s.save(room, entries)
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
		entries, err := s.apply(room, m)
		if m.Type == "save" && err == nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err = wsjson.Write(ctx, ws, historyReply{m.Type, generation, entries, err != nil})
		cancel()
		if err != nil {
			return
		}
	}
}
