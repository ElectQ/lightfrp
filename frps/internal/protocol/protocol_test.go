package protocol_test

import (
	"bytes"
	"reflect"
	"testing"

	"lightfrp/frps/internal/protocol"
)

func TestRoundTrip(t *testing.T) {
	cases := []protocol.Message{
		protocol.AuthMsg{Token: "secret"},
		protocol.AuthMsg{Token: ""},
		protocol.AuthRespMsg{OK: true, DataPort: 7001, Msg: "ok"},
		protocol.AuthRespMsg{OK: false, DataPort: 0, Msg: "invalid token"},
		protocol.NewTunnelMsg{TunnelID: 1, RemotePort: 6000},
		protocol.NewTunnelMsg{TunnelID: 0xFFFFFFFF, RemotePort: 65535},
		protocol.HeartbeatMsg{},
		protocol.HeartbeatRespMsg{},
	}
	for _, msg := range cases {
		b, err := protocol.Encode(msg)
		if err != nil {
			t.Fatalf("Encode(%T): %v", msg, err)
		}
		got, err := protocol.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatalf("Decode(%T): %v", msg, err)
		}
		if !reflect.DeepEqual(msg, got) {
			t.Errorf("round-trip mismatch\n  got:  %+v\n  want: %+v", got, msg)
		}
	}
}

func TestBadMagic(t *testing.T) {
	bad := []byte{0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00}
	_, err := protocol.Decode(bytes.NewReader(bad))
	if err == nil {
		t.Fatal("expected error for bad magic, got nil")
	}
}

func TestTruncatedHeader(t *testing.T) {
	_, err := protocol.Decode(bytes.NewReader([]byte{0x4C, 0x46}))
	if err == nil {
		t.Fatal("expected error for truncated header")
	}
}

func TestTruncatedPayload(t *testing.T) {
	// Valid header claiming 10 bytes payload, but only 2 bytes follow
	b := []byte{0x4C, 0x46, 0x52, 0x50, 0x01, 0x00, 0x00, 0x00, 0x0A, 0x00, 0x03}
	_, err := protocol.Decode(bytes.NewReader(b))
	if err == nil {
		t.Fatal("expected error for truncated payload")
	}
}
