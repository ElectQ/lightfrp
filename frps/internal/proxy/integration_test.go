// frps/internal/proxy/integration_test.go
package proxy_test

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"lightfrp/frps/internal/auth"
	"lightfrp/frps/internal/config"
	"lightfrp/frps/internal/protocol"
	"lightfrp/frps/internal/proxy"
	"lightfrp/frps/internal/transport/tcp"
)

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	return port
}

func TestEndToEnd(t *testing.T) {
	// Start frps on random ports
	ctrlLn, err := tcp.NewListener("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dataLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	userPort := freePort(t)

	cfg := &config.ServerConfig{
		Token:    "secret",
		DataPort: dataLn.Addr().(*net.TCPAddr).Port,
		Tunnels:  []config.TunnelConfig{{Name: "test", RemotePort: userPort}},
	}
	a := auth.NewTokenAuth("secret")
	srv := proxy.NewServer(cfg, a, ctrlLn, dataLn)
	go srv.Run(t.Context())

	time.Sleep(50 * time.Millisecond)

	// Mock frpc: connect control channel, authenticate
	ctrlConn, err := net.Dial("tcp", ctrlLn.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer ctrlConn.Close()

	b, _ := protocol.Encode(protocol.AuthMsg{Token: "secret"})
	ctrlConn.Write(b)
	ctrlConn.SetDeadline(time.Now().Add(2 * time.Second))
	msg, err := protocol.Decode(ctrlConn)
	if err != nil {
		t.Fatalf("auth resp: %v", err)
	}
	resp := msg.(protocol.AuthRespMsg)
	if !resp.OK {
		t.Fatalf("auth failed: %s", resp.Msg)
	}
	dataAddr := fmt.Sprintf("127.0.0.1:%d", resp.DataPort)

	// Mock frpc: goroutine handles NewTunnel by opening data conn that echoes back
	go func() {
		for {
			ctrlConn.SetDeadline(time.Now().Add(5 * time.Second))
			msg, err := protocol.Decode(ctrlConn)
			if err != nil {
				return
			}
			nt, ok := msg.(protocol.NewTunnelMsg)
			if !ok {
				continue
			}
			go func(tunnelID uint32) {
				dataConn, err := net.Dial("tcp", dataAddr)
				if err != nil {
					return
				}
				var id [4]byte
				binary.BigEndian.PutUint32(id[:], tunnelID)
				dataConn.Write(id[:])
				// Echo: copy data to itself
				io.Copy(dataConn, dataConn)
			}(nt.TunnelID)
		}
	}()

	time.Sleep(100 * time.Millisecond) // let tunnel listener start

	// User connects to the remote port and sends data
	userConn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", userPort))
	if err != nil {
		t.Fatalf("user dial: %v", err)
	}
	defer userConn.Close()

	payload := []byte("hello lightfrp")
	userConn.Write(payload)
	userConn.SetDeadline(time.Now().Add(3 * time.Second))
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(userConn, got); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(got) != string(payload) {
		t.Errorf("echo mismatch: got %q, want %q", got, payload)
	}
}
