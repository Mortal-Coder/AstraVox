package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"duo/internal/shared"
	"golang.org/x/time/rate"
	_ "modernc.org/sqlite"
)

const (
	retention   = 7 * 24 * time.Hour
	maxMessages = 1000
	pageSize    = 10
)

type archive struct {
	db        *sql.DB
	epoch     string
	mu        sync.Mutex
	changed   chan struct{}
	slots     chan struct{}
	bandwidth *rate.Limiter
}

// One installation serves one invitation. Never expose an old invitation's
// backlog after a change to the credential, certificate or address.
func openArchive(dir, invite string) (*archive, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(filepath.Join(dir, "chat.db"))
	if err != nil {
		return nil, err
	}
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: path}).String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	ok := false
	defer func() {
		if !ok {
			db.Close()
		}
	}()
	_, err = db.Exec(`
 PRAGMA busy_timeout=2500;
 PRAGMA secure_delete=ON;
 PRAGMA cache_size=-512;
 CREATE TABLE IF NOT EXISTS identity (id INTEGER PRIMARY KEY CHECK(id=1), room TEXT NOT NULL, epoch TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS messages(
 id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL,
 sender TEXT NOT NULL, nonce TEXT NOT NULL, name TEXT NOT NULL,
 body TEXT NOT NULL, team INTEGER NOT NULL, UNIQUE(sender,nonce));`)
	if err != nil {
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	room := shared.Pin([]byte("chat-room/" + invite))
	var epoch string
	err = tx.QueryRow("SELECT epoch FROM identity WHERE room=?", room).Scan(&epoch)
	if errors.Is(err, sql.ErrNoRows) {
		epoch = shared.Token()
		if _, err = tx.Exec("DELETE FROM messages"); err != nil {
			return nil, err
		}
		_, err = tx.Exec("INSERT OR REPLACE INTO identity VALUES(1,?,?)", room, epoch)
	}
	if err != nil {
		return nil, err
	}
	if err = prune(tx, time.Now()); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	ok = true
	return &archive{db: db, epoch: epoch, changed: make(chan struct{}), slots: make(chan struct{}, 10), bandwidth: rate.NewLimiter(32<<10, 32<<10)}, nil
}

type executor interface {
	Exec(string, ...any) (sql.Result, error)
}

func prune(db executor, now time.Time) error {
	_, err := db.Exec(`DELETE FROM messages WHERE at<=? OR id<=
 (SELECT id FROM messages ORDER BY id DESC LIMIT 1 OFFSET ?)`, now.Add(-retention).UnixMilli(), maxMessages)
	return err
}

func (a *archive) maintain(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if prune(a.db, now) != nil {
				log.Print("清理过期聊天记录失败")
			}
		}
	}
}

// Nonce is scoped to one device in one room. A retry after a lost receipt
// returns the same ID, without sending a second copy to older clients.
func (a *archive) add(sender, nonce, name, text string, team bool) (id int64, fresh bool, err error) {
	tx, err := a.db.Begin()
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()
	now := time.Now()
	res, err := tx.Exec(`INSERT INTO messages(at,sender,nonce,name,body,team)
 VALUES(?,?,?,?,?,?) ON CONFLICT(sender,nonce) DO NOTHING`, now.UnixMilli(), sender, nonce, name, text, team)
	if err != nil {
		return 0, false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, false, err
	}
	if n == 0 {
		err = tx.QueryRow("SELECT id FROM messages WHERE sender=? AND nonce=? AND body=? AND team=?", sender, nonce, text, team).Scan(&id)
		return id, false, err
	}
	if id, err = res.LastInsertId(); err != nil {
		return 0, false, err
	}
	if err = prune(tx, now); err != nil {
		return 0, false, err
	}
	if err = tx.Commit(); err != nil {
		return 0, false, err
	}
	a.mu.Lock()
	close(a.changed)
	a.changed = make(chan struct{})
	a.mu.Unlock()
	return id, true, nil
}

func (a *archive) page(after int64, sender string) ([]shared.ChatItem, error) {
	rows, err := a.db.Query(`SELECT id,at,name,body,team,sender=?,CASE WHEN sender=? THEN nonce ELSE '' END
 FROM messages WHERE id>? AND at>? ORDER BY id LIMIT ?`, sender, sender, after, time.Now().Add(-retention).UnixMilli(), pageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	batch := make([]shared.ChatItem, 0, pageSize)
	for rows.Next() {
		var m shared.ChatItem
		if err = rows.Scan(&m.Cursor, &m.At, &m.Name, &m.Text, &m.TeamCode, &m.Self, &m.Nonce); err != nil {
			return nil, err
		}
		if !shared.ValidChat(m.Text, m.TeamCode) || !validNickname(m.Name) {
			return nil, fmt.Errorf("invalid stored message")
		}
		batch = append(batch, m)
	}
	return batch, rows.Err()
}
