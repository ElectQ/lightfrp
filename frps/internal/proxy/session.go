package proxy

import (
	"context"
	"fmt"
	"net"
	"sync/atomic"
	"time"

	"lightfrp/frps/internal/auth"
	"lightfrp/frps/internal/config"
	"lightfrp/frps/internal/log"
	"lightfrp/frps/internal/protocol"
	"lightfrp/frps/internal/transport"
)

const (
	authTimeout      = 10 * time.Second
	heartbeatTimeout = 60 * time.Second
	dataConnTimeout  = 10 * time.Second
)

type ControlSession struct {
	conn    net.Conn
	auth    auth.Authenticator
	cfg     *config.ServerConfig
	pending *PendingMap
	nextID  atomic.Uint32
}

func NewControlSession(conn net.Conn, a auth.Authenticator, cfg *config.ServerConfig, pending *PendingMap) *ControlSession {
	return &ControlSession{conn: conn, auth: a, cfg: cfg, pending: pending}
}

func (cs *ControlSession) Run(ctx context.Context) {
	defer cs.conn.Close()

	// Auth phase
	cs.conn.SetDeadline(time.Now().Add(authTimeout))
	msg, err := protocol.Decode(cs.conn)
	if err != nil {
		log.Debug("auth read error", "err", err)
		return
	}
	cs.conn.SetDeadline(time.Time{})

	authMsg, ok := msg.(protocol.AuthMsg)
	if !ok {
		log.Warn("expected Auth message, got unexpected type")
		return
	}

	if err := cs.auth.Verify(authMsg.Token); err != nil {
		b, _ := protocol.Encode(protocol.AuthRespMsg{OK: false, DataPort: 0, Msg: err.Error()})
		cs.conn.Write(b)
		log.Warn("auth rejected", "err", err)
		return
	}

	dataPort := uint16(cs.cfg.DataPort)
	b, _ := protocol.Encode(protocol.AuthRespMsg{OK: true, DataPort: dataPort, Msg: "ok"})
	if _, err := cs.conn.Write(b); err != nil {
		return
	}
	log.Info("frpc authenticated", "remote", cs.conn.RemoteAddr())

	// Start user listeners for each tunnel
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for _, t := range cs.cfg.Tunnels {
		go cs.runUserListener(ctx, t)
	}

	// Heartbeat loop
	cs.conn.SetDeadline(time.Now().Add(heartbeatTimeout))
	for {
		msg, err := protocol.Decode(cs.conn)
		if err != nil {
			log.Debug("control read error", "err", err)
			return
		}
		// Renew the deadline on every successful read, not just heartbeats.
		cs.conn.SetDeadline(time.Now().Add(heartbeatTimeout))
		switch msg.(type) {
		case protocol.HeartbeatMsg:
			b, _ := protocol.Encode(protocol.HeartbeatRespMsg{})
			if _, err := cs.conn.Write(b); err != nil {
				return
			}
		default:
			log.Debug("unexpected message in control loop", "type", msg)
		}
	}
}

func (cs *ControlSession) runUserListener(ctx context.Context, t config.TunnelConfig) {
	ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", t.RemotePort))
	if err != nil {
		log.Error("failed to listen on remote port", "port", t.RemotePort, "err", err)
		return
	}
	defer ln.Close()
	log.Info("tunnel listening", "name", t.Name, "port", t.RemotePort)

	go func() {
		<-ctx.Done()
		ln.Close()
	}()

	for {
		userConn, err := ln.Accept()
		if err != nil {
			return
		}
		go cs.handleUserConn(userConn, t)
	}
}

func (cs *ControlSession) handleUserConn(userConn net.Conn, t config.TunnelConfig) {
	id := cs.nextID.Add(1)
	ch := cs.pending.Register(id)

	b, err := protocol.Encode(protocol.NewTunnelMsg{TunnelID: id, RemotePort: uint16(t.RemotePort)})
	if err != nil {
		userConn.Close()
		return
	}
	if _, err := cs.conn.Write(b); err != nil {
		userConn.Close()
		cs.pending.Delete(id)
		return
	}

	select {
	case dataConn := <-ch:
		if dataConn == nil {
			userConn.Close()
			return
		}
		log.Debug("bridging tunnel", "name", t.Name, "id", id)
		transport.Bridge(userConn, dataConn)
	case <-time.After(dataConnTimeout):
		log.Warn("timeout waiting for frpc data connection", "id", id)
		cs.pending.Delete(id)
		userConn.Close()
	}
}
