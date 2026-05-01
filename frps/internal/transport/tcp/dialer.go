// frps/internal/transport/tcp/dialer.go
package tcp

import (
	"context"
	"net"

	"lightfrp/frps/internal/transport"
)

type TCPDialer struct{}

var _ transport.Dialer = (*TCPDialer)(nil)

func NewDialer() *TCPDialer { return &TCPDialer{} }

func (d *TCPDialer) Dial(ctx context.Context, addr string) (net.Conn, error) {
	var nd net.Dialer
	return nd.DialContext(ctx, "tcp", addr)
}
