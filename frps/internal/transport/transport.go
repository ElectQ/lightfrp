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
// Returns when both directions have finished (or either connection errors).
// When one direction reaches EOF we close only that half of the connection so
// the peer can still drain any in-flight data before the whole bridge tears down.
func Bridge(a, b net.Conn) {
	defer a.Close()
	defer b.Close()
	done := make(chan struct{}, 2)
	go func() {
		io.Copy(a, b)
		// Signal the remote end that we are done writing in this direction.
		if tc, ok := a.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		io.Copy(b, a)
		if tc, ok := b.(*net.TCPConn); ok {
			tc.CloseWrite()
		}
		done <- struct{}{}
	}()
	// Wait for both directions to finish.
	<-done
	<-done
}
