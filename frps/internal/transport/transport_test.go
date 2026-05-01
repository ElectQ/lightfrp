// frps/internal/transport/transport_test.go
package transport_test

import (
	"net"
	"testing"
	"time"

	"lightfrp/frps/internal/transport"
)

func TestBridgeBidirectional(t *testing.T) {
	a1, a2 := net.Pipe()
	b1, b2 := net.Pipe()
	defer a2.Close()
	defer b2.Close()

	done := make(chan struct{})
	go func() {
		transport.Bridge(a1, b1)
		close(done)
	}()

	go func() { a2.Write([]byte("ping")) }()
	b2.SetDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 4)
	n, err := b2.Read(buf)
	if err != nil || string(buf[:n]) != "ping" {
		t.Errorf("a→b: got %q err %v, want %q", buf[:n], err, "ping")
	}

	go func() { b2.Write([]byte("pong")) }()
	a2.SetDeadline(time.Now().Add(time.Second))
	buf2 := make([]byte, 4)
	n, err = a2.Read(buf2)
	if err != nil || string(buf2[:n]) != "pong" {
		t.Errorf("b→a: got %q err %v, want %q", buf2[:n], err, "pong")
	}

	a2.Close()
	b2.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("bridge did not exit after connections closed")
	}
}

func TestBridgeClosePropagates(t *testing.T) {
	a1, a2 := net.Pipe()
	b1, b2 := net.Pipe()

	done := make(chan struct{})
	go func() {
		transport.Bridge(a1, b1)
		close(done)
	}()

	a2.Close()
	b2.SetDeadline(time.Now().Add(time.Second))
	_, err := b2.Read(make([]byte, 1))
	if err == nil {
		t.Error("expected b2 read to fail after a2 closed")
	}

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Error("bridge did not exit after a2 close")
	}
}
