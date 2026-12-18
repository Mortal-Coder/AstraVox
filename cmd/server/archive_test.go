package main

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func testArchive(t *testing.T, dir, invite string) *archive {
	t.Helper()
	a, err := openArchive(dir, invite)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Close() })
	return a
}
func TestArchiveCommitRetryReopenAndRotation(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "星语 & Server #1", "chat-data")
	a := testArchive(t, dir, "room1")
	id, ok, err := a.add("a", "key", "玩家", "0009-ABC", true)
	if err != nil || !ok || id < 1 {
		t.Fatal(id, ok, err)
	}
	again, ok, err := a.add("a", "key", "昵称变化", "0009-ABC", true)
	if err != nil || ok || again != id {
		t.Fatal("duplicate commit", again, ok, err)
	}
	if _, _, err = a.add("a", "key", "玩家", "different", false); err == nil {
		t.Fatal("reused nonce with different payload")
	}
	if _, ok, err = a.add("b", "key", "玩家", "same nickname", false); err != nil || !ok {
		t.Fatal(err)
	}
	if err = a.db.Close(); err != nil {
		t.Fatal(err)
	}
	b := testArchive(t, dir, "room1")
	if b.epoch != a.epoch {
		t.Fatal("lost sync position on restart")
	}
	items, err := b.page(0, "a")
	if err != nil || len(items) != 2 || items[0].Text != "0009-ABC" || !items[0].TeamCode || !items[0].Self || items[0].Nonce != "key" || items[1].Self || items[1].Nonce != "" {
		t.Fatal(items, err)
	}
	items, err = b.page(id, "b")
	if err != nil || len(items) != 1 || items[0].Cursor <= id || !items[0].Self {
		t.Fatal(items, err)
	}
	b.db.Close()
	c := testArchive(t, dir, "room2")
	items, err = c.page(0, "a")
	if c.epoch == a.epoch || err != nil || len(items) != 0 {
		t.Fatal("history leaked after invitation rotation")
	}
}

func TestArchiveRetentionAndPagination(t *testing.T) {
	a := testArchive(t, t.TempDir(), "room1")
	tx, err := a.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	now := time.Now()
	for i := 0; i < 1006; i++ {
		_, err = tx.Exec("INSERT INTO messages(at,sender,nonce,name,body,team) VALUES(?,?,?,?,?,?)", now.UnixMilli(), "s", fmt.Sprint(i), "甲", "text", false)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = a.add("s", "last", "甲", "end", false); err != nil {
		t.Fatal(err)
	}
	var cursor int64
	count := 0
	for {
		page, err := a.page(cursor, "other")
		if err != nil || len(page) > 10 {
			t.Fatal(err, len(page))
		}
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			if row.Cursor <= cursor {
				t.Fatal("order", row)
			}
			cursor = row.Cursor
			count++
		}
	}
	if count != 1000 || cursor != 1007 {
		t.Fatal(count, cursor)
	}
	if _, err = a.db.Exec("UPDATE messages SET at=? WHERE id=?",
		now.Add(-7*24*time.Hour).UnixMilli(), cursor); err != nil {
		t.Fatal(err)
	}
	if page, err := a.page(cursor-1, "other"); err != nil || len(page) != 0 {
		t.Fatal("expired visible")
	}
	if err = prune(a.db, now); err != nil {
		t.Fatal(err)
	}
	if err = a.db.QueryRow("SELECT count(*) FROM messages").Scan(&count); err != nil || count != 999 {
		t.Fatal(count, err)
	}
}
