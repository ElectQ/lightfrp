# lightfrp Design Specification

Date: 2026-05-01  
Status: Approved  
Scope: MVP — TCP reverse proxy with token auth, TOML config, basic logging

## Overview

lightfrp is a lightweight, modular FRP (Fast Reverse Proxy) alternative.
The server (frps) is written in Go; the client (frpc) is written in Zig.
frpc compiles to a single static binary for Linux (musl, compatible with kernel 3.x+),
Windows, and macOS from a single source tree.

MVP goal: TCP reverse proxy with token authentication, TOML configuration, and structured logging.

---

## Key Design Decisions

| Decision | Choice | Rationale |
|----------|--------|-----------|
| Control protocol | Custom binary frames | Zero dependencies, suits Zig, minimal size |
| Data channel | Per-connection new TCP dial | Simplest, debuggable; pool can be added in v2 |
| Zig version | 0.14.x | Current stable; avoid future migration cost |
| Repo layout | Monorepo | Protocol changes stay in sync; single CI |
| Concurrency model | Goroutine-per-conn (Go) + Thread-per-tunnel (Zig) | Zig async unstable in 0.14; both models are clear |

---

## Project Structure

```
lightfrp/
├── frps/                          # Go server
│   ├── cmd/frps/main.go           # Entry: flag parse + dependency injection only
│   ├── internal/
│   │   ├── config/                # TOML load and validation
│   │   ├── protocol/              # Frame encode/decode (pure functions, no I/O)
│   │   ├── auth/                  # Authenticator interface + token implementation
│   │   ├── transport/
│   │   │   ├── transport.go       # Listener / Dialer interfaces
│   │   │   └── tcp/               # TCP concrete implementations
│   │   ├── proxy/                 # Control session logic + bridge
│   │   └── log/                   # slog adapter
│   ├── go.mod
│   └── Makefile
│
├── frpc/                          # Zig client
│   ├── src/
│   │   ├── main.zig               # Entry: load config, start control loop
│   │   ├── config.zig             # TOML parser (hand-written, zero deps)
│   │   ├── protocol.zig           # Frame encode/decode (mirrors frps/protocol)
│   │   ├── auth.zig               # Token send logic
│   │   ├── transport.zig          # Conn abstraction over std.net.Stream
│   │   ├── control.zig            # Control channel: connect, heartbeat, dispatch
│   │   ├── tunnel.zig             # Per-tunnel bridge thread pair
│   │   └── log.zig                # Stderr logger with level filter
│   └── build.zig                  # Cross-platform build script
│
├── protocol/
│   └── spec.md                    # Wire protocol human-readable spec
│
└── docs/
    └── superpowers/specs/
        └── 2026-05-01-lightfrp-design.md
```

---

## Wire Protocol

See `protocol/spec.md` for the full specification.

Summary:
- Fixed 9-byte header: Magic(4) + Type(1) + Length(4)
- Magic = `0x4C465250` ("LFRP")
- 5 message types: Auth, AuthResp, NewTunnel, Heartbeat, HeartbeatResp
- AuthResp carries `data_port` so frpc knows where to dial for data channels
- Data channels use raw byte relay after a 4-byte tunnel_id handshake

---

## frps Module Design (Go)

### config
```go
type ServerConfig struct {
    BindAddr  string         // default "0.0.0.0:7000"
    Token     string
    LogLevel  string         // "debug"|"info"|"warn"|"error"
    Tunnels   []TunnelConfig
}
type TunnelConfig struct {
    Name       string
    RemotePort int
}
```
Loads from TOML; validates required fields; returns typed errors.

### protocol
- `Encode(msg Message) ([]byte, error)` — pure function, no I/O
- `Decode(r io.Reader) (Message, error)` — reads exactly one frame
- No global state; fully unit-testable without network

### auth
```go
type Authenticator interface { Verify(token string) error }
type TokenAuth struct{ expected string }
```
main.go injects the implementation; proxy only uses the interface.

### transport
```go
// transport/transport.go
type Listener interface {
    Accept(ctx context.Context) (net.Conn, error)
    Close() error
    Addr() net.Addr
}
type Dialer interface {
    Dial(ctx context.Context, addr string) (net.Conn, error)
}
```
`transport/tcp/` provides the concrete TCP implementation.
`proxy` imports only the interface, never `transport/tcp` directly.
Future protocols (QUIC, WebSocket) add a new subdirectory; proxy is untouched.

### proxy
- `ControlSession`: one instance per connected frpc client
- Owns the tunnel registry for that client
- On NewTunnel: listens on RemotePort, sends NewTunnel frame, waits for frpc data dial, pairs connections, calls `transport.Bridge`
- `transport.Bridge(a, b net.Conn)`: bidirectional `io.Copy`; either side closing cancels the other

### log
Thin wrapper around `log/slog`. Level set from config at startup. All output to stderr.

---

## frpc Module Design (Zig)

### config.zig
Hand-written TOML parser supporting string, int, and array-of-table.
Zero external dependencies. Parses into `ClientConfig` struct with validation.

### transport.zig
```zig
pub const Conn = struct {
    stream: std.net.Stream,
    pub fn read(self: *Conn, buf: []u8) !usize
    pub fn write(self: *Conn, buf: []const u8) !usize
    pub fn close(self: *Conn) void
};
```
`control.zig` and `tunnel.zig` only use `transport.Conn`; never call TCP APIs directly.

