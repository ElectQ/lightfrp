package proxy_test

import (
	"context"
	"net"
	"testing"
	"time"

	"lightfrp/frps/internal/auth"
	"lightfrp/frps/internal/config"
	"lightfrp/frps/internal/protocol"
	"lightfrp/frps/internal/proxy"
)

func handshake(t *testing.T, clientConn net.Conn, token string) protocol.AuthRespMsg {
	t.Helper()
	b, err := protocol.Encode(protocol.AuthMsg{Token: token})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clientConn.Write(b); err != nil {
		t.Fatal(err)
	}
	clientConn.SetDeadline(time.Now().Add(2 * time.Second))
	msg, err := protocol.Decode(clientConn)
	if err != nil {
		t.Fatalf("decode AuthResp: %v", err)
	}
	resp, ok := msg.(protocol.AuthRespMsg)
	if !ok {
		t.Fatalf("expected AuthRespMsg, got %T", msg)
	}
	return resp
}

func TestSessionAuthSuccess(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	cfg := &config.ServerConfig{Token: "secret", DataPort: 7001}
	a := auth.NewTokenAuth("secret")
	pending := &proxy.PendingMap{}
	sess := proxy.NewControlSession(serverConn, a, cfg, pending)
	go sess.Run(context.Background())

	resp := handshake(t, clientConn, "secret")
	if !resp.OK {
		t.Errorf("expected auth success, got: %s", resp.Msg)
	}
	if resp.DataPort != 7001 {
		t.Errorf("expected DataPort 7001, got %d", resp.DataPort)
	}
}

func TestSessionAuthFailure(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	cfg := &config.ServerConfig{Token: "secret", DataPort: 7001}
	a := auth.NewTokenAuth("secret")
	pending := &proxy.PendingMap{}
	sess := proxy.NewControlSession(serverConn, a, cfg, pending)
	go sess.Run(context.Background())

	resp := handshake(t, clientConn, "wrong")
	if resp.OK {
		t.Error("expected auth failure, got success")
	}

	// Connection must be closed after auth failure
	clientConn.SetDeadline(time.Now().Add(time.Second))
	_, err := protocol.Decode(clientConn)
	if err == nil {
		t.Error("expected connection closed after auth failure, but Decode succeeded")
	}
}

func TestSessionHeartbeat(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	cfg := &config.ServerConfig{Token: "secret", DataPort: 7001}
	a := auth.NewTokenAuth("secret")
	pending := &proxy.PendingMap{}
	sess := proxy.NewControlSession(serverConn, a, cfg, pending)
	go sess.Run(context.Background())

	handshake(t, clientConn, "secret")

	// Send a Heartbeat, expect HeartbeatResp
	b, _ := protocol.Encode(protocol.HeartbeatMsg{})
	clientConn.Write(b)

	clientConn.SetDeadline(time.Now().Add(2 * time.Second))
	msg, err := protocol.Decode(clientConn)
	if err != nil {
		t.Fatalf("decode HeartbeatResp: %v", err)
	}
	if _, ok := msg.(protocol.HeartbeatRespMsg); !ok {
		t.Errorf("expected HeartbeatRespMsg, got %T", msg)
	}
}
