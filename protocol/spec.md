# lightfrp Wire Protocol Specification

Version: 0.1.0 (MVP)

## Frame Format

All messages use a fixed header followed by a variable-length payload.
All multi-byte integers are big-endian.

```
┌─────────────────┬──────────┬─────────────────┬────────────────────┐
│   Magic  (4B)   │ Type (1B)│  Length  (4B)   │   Payload  (N B)   │
│  0x4C465250     │          │                 │                    │
└─────────────────┴──────────┴─────────────────┴────────────────────┘
```

- **Magic**: `0x4C465250` (ASCII "LFRP") — rejects accidental connections
- **Type**: message type byte (see table below)
- **Length**: byte length of Payload (0 = empty payload)
- **Payload**: type-specific content

## String Encoding

All strings in payloads are length-prefixed:
```
[2B uint16 length][UTF-8 bytes]
```

## Message Types

| Type       | Value  | Direction | Description                        |
|------------|--------|-----------|------------------------------------|
| Auth       | `0x01` | C → S     | Client authentication              |
| AuthResp   | `0x02` | S → C     | Authentication result              |
| NewTunnel  | `0x03` | S → C     | Notify client to open data channel |
| Heartbeat  | `0x04` | C ↔ S     | Keep-alive ping                    |
| HeartbeatResp | `0x05` | S → C  | Keep-alive pong                    |

## Payload Definitions

### Auth (0x01)
```
[token: string]
```

### AuthResp (0x02)
```
[ok: uint8 (0=false, 1=true)][data_port: uint16][msg: string]
```
`data_port` is the port frpc must connect to when opening data channels.
When `ok=0`, `data_port` is 0 and must be ignored.

### NewTunnel (0x03)
```
[tunnel_id: uint32][remote_port: uint16]
```

### Heartbeat (0x04)
Empty payload (Length = 0).

### HeartbeatResp (0x05)
Empty payload (Length = 0).

## Data Channel Handshake

When frpc receives a NewTunnel message, it opens a separate TCP connection
to frps and sends exactly 4 bytes — the tunnel_id (big-endian uint32).
After that, the connection carries raw byte-stream data with no further framing.

## Connection Sequence

```
frpc                              frps
 │                                  │
 │── TCP connect (control port) ───▶│
 │── Auth(token) ──────────────────▶│
 │◀─ AuthResp(ok=true) ─────────────│
 │                                  │
 │        [heartbeat loop every 30s]│
 │── Heartbeat ────────────────────▶│
 │◀─ HeartbeatResp ─────────────────│
 │                                  │
 │          [user connects to frps] │
 │◀─ NewTunnel(id=1, port=6000) ────│
 │                                  │
 │── TCP connect (data port) ──────▶│  sends tunnel_id (4 bytes)
 │── TCP connect (local service) ──▶│  (local, not to frps)
 │        [bridge: raw byte relay]  │
```

## Timeout Policy

- frps disconnects a client if no Heartbeat received within 60 seconds
- frpc reconnects if no HeartbeatResp received within 60 seconds
- Auth must complete within 10 seconds of TCP connection
