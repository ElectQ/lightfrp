package proxy

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"lightfrp/frps/internal/auth"
	"lightfrp/frps/internal/config"
	"lightfrp/frps/internal/log"
	"lightfrp/frps/internal/transport"
)

// PendingMap matches tunnel_id → channel that delivers the frpc data connection.
type PendingMap struct{ m sync.Map }

func (p *PendingMap) Register(id uint32) chan net.Conn {
	ch := make(chan net.Conn, 1)
	p.m.Store(id, ch)
	return ch
}

func (p *PendingMap) Deliver(id uint32, conn net.Conn) bool {
	val, ok := p.m.LoadAndDelete(id)
	if !ok {
		return false
	}
	val.(chan net.Conn) <- conn
	return true
}

func (p *PendingMap) Delete(id uint32) {
	p.m.Delete(id)
}

// Server manages control and data listeners.
type Server struct {
	cfg     *config.ServerConfig
	auth    auth.Authenticator
	ctrlLn  transport.Listener
	dataLn  net.Listener
	pending PendingMap
}

func NewServer(cfg *config.ServerConfig, a auth.Authenticator, ctrlLn transport.Listener, dataLn net.Listener) *Server {
	return &Server{cfg: cfg, auth: a, ctrlLn: ctrlLn, dataLn: dataLn}
}

func (s *Server) Run(ctx context.Context) error {
	go s.runDataListener()
	defer s.dataLn.Close()
	for {
		conn, err := s.ctrlLn.Accept(ctx)
		if err != nil {
			return fmt.Errorf("control accept: %w", err)
		}
		sess := NewControlSession(conn, s.auth, s.cfg, &s.pending)
		go sess.Run(ctx)
	}
}

func (s *Server) runDataListener() {
	for {
		conn, err := s.dataLn.Accept()
		if err != nil {
			return
		}
		go s.handleDataConn(conn)
	}
}

func (s *Server) handleDataConn(conn net.Conn) {
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	var buf [4]byte
	if _, err := io.ReadFull(conn, buf[:]); err != nil {
		conn.Close()
		return
	}
	conn.SetDeadline(time.Time{})
	id := binary.BigEndian.Uint32(buf[:])
	if !s.pending.Deliver(id, conn) {
		log.Warn("data conn arrived for unknown tunnel_id", "id", id)
		conn.Close()
	}
}
