package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"duo/internal/shared"
)

// On Windows this exercises the same DPAPI calls as the installed client.
func testHistory(t *testing.T) *historyStore {
	t.Helper()
	t.Setenv("DUO_TEST_CHAT_DIR", t.TempDir())
	t.Setenv("DUO_TEST_CHAT_KEY", shared.Token())
	s := localChatStore()
	s.dir = t.TempDir()
	return s
}

func TestHistoryRetentionAndIsolation(t *testing.T) {
	s := testHistory(t)
	a, b := shared.Pin([]byte("A")), shared.Pin([]byte("B"))
	for i := 0; i < 102; i++ {
		_, err := s.apply(a, shared.Msg{Type: "save", Name: "玩家", TeamCode: true, Self: i%2 == 0, Text: fmt.Sprintf("AstraVox-%03d", i)})
		if err != nil {
			t.Fatal(err)
		}
	}
	items, err := s.read(a)
	if err != nil || len(items) != 100 || items[0].Text != "AstraVox-002" || items[99].Text != "AstraVox-101" || !items[0].Self || !items[99].TeamCode || items[0].At <= 0 {
		t.Fatal("retention or metadata", err)
	}
	raw, err := os.ReadFile(s.path(a))
	if err != nil || bytes.Contains(raw, []byte("AstraVox-101")) {
		t.Fatal("cache not sealed", err)
	}
	if list, err := s.read(b); err != nil || len(list) != 0 {
		t.Fatal("wrong room")
	}
	if err = os.WriteFile(s.path(b), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.read(b); err == nil {
		t.Fatal("accepted swapped room")
	}
	if _, err = s.apply(b, shared.Msg{Type: "clear"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.read(a); err != nil {
		t.Fatal(err)
	}
	if _, err = s.apply(a, shared.Msg{Type: "clear"}); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(s.path(a)); !os.IsNotExist(err) {
		t.Fatal("file not removed")
	}
}

func TestHistoryFailurePreservesFile(t *testing.T) {
	s := testHistory(t)
	room := shared.Pin([]byte("room"))
	msg := shared.Msg{Type: "save", Name: "甲", Text: strings.Repeat("猫", 300)}
	if _, err := s.apply(room, msg); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(s.path(room))
	if err != nil {
		t.Fatal(err)
	}
	crypt := s.crypt
	s.crypt = func(data []byte, encrypt bool) ([]byte, error) {
		if encrypt {
			return nil, errors.New("unavailable")
		}
		return crypt(data, false)
	}
	if _, err := s.apply(room, msg); err == nil {
		t.Fatal("ignored encryption error")
	}
	after, err := os.ReadFile(s.path(room))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("lost existing history")
	}
	files, err := os.ReadDir(s.dir)
	if err != nil || len(files) != 1 {
		t.Fatal("unexpected temp file")
	}
	s.crypt = crypt
	msg.Text += "!"
	if _, err = s.apply(room, msg); err == nil {
		t.Fatal("accepted invalid message")
	}
	if err = os.WriteFile(s.path(room), []byte("bad data"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.read(room); err == nil {
		t.Fatal("corruption not detected")
	}
	if _, err = s.apply(room, shared.Msg{Type: "clear"}); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryCheckpointAfterClearAndOptOut(t *testing.T) {
	s := testHistory(t)
	room := shared.Pin([]byte("one"))
	m := shared.Msg{Type: "sync", Epoch: shared.Token(), Sender: deviceID(), Remember: true}
	for i := 1; i <= 105; i++ {
		m.Cursor = int64(i)
		m.Items = []shared.ChatItem{{At: 1770000000000, Cursor: m.Cursor, Name: "小北", Text: fmt.Sprint(i)}}
		if _, err := s.update(room, m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.update(room, m); err != nil {
		t.Fatal(err)
	}
	h, err := s.load(room)
	if err != nil || h.Cursor != 105 || len(h.Entries) != 100 || h.Entries[0].Text != "6" || h.Entries[99].Text != "105" {
		t.Fatal(err, h.Cursor, len(h.Entries))
	}
	if _, err = s.update(room, shared.Msg{Type: "clear"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.update(room, m); err != nil {
		t.Fatal(err)
	}
	h, err = s.load(room)
	if err != nil || len(h.Entries) != 0 || h.Cursor != 105 || h.Sender != m.Sender || h.Epoch != m.Epoch {
		t.Fatal("clear lost checkpoint", err)
	}
	m.Remember = false
	m.Cursor++
	m.Items[0].Cursor++
	if _, err = s.update(room, m); err != nil {
		t.Fatal(err)
	}
	h, err = s.load(room)
	if err != nil || len(h.Entries) != 0 || h.Cursor != 106 {
		t.Fatal("opt-out", err)
	}
	m.Epoch = shared.Token()
	m.Remember = true
	m.Cursor = 1
	m.Items[0].Cursor = 1
	if _, err = s.update(room, m); err != nil {
		t.Fatal(err)
	}
	h, err = s.load(room)
	if err != nil || len(h.Entries) != 1 || h.Cursor != 1 {
		t.Fatal("database generation change", err)
	}
}
