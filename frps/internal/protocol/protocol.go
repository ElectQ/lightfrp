package protocol

import (
	"encoding/binary"
	"fmt"
	"io"
)

const magic = uint32(0x4C465250) // "LFRP"

type MsgType uint8

const (
	TypeAuth          MsgType = 0x01
	TypeAuthResp      MsgType = 0x02
	TypeNewTunnel     MsgType = 0x03
	TypeHeartbeat     MsgType = 0x04
	TypeHeartbeatResp MsgType = 0x05
)

type Message interface{ msgType() MsgType }

type AuthMsg struct{ Token string }
type AuthRespMsg struct {
	OK       bool
	DataPort uint16
	Msg      string
}
type NewTunnelMsg struct {
	TunnelID   uint32
	RemotePort uint16
}
type HeartbeatMsg struct{}
type HeartbeatRespMsg struct{}

func (AuthMsg) msgType() MsgType          { return TypeAuth }
func (AuthRespMsg) msgType() MsgType      { return TypeAuthResp }
func (NewTunnelMsg) msgType() MsgType     { return TypeNewTunnel }
func (HeartbeatMsg) msgType() MsgType     { return TypeHeartbeat }
func (HeartbeatRespMsg) msgType() MsgType { return TypeHeartbeatResp }

func Encode(msg Message) ([]byte, error) {
	payload, err := encodePayload(msg)
	if err != nil {
		return nil, err
	}
	buf := make([]byte, 9+len(payload))
	binary.BigEndian.PutUint32(buf[0:4], magic)
	buf[4] = byte(msg.msgType())
	binary.BigEndian.PutUint32(buf[5:9], uint32(len(payload)))
	copy(buf[9:], payload)
	return buf, nil
}

func Decode(r io.Reader) (Message, error) {
	hdr := make([]byte, 9)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	if binary.BigEndian.Uint32(hdr[0:4]) != magic {
		return nil, fmt.Errorf("invalid magic bytes")
	}
	t := MsgType(hdr[4])
	length := binary.BigEndian.Uint32(hdr[5:9])
	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(r, payload); err != nil {
			return nil, fmt.Errorf("read payload: %w", err)
		}
	}
	return decodePayload(t, payload)
}

func encodeStr(s string) []byte {
	b := make([]byte, 2+len(s))
	binary.BigEndian.PutUint16(b[0:2], uint16(len(s)))
	copy(b[2:], s)
	return b
}

func decodeStr(data []byte, off int) (string, int, error) {
	if off+2 > len(data) {
		return "", 0, fmt.Errorf("truncated string length at offset %d", off)
	}
	n := int(binary.BigEndian.Uint16(data[off : off+2]))
	off += 2
	if off+n > len(data) {
		return "", 0, fmt.Errorf("truncated string body: need %d bytes", n)
	}
	return string(data[off : off+n]), off + n, nil
}

func encodePayload(msg Message) ([]byte, error) {
	switch m := msg.(type) {
	case AuthMsg:
		return encodeStr(m.Token), nil
	case AuthRespMsg:
		ok := byte(0)
		if m.OK {
			ok = 1
		}
		b := []byte{ok, 0, 0}
		binary.BigEndian.PutUint16(b[1:3], m.DataPort)
		return append(b, encodeStr(m.Msg)...), nil
	case NewTunnelMsg:
		b := make([]byte, 6)
		binary.BigEndian.PutUint32(b[0:4], m.TunnelID)
		binary.BigEndian.PutUint16(b[4:6], m.RemotePort)
		return b, nil
	case HeartbeatMsg, HeartbeatRespMsg:
		return nil, nil
	default:
		return nil, fmt.Errorf("unknown message type %T", msg)
	}
}

func decodePayload(t MsgType, data []byte) (Message, error) {
	switch t {
	case TypeAuth:
		token, _, err := decodeStr(data, 0)
		if err != nil {
			return nil, err
		}
		return AuthMsg{Token: token}, nil
	case TypeAuthResp:
		if len(data) < 3 {
			return nil, fmt.Errorf("AuthResp payload too short: %d bytes", len(data))
		}
		ok := data[0] == 1
		dataPort := binary.BigEndian.Uint16(data[1:3])
		msg, _, err := decodeStr(data, 3)
		if err != nil {
			return nil, err
		}
		return AuthRespMsg{OK: ok, DataPort: dataPort, Msg: msg}, nil
	case TypeNewTunnel:
		if len(data) < 6 {
			return nil, fmt.Errorf("NewTunnel payload too short: %d bytes", len(data))
		}
		return NewTunnelMsg{
			TunnelID:   binary.BigEndian.Uint32(data[0:4]),
			RemotePort: binary.BigEndian.Uint16(data[4:6]),
		}, nil
	case TypeHeartbeat:
		return HeartbeatMsg{}, nil
	case TypeHeartbeatResp:
		return HeartbeatRespMsg{}, nil
	default:
		return nil, fmt.Errorf("unknown message type: 0x%02x", t)
	}
}
