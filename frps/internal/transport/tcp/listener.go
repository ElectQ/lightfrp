// frps/internal/transport/tcp/listener.go
package tcp

import (
	"context"
	"net"

	"lightfrp/frps/internal/transport"
)

type TCPListener struct{ inner *net.TCPListener }

var _ transport.Listener = (*TCPListener)(nil)

func NewListener(addr string) (*TCPListener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	return &TCPListener{inner: ln.(*net.TCPListener)}, nil
}

func (l *TCPListener) Accept(ctx context.Context) (net.Conn, error) {
	type result struct {
		conn net.Conn
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		conn, err := l.inner.Accept()
		ch <- result{conn, err}
	}()
	select {
	case <-ctx.Done():
		l.inner.Close()
		return nil, ctx.Err()
	case r := <-ch:
		return r.conn, r.err
	}
}

func (l *TCPListener) Close() error   { return l.inner.Close() }
func (l *TCPListener) Addr() net.Addr { return l.inner.Addr() }
