package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"duo/internal/shared"
	"github.com/coder/websocket"
)

// The WebView only gets display names. It cannot supply any local filesystem
// path. The authenticated signaling socket never carries file bytes.
type fileSession struct {
	mu         sync.Mutex
	ui, remote func(shared.Msg) error
	peers      map[string]string
	active     *transfer
	closed     bool
}
type transfer struct {
	session  *fileSession
	ctx      context.Context
	cancel   context.CancelFunc
	info     shared.FileSignal
	sending  bool
	nickname string
	inbox    chan shared.FileSignal
}

func newFileSession(ui, remote *websocket.Conn) *fileSession {
	return &fileSession{
		ui:     func(m shared.Msg) error { return shared.Write(ui, m) },
		remote: func(m shared.Msg) error { return shared.Write(remote, m) },
	}
}
func (s *fileSession) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.active != nil {
		s.active.cancel()
	}
}
func (s *fileSession) roster(m shared.Msg) {
	if !shared.ValidID(m.Code) || len(m.FilePeers) > 10 {
		return
	}
	users := map[string]string{}
	for _, p := range m.FilePeers {
		if !shared.ValidID(p.ID) || !shared.ValidChat(p.Name, true) || len([]rune(p.Name)) > 16 {
			return
		}
		if p.ID != m.Code {
			users[p.ID] = p.Name
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.peers = users
	if t := s.active; t != nil && users[t.info.Peer] == "" {
		t.cancel()
	}
	s.ui(shared.Msg{Type: "fileUsers", Code: m.Code, FilePeers: m.FilePeers})
}
func (s *fileSession) begin(f shared.FileSignal, sending bool) {
	ctx, cancel := context.WithCancel(context.Background())
	t := &transfer{s, ctx, cancel, f, sending, s.peers[f.Peer], make(chan shared.FileSignal, 6)}
	s.active = t
	go t.run()
}
func (s *fileSession) command(m shared.Msg) {
	if m.Code == "folder" {
		go showDownloads()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || m.File == nil {
		return
	}
	f := m.File
	if m.Code == "pick" {
		if s.active == nil && s.peers[f.Peer] != "" {
			s.begin(shared.FileSignal{ID: deviceID(), Peer: f.Peer}, true)
		}
		return
	}
	t := s.active
	if t == nil || t.info.ID != f.ID {
		return
	}
	switch m.Code {
	case "cancel":
		t.cancel()
	case "send", "accept", "reject":
		select {
		case t.inbox <- shared.FileSignal{Action: "local-" + m.Code}:
		default:
		}
	}
}
func (s *fileSession) signal(f shared.FileSignal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.peers[f.Peer] == "" {
		return
	}
	t := s.active
	if f.Action == "invite" {
		if t != nil {
			s.remote(shared.Msg{Type: "file", File: &shared.FileSignal{Peer: f.Peer, ID: f.ID, Action: "busy"}})
			return
		}
		s.begin(f, false)
		return
	}
	if t == nil || !t.matches(f) {
		return
	}
	if f.Action == "cancel" {
		t.cancel()
		return
	}
	select {
	case t.inbox <- f:
	default:
		t.cancel()
	}
}
func (t *transfer) matches(f shared.FileSignal) bool {
	return t.info.Peer == f.Peer && t.info.ID == f.ID
}
func (t *transfer) emit(action, sdp string) error {
	f := shared.FileSignal{Peer: t.info.Peer, ID: t.info.ID, Action: action, SDP: sdp}
	if action == "invite" {
		f.Filename = t.info.Filename
		f.Size = t.info.Size
	}
	if !f.Valid() {
		return errors.New("连接信息无效")
	}
	return t.session.remote(shared.Msg{Type: "file", File: &f})
}
func (t *transfer) status(code string, n int64, detail string) {
	f := t.info
	t.session.ui(shared.Msg{Type: "fileStatus", Code: code, File: &f, Name: t.nickname, Cursor: n, Text: detail, Self: t.sending})
}

var (
	errDeclined    = errors.New("对方已拒绝")
	errBusy        = errors.New("队友忙碌或已离线")
	errTimeout     = errors.New("等待超时，请重新发送")
	errNoLink      = errors.New("无法直连，请检查双方网络或 UDP 限制后重试")
	errInterrupted = errors.New("直连中断，请重新发送")
	errSave        = errors.New("无法保存，请检查下载目录权限和磁盘空间")
	errRead        = errors.New("无法读取文件或文件已变更")
	errVerify      = errors.New("文件校验失败，已取消保存")
)

func (t *transfer) wait(action string, d time.Duration) (string, error) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	for {
		select {
		case <-t.ctx.Done():
			return "", t.ctx.Err()
		case <-timer.C:
			return "", errTimeout
		case f := <-t.inbox:
			switch f.Action {
			case action:
				return f.SDP, nil
			case "reject", "local-reject":
				return "", errDeclined
			case "busy":
				return "", errBusy
			}
		}
	}
}
func (t *transfer) run() {
	defer t.cancel()
	err := t.handle()
	s := t.session
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active = nil
	if s.closed {
		return
	}
	if err == nil {
		t.status("done", t.info.Size, "")
		return
	}
	if errors.Is(err, context.Canceled) || t.ctx.Err() != nil {
		err = errors.New("已取消或队友离线")
	}
	if err == errDeclined && !t.sending {
		t.emit("reject", "")
		t.status("clear", 0, "")
		return
	}
	if err != errDeclined && err != errBusy && (!t.sending || t.info.Filename != "") {
		t.emit("cancel", "")
	}
	if err == errPickerCancel {
		t.status("clear", 0, "")
		return
	}
	t.status("failed", 0, err.Error())
}

var errPickerCancel = errors.New("已关闭文件选择")

func (t *transfer) handle() error {
	var src *os.File
	var dst *incomingFile
	if t.sending {
		t.status("picking", 0, "")
		path, err := chooseFile()
		if err != nil {
			return err
		}
		if t.ctx.Err() != nil {
			return t.ctx.Err()
		}
		name := filepath.Base(path)
		if !shared.SafeFilename(name) {
			return errors.New("文件名过长或包含不支持的字符")
		}
		src, err = os.Open(path)
		if err != nil {
			return errRead
		}
		defer src.Close()
		info, err := src.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return errRead
		}
		if info.Size() > shared.MaxFileSize {
			return errors.New("单个文件不能超过 2 GB")
		}
		t.info.Filename = name
		t.info.Size = info.Size()
		t.status("selected", 0, "")
		if _, err = t.wait("local-send", 5*time.Minute); err != nil {
			return err
		}
		if t.emit("invite", "") != nil {
			return errInterrupted
		}
		t.status("waiting", 0, "")
		if _, err = t.wait("accept", 65*time.Second); err != nil {
			return err
		}
	} else {
		t.status("incoming", 0, "")
		notifyChat(0)
		if _, err := t.wait("local-accept", 60*time.Second); err != nil {
			return err
		}
		var err error
		dst, err = newIncoming()
		if err != nil {
			return errSave
		}
		defer dst.cleanup()
		if t.emit("accept", "") != nil {
			return errInterrupted
		}
	}
	t.status("connecting", 0, "")
	return t.connect(src, dst, devMode && os.Getenv("DUO_TEST_PORT") != "")
}
