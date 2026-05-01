// frps/internal/transport/transport.go
package transport

import (
	"context"
	"io"
	"net"
)

type Listener interface {
	Accept(ctx context.Context) (net.Conn, error)
	Close() error
	Addr() net.Addr
}

type Dialer interface {
	Dial(ctx context.Context, addr string) (net.Conn, error)
}

// Bridge copies data between a and b in both directions.
// Returns when either connection is closed or errors.
func Bridge(a, b net.Conn) {
	defer a.Close()
	defer b.Close()
	done := make(chan struct{}, 2)
	go func() { io.Copy(a, b); done <- struct{}{} }()
	go func() { io.Copy(b, a); done <- struct{}{} }()
	<-done
}
