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
// Returns when both directions have finished.
// When one direction reaches EOF, it half-closes the output connection so the
// peer can drain in-flight data before the whole bridge tears down.
func Bridge(a, b net.Conn) {
	defer a.Close()
	defer b.Close()
	done := make(chan struct{}, 2)
	go func() {
		io.Copy(a, b)
		halfClose(a) // signal a's peer that writing is done
		done <- struct{}{}
	}()
	go func() {
		io.Copy(b, a)
		halfClose(b) // signal b's peer that writing is done
		done <- struct{}{}
	}()
	<-done
	<-done
}

// halfClose signals EOF on the write side of c without closing the read side.
// For TCP connections this sends a FIN; for other connection types (e.g. net.Pipe
// used in tests) it falls back to a full close, which unblocks any pending reads.
func halfClose(c net.Conn) {
	type writeCloser interface{ CloseWrite() error }
	if wc, ok := c.(writeCloser); ok {
		wc.CloseWrite()
	} else {
		c.Close()
	}
}