### control.zig — Main thread loop
```
connectWithRetry()    exponential backoff: 5s → 10s → 20s → 40s → 60s max
  └─ sendAuth()
       ├─ AuthResp.ok=false → log error, exit(1)   (wrong token: don't retry)
       └─ AuthResp.ok=true  → runControlLoop()
            ├─ spawnHeartbeatThread()               (sends Heartbeat every 30s)
            ├─ recv NewTunnel  → Thread.spawn(tunnel.handle)
            ├─ recv HeartbeatResp → update atomic last_pong timestamp
            └─ 60s no pong detected → close, reconnect
```

### tunnel.zig — Per-tunnel bridge
On NewTunnel message:
1. Connect to frps data port; send tunnel_id (4 bytes)
2. Connect to local service address
3. Spawn two threads: `copyLoop(remote→local)` and `copyLoop(local→remote)`
4. Both threads check `g_cancel` atomic flag each iteration
5. Either EOF or cancel flag → close both sides, threads exit

### Cancel propagation
```zig
var g_cancel = std.atomic.Value(bool).init(false);
```
Set to `true` when control channel disconnects. All tunnel threads detect and exit.
Reset to `false` before reconnect attempt. All tunnel threads joined before reset.

---

## Build System

### frpc/build.zig — Cross-compilation targets
```zig
// Linux x86_64  — musl static, Linux 3.x compatible
.{ .cpu_arch = .x86_64,  .os_tag = .linux,   .abi = .musl }
// Linux arm64   — musl static
.{ .cpu_arch = .aarch64, .os_tag = .linux,   .abi = .musl }
// Windows x86_64
.{ .cpu_arch = .x86_64,  .os_tag = .windows, .abi = .gnu  }
// macOS x86_64 and arm64
.{ .cpu_arch = .x86_64,  .os_tag = .macos }
.{ .cpu_arch = .aarch64, .os_tag = .macos }
```

Linux musl settings:
- `exe.root_module.link_libc = false` — no system libc
- `exe.root_module.strip = true` — remove debug symbols for minimal size
- Only uses syscalls available in Linux 3.x: `connect`, `clone`, `read`, `write`, `poll`, `epoll`
- No `io_uring` (requires Linux 5.1+)

### frps/Makefile
```makefile
build:    go build -o bin/frps ./cmd/frps
test:     go test ./internal/...
lint:     go vet ./...
release:
	GOOS=linux  GOARCH=amd64 go build -o bin/frps-linux-amd64  ./cmd/frps
	GOOS=linux  GOARCH=arm64 go build -o bin/frps-linux-arm64  ./cmd/frps
	GOOS=darwin GOARCH=arm64 go build -o bin/frps-darwin-arm64 ./cmd/frps
```

---

## Configuration Format

### frps.toml
```toml
bind_addr = "0.0.0.0:7000"
data_port = 7001          # frpc dials this port for data channels (default 7001)
token     = "change-me"
log_level = "info"

[[tunnel]]
name        = "ssh"
remote_port = 6000

[[tunnel]]
name        = "web"
remote_port = 8080
```

### frpc.toml
```toml
server_addr = "1.2.3.4:7000"
token       = "change-me"
log_level   = "info"

[reconnect]
base_delay_s = 5    # default 5
max_delay_s  = 60   # default 60

[[tunnel]]
name        = "ssh"
local_addr  = "127.0.0.1:22"
remote_port = 6000

[[tunnel]]
name        = "web"
local_addr  = "127.0.0.1:8080"
remote_port = 8080
```

`name` is for log readability only; frps does not route by name in MVP.

---

## Error Handling Strategy

| Scenario | frps behavior | frpc behavior |
|----------|--------------|---------------|
| Control connect fail | — | Exponential backoff retry |
| Wrong token | Send AuthResp{ok:false}, disconnect | exit(1), no retry |
| Control channel drops (mid-session) | Clean up all tunnels for that client | Set cancel flag, join tunnel threads, reconnect |
| Tunnel bridge error | Close both sides, log debug | Thread exits cleanly; control unaffected |
| Heartbeat timeout (60s) | Disconnect client | Detect no pong, reconnect |
| Local service unreachable | — | Close data conn, log warn; next NewTunnel retried |
| RemotePort already bound | Log error, skip that tunnel | Not affected |

Core principle: **tunnel errors are isolated; only control channel failure triggers global reconnect.**

---

## Testing Strategy

### Unit tests (no network required)

| Module | What is tested |
|--------|---------------|
| `protocol` (Go) | Encode→Decode round-trip for all 5 types; zero-length payload; max-length string |
| `auth` (Go) | Correct token passes; empty token rejected; wrong token rejected |
| `config` (Go) | Valid TOML parses; missing required field errors; defaults applied |
| `protocol.zig` | Same round-trip tests using Zig `test` blocks |
| `config.zig` | TOML parse correctness and validation |

### Integration tests

```
frps (random port) + mock frpc + local echo server
  → external client connects to frps remote_port
  → data flows through bridge to echo server
  → response matches
```

Go side: `net.Pipe()` for in-process testing; no port conflicts.
`TestMain` starts real frps goroutine and a lightweight mock frpc goroutine.

Zig side: `zig build test` runs all `test` blocks. Network-dependent tests use
loopback connections spawned within the test itself.
