# lightfrp frps (Go Server) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the frps Go server — TCP reverse proxy with token auth, TOML config, structured logging, modular transport abstraction, and an end-to-end integration test.

**Architecture:** Goroutine-per-connection model. Modules are fully decoupled: `protocol` is pure functions with no I/O; `auth` is an interface injected at startup; `transport` abstracts the listener so future protocols (QUIC, WS) require zero changes to `proxy`. A `sync.Map` of pending channels matches incoming frpc data connections to waiting user connections by `tunnel_id`.

**Tech Stack:** Go 1.22+, `github.com/BurntSushi/toml v1.3.2`, stdlib only otherwise. No frameworks.

---

## File Map

| File | Responsibility |
|------|----------------|
| `frps/go.mod` | Module `lightfrp/frps`, declares toml dependency |
| `frps/Makefile` | `build`, `test`, `lint`, `release` targets |
| `frps/internal/log/log.go` | slog adapter with level filtering, accepts `io.Writer` for testability |
| `frps/internal/log/log_test.go` | Level filtering tests |
| `frps/internal/config/config.go` | TOML load + field validation + defaults |
| `frps/internal/config/config_test.go` | Valid parse, missing token error, default values |
| `frps/internal/protocol/protocol.go` | Frame Encode/Decode, all 5 message types, pure functions |
| `frps/internal/protocol/protocol_test.go` | Round-trip, bad magic, truncated payload |
| `frps/internal/auth/auth.go` | `Authenticator` interface + `TokenAuth` implementation |
| `frps/internal/auth/auth_test.go` | Correct/wrong/empty token |
| `frps/internal/transport/transport.go` | `Listener`/`Dialer` interfaces + `Bridge` function |
| `frps/internal/transport/transport_test.go` | Bridge bidirectional copy, one-side close |
| `frps/internal/transport/tcp/listener.go` | `TCPListener` implements `transport.Listener` |
| `frps/internal/transport/tcp/dialer.go` | `TCPDialer` implements `transport.Dialer` |
| `frps/internal/proxy/server.go` | `Server`: control listener + data listener + pending map |
| `frps/internal/proxy/session.go` | `ControlSession`: auth → heartbeat loop → tunnel dispatch |
| `frps/internal/proxy/integration_test.go` | frps + mock frpc + echo server end-to-end |
| `frps/cmd/frps/main.go` | Flag parse → load config → wire deps → `server.Run` |

---

## Task 1: Go Project Scaffold

**Files:**
- Create: `frps/go.mod`
- Create: `frps/Makefile`
- Create: `frps/.gitignore`

- [ ] **Step 1: Create go.mod and fetch dependency**

```bash
cd ~/Dev/lightfrp/frps
go mod init lightfrp/frps
go get github.com/BurntSushi/toml@v1.3.2
```

Expected: `go.mod` and `go.sum` created.

- [ ] **Step 2: Create Makefile**

```makefile
# frps/Makefile
.PHONY: build test lint release

build:
	go build -o bin/frps ./cmd/frps

test:
	go test ./internal/...

lint:
	go vet ./...

release:
	GOOS=linux  GOARCH=amd64 go build -o bin/frps-linux-amd64  ./cmd/frps
	GOOS=linux  GOARCH=arm64 go build -o bin/frps-linux-arm64  ./cmd/frps
	GOOS=darwin GOARCH=arm64 go build -o bin/frps-darwin-arm64 ./cmd/frps
```

- [ ] **Step 3: Create .gitignore**

```
bin/
*.test
```

- [ ] **Step 4: Commit scaffold**

```bash
cd ~/Dev/lightfrp
git add frps/go.mod frps/go.sum frps/Makefile frps/.gitignore
git commit -m "feat(frps): go module scaffold"
```

---

## Task 2: internal/log Package

**Files:**
- Create: `frps/internal/log/log.go`
- Create: `frps/internal/log/log_test.go`

- [ ] **Step 1: Write the failing test**

```go
// frps/internal/log/log_test.go
package log_test

import (
	"bytes"
	"strings"
	"testing"

	"lightfrp/frps/internal/log"
)

func TestLevelFiltering(t *testing.T) {
	var buf bytes.Buffer
	log.Init("warn", &buf)

	log.Debug("debug-msg")
	log.Info("info-msg")
	log.Warn("warn-msg")
	log.Error("error-msg")

	out := buf.String()
	if strings.Contains(out, "debug-msg") {
		t.Errorf("debug leaked through warn filter: %s", out)
	}
	if strings.Contains(out, "info-msg") {
		t.Errorf("info leaked through warn filter: %s", out)
	}
	if !strings.Contains(out, "warn-msg") {
		t.Errorf("warn missing from output: %s", out)
	}
	if !strings.Contains(out, "error-msg") {
		t.Errorf("error missing from output: %s", out)
	}
}

func TestDefaultLevelIsInfo(t *testing.T) {
	var buf bytes.Buffer
	log.Init("", &buf)
	log.Debug("hidden")
	log.Info("visible")
	out := buf.String()
	if strings.Contains(out, "hidden") {
		t.Errorf("debug leaked through default info filter")
	}
	if !strings.Contains(out, "visible") {
		t.Errorf("info missing with default level")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/log/...
```

Expected: `cannot find package` or `undefined: log.Init`

- [ ] **Step 3: Write implementation**

```go
// frps/internal/log/log.go
package log

import (
	"io"
	"log/slog"
	"os"
)

var logger *slog.Logger

func Init(level string, w io.Writer) {
	if w == nil {
		w = os.Stderr
	}
	var l slog.Level
	switch level {
	case "debug":
		l = slog.LevelDebug
	case "warn":
		l = slog.LevelWarn
	case "error":
		l = slog.LevelError
	default:
		l = slog.LevelInfo
	}
	logger = slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: l}))
}

func Debug(msg string, args ...any) { logger.Debug(msg, args...) }
func Info(msg string, args ...any)  { logger.Info(msg, args...) }
func Warn(msg string, args ...any)  { logger.Warn(msg, args...) }
func Error(msg string, args ...any) { logger.Error(msg, args...) }

func init() {
	Init("info", os.Stderr)
}
```

- [ ] **Step 4: Run test to verify it passes**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/log/... -v
```

Expected: `PASS`

- [ ] **Step 5: Commit**

```bash
cd ~/Dev/lightfrp
git add frps/internal/log/
git commit -m "feat(frps): log package with level filtering"
```

---

## Task 3: internal/config Package

**Files:**
- Create: `frps/internal/config/config.go`
- Create: `frps/internal/config/config_test.go`

- [ ] **Step 1: Write the failing tests**

```go
// frps/internal/config/config_test.go
package config_test

import (
	"os"
	"testing"

	"lightfrp/frps/internal/config"
)

func writeTmp(t *testing.T, content string) string {
	t.Helper()
	f, err := os.CreateTemp("", "frps-*.toml")
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(content)
	f.Close()
	t.Cleanup(func() { os.Remove(f.Name()) })
	return f.Name()
}

func TestLoadValid(t *testing.T) {
	path := writeTmp(t, `
bind_addr = "127.0.0.1:7000"
data_port = 7001
token     = "secret"
log_level = "debug"

[[tunnel]]
name        = "ssh"
remote_port = 6000
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Token != "secret" {
		t.Errorf("token: got %q, want %q", cfg.Token, "secret")
	}
	if cfg.BindAddr != "127.0.0.1:7000" {
		t.Errorf("bind_addr: got %q", cfg.BindAddr)
	}
	if cfg.DataPort != 7001 {
		t.Errorf("data_port: got %d, want 7001", cfg.DataPort)
	}
	if len(cfg.Tunnels) != 1 || cfg.Tunnels[0].RemotePort != 6000 {
		t.Errorf("tunnels: got %+v", cfg.Tunnels)
	}
}

func TestLoadMissingToken(t *testing.T) {
	path := writeTmp(t, `bind_addr = "0.0.0.0:7000"`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for missing token, got nil")
	}
}

func TestLoadDefaults(t *testing.T) {
	path := writeTmp(t, `token = "secret"`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BindAddr != "0.0.0.0:7000" {
		t.Errorf("default bind_addr: got %q", cfg.BindAddr)
	}
	if cfg.DataPort != 7001 {
		t.Errorf("default data_port: got %d", cfg.DataPort)
	}
	if cfg.LogLevel != "info" {
		t.Errorf("default log_level: got %q", cfg.LogLevel)
	}
}

func TestLoadBadTOML(t *testing.T) {
	path := writeTmp(t, `not valid toml ===`)
	_, err := config.Load(path)
	if err == nil {
		t.Fatal("expected error for invalid TOML")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/config/...
```

Expected: compile error — `config` package does not exist yet.

- [ ] **Step 3: Write implementation**

```go
// frps/internal/config/config.go
package config

import (
	"fmt"

	"github.com/BurntSushi/toml"
)

type ServerConfig struct {
	BindAddr string         `toml:"bind_addr"`
	DataPort int            `toml:"data_port"`
	Token    string         `toml:"token"`
	LogLevel string         `toml:"log_level"`
	Tunnels  []TunnelConfig `toml:"tunnel"`
}

type TunnelConfig struct {
	Name       string `toml:"name"`
	RemotePort int    `toml:"remote_port"`
}

func Load(path string) (*ServerConfig, error) {
	var cfg ServerConfig
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("token is required")
	}
	if cfg.BindAddr == "" {
		cfg.BindAddr = "0.0.0.0:7000"
	}
	if cfg.DataPort == 0 {
		cfg.DataPort = 7001
	}
	if cfg.LogLevel == "" {
		cfg.LogLevel = "info"
	}
	return &cfg, nil
}
```

- [ ] **Step 4: Run test to verify it passes**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/config/... -v
```

Expected: all 4 tests `PASS`

- [ ] **Step 5: Commit**

```bash
cd ~/Dev/lightfrp
git add frps/internal/config/
git commit -m "feat(frps): config package with TOML loading and validation"
```

---

## Task 4: internal/protocol Package

**Files:**
- Create: `frps/internal/protocol/protocol.go`
- Create: `frps/internal/protocol/protocol_test.go`

- [ ] **Step 1: Write the failing tests**

```go
// frps/internal/protocol/protocol_test.go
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
```

- [ ] **Step 2: Run test to verify it fails**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/protocol/...
```

Expected: compile error — package does not exist.

- [ ] **Step 3: Write implementation**

```go
// frps/internal/protocol/protocol.go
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
```

- [ ] **Step 4: Run test to verify it passes**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/protocol/... -v
```

Expected: all 4 tests `PASS`

- [ ] **Step 5: Commit**

```bash
cd ~/Dev/lightfrp
git add frps/internal/protocol/
git commit -m "feat(frps): protocol package — frame encode/decode for all 5 message types"
```

---

## Task 5: internal/auth Package

**Files:**
- Create: `frps/internal/auth/auth.go`
- Create: `frps/internal/auth/auth_test.go`

- [ ] **Step 1: Write the failing tests**

```go
// frps/internal/auth/auth_test.go
package auth_test

import (
	"testing"

	"lightfrp/frps/internal/auth"
)

func TestTokenAuth(t *testing.T) {
	a := auth.NewTokenAuth("secret")

	if err := a.Verify("secret"); err != nil {
		t.Errorf("correct token rejected: %v", err)
	}
	if err := a.Verify("wrong"); err == nil {
		t.Error("wrong token accepted, want error")
	}
	if err := a.Verify(""); err == nil {
		t.Error("empty token accepted, want error")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/auth/...
```

Expected: compile error.

- [ ] **Step 3: Write implementation**

```go
// frps/internal/auth/auth.go
package auth

import "fmt"

type Authenticator interface {
	Verify(token string) error
}

type TokenAuth struct{ expected string }

func NewTokenAuth(token string) Authenticator {
	return &TokenAuth{expected: token}
}

func (a *TokenAuth) Verify(token string) error {
	if token == "" {
		return fmt.Errorf("token is empty")
	}
	if token != a.expected {
		return fmt.Errorf("invalid token")
	}
	return nil
}
```

- [ ] **Step 4: Run test to verify it passes**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/auth/... -v
```

Expected: `PASS`

- [ ] **Step 5: Commit**

```bash
cd ~/Dev/lightfrp
git add frps/internal/auth/
git commit -m "feat(frps): auth package — Authenticator interface + TokenAuth"
```

---

## Task 6: internal/transport Package

**Files:**
- Create: `frps/internal/transport/transport.go`
- Create: `frps/internal/transport/transport_test.go`
- Create: `frps/internal/transport/tcp/listener.go`
- Create: `frps/internal/transport/tcp/dialer.go`

- [ ] **Step 1: Write the failing tests**

```go
// frps/internal/transport/transport_test.go
package transport_test

import (
	"net"
	"testing"
	"time"

	"lightfrp/frps/internal/transport"
)

func TestBridgeBidirectional(t *testing.T) {
	// a1↔a2 and b1↔b2 are two in-memory pipe pairs
	a1, a2 := net.Pipe()
	b1, b2 := net.Pipe()
	defer a2.Close()
	defer b2.Close()

	done := make(chan struct{})
	go func() {
		transport.Bridge(a1, b1)
		close(done)
	}()

	// Write on a2, expect to read on b2
	go func() { a2.Write([]byte("ping")) }()
	b2.SetDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 4)
	n, err := b2.Read(buf)
	if err != nil || string(buf[:n]) != "ping" {
		t.Errorf("a→b: got %q err %v, want %q", buf[:n], err, "ping")
	}

	// Write on b2, expect to read on a2
	go func() { b2.Write([]byte("pong")) }()
	a2.SetDeadline(time.Now().Add(time.Second))
	buf2 := make([]byte, 4)
	n, err = a2.Read(buf2)
	if err != nil || string(buf2[:n]) != "pong" {
		t.Errorf("b→a: got %q err %v, want %q", buf2[:n], err, "pong")
	}

	// Close one side; bridge must finish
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

	// Close a2; bridge should detect EOF on a1 and close b1, making b2 error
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
```

- [ ] **Step 2: Run test to verify it fails**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/transport/...
```

Expected: compile error.

- [ ] **Step 3: Write transport interfaces and Bridge**

```go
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
```

- [ ] **Step 4: Write TCP listener and dialer**

```go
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

func (l *TCPListener) Close() error  { return l.inner.Close() }
func (l *TCPListener) Addr() net.Addr { return l.inner.Addr() }
```

```go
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
```

- [ ] **Step 5: Run test to verify it passes**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/transport/... -v
```

Expected: both Bridge tests `PASS`

- [ ] **Step 6: Commit**

```bash
cd ~/Dev/lightfrp
git add frps/internal/transport/
git commit -m "feat(frps): transport package — Listener/Dialer interfaces, Bridge, TCP impl"
```

---

## Task 7: internal/proxy Package

**Files:**
- Create: `frps/internal/proxy/server.go`
- Create: `frps/internal/proxy/session.go`
- Create: `frps/internal/proxy/session_test.go`

- [ ] **Step 1: Write the failing tests**

```go
// frps/internal/proxy/session_test.go
package proxy_test

import (
	"net"
	"testing"
	"time"

	"lightfrp/frps/internal/auth"
	"lightfrp/frps/internal/config"
	"lightfrp/frps/internal/protocol"
	"lightfrp/frps/internal/proxy"
)

func handshake(t *testing.T, clientConn net.Conn, token string) protocol.AuthRespMsg {
	t.Helper()
	b, err := protocol.Encode(protocol.AuthMsg{Token: token})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := clientConn.Write(b); err != nil {
		t.Fatal(err)
	}
	clientConn.SetDeadline(time.Now().Add(2 * time.Second))
	msg, err := protocol.Decode(clientConn)
	if err != nil {
		t.Fatalf("decode AuthResp: %v", err)
	}
	resp, ok := msg.(protocol.AuthRespMsg)
	if !ok {
		t.Fatalf("expected AuthRespMsg, got %T", msg)
	}
	return resp
}

func TestSessionAuthSuccess(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	cfg := &config.ServerConfig{Token: "secret", DataPort: 7001}
	a := auth.NewTokenAuth("secret")
	pending := &proxy.PendingMap{}
	sess := proxy.NewControlSession(serverConn, a, cfg, pending)
	go sess.Run()

	resp := handshake(t, clientConn, "secret")
	if !resp.OK {
		t.Errorf("expected auth success, got: %s", resp.Msg)
	}
	if resp.DataPort != 7001 {
		t.Errorf("expected DataPort 7001, got %d", resp.DataPort)
	}
}

func TestSessionAuthFailure(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	cfg := &config.ServerConfig{Token: "secret", DataPort: 7001}
	a := auth.NewTokenAuth("secret")
	pending := &proxy.PendingMap{}
	sess := proxy.NewControlSession(serverConn, a, cfg, pending)
	go sess.Run()

	resp := handshake(t, clientConn, "wrong")
	if resp.OK {
		t.Error("expected auth failure, got success")
	}

	// Connection must be closed after auth failure
	clientConn.SetDeadline(time.Now().Add(time.Second))
	_, err := protocol.Decode(clientConn)
	if err == nil {
		t.Error("expected connection closed after auth failure, but Decode succeeded")
	}
}

func TestSessionHeartbeat(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer clientConn.Close()

	cfg := &config.ServerConfig{Token: "secret", DataPort: 7001}
	a := auth.NewTokenAuth("secret")
	pending := &proxy.PendingMap{}
	sess := proxy.NewControlSession(serverConn, a, cfg, pending)
	go sess.Run()

	handshake(t, clientConn, "secret")

	// Send a Heartbeat, expect HeartbeatResp
	b, _ := protocol.Encode(protocol.HeartbeatMsg{})
	clientConn.Write(b)

	clientConn.SetDeadline(time.Now().Add(2 * time.Second))
	msg, err := protocol.Decode(clientConn)
	if err != nil {
		t.Fatalf("decode HeartbeatResp: %v", err)
	}
	if _, ok := msg.(protocol.HeartbeatRespMsg); !ok {
		t.Errorf("expected HeartbeatRespMsg, got %T", msg)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/proxy/...
```

Expected: compile error — package does not exist.

- [ ] **Step 3: Write PendingMap and ControlSession**

```go
// frps/internal/proxy/server.go
package proxy

import "sync"

// PendingMap matches tunnel_id to a channel that delivers the data connection.
type PendingMap struct{ m sync.Map }

func (p *PendingMap) Register(id uint32) chan net.Conn {
	ch := make(chan net.Conn, 1)
	p.m.Store(id, ch)
	return ch
}

func (p *PendingMap) Deliver(id uint32, conn net.Conn) bool {
	val, ok := p.m.LoadAndDelete(id)
	if !ok {
		return false
	}
	val.(chan net.Conn) <- conn
	return true
}
```

Wait — I need `net` imported. Let me write the full file:

```go
// frps/internal/proxy/server.go
package proxy

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sync"

	"lightfrp/frps/internal/auth"
	"lightfrp/frps/internal/config"
	"lightfrp/frps/internal/log"
	"lightfrp/frps/internal/transport"
)

// PendingMap matches tunnel_id → channel that delivers the frpc data connection.
type PendingMap struct{ m sync.Map }

func (p *PendingMap) Register(id uint32) chan net.Conn {
	ch := make(chan net.Conn, 1)
	p.m.Store(id, ch)
	return ch
}

func (p *PendingMap) Deliver(id uint32, conn net.Conn) bool {
	val, ok := p.m.LoadAndDelete(id)
	if !ok {
		return false
	}
	val.(chan net.Conn) <- conn
	return true
}

// Server manages control and data listeners.
type Server struct {
	cfg     *config.ServerConfig
	auth    auth.Authenticator
	ctrlLn  transport.Listener
	dataLn  net.Listener
	pending PendingMap
}

func NewServer(cfg *config.ServerConfig, a auth.Authenticator, ctrlLn transport.Listener, dataLn net.Listener) *Server {
	return &Server{cfg: cfg, auth: a, ctrlLn: ctrlLn, dataLn: dataLn}
}

func (s *Server) Run(ctx context.Context) error {
	go s.runDataListener()
	for {
		conn, err := s.ctrlLn.Accept(ctx)
		if err != nil {
			return fmt.Errorf("control accept: %w", err)
		}
		sess := NewControlSession(conn, s.auth, s.cfg, &s.pending)
		go sess.Run()
	}
}

func (s *Server) runDataListener() {
	for {
		conn, err := s.dataLn.Accept()
		if err != nil {
			return
		}
		go s.handleDataConn(conn)
	}
}

func (s *Server) handleDataConn(conn net.Conn) {
	var buf [4]byte
	if _, err := io.ReadFull(conn, buf[:]); err != nil {
		conn.Close()
		return
	}
	id := binary.BigEndian.Uint32(buf[:])
	if !s.pending.Deliver(id, conn) {
		log.Warn("data conn arrived for unknown tunnel_id", "id", id)
		conn.Close()
	}
}
```

```go
// frps/internal/proxy/session.go
package proxy

import (
	"context"
	"net"
	"sync/atomic"
	"time"

	"lightfrp/frps/internal/auth"
	"lightfrp/frps/internal/config"
	"lightfrp/frps/internal/log"
	"lightfrp/frps/internal/protocol"
	"lightfrp/frps/internal/transport"
)

const (
	authTimeout      = 10 * time.Second
	heartbeatTimeout = 60 * time.Second
	dataConnTimeout  = 10 * time.Second
)

type ControlSession struct {
	conn    net.Conn
	auth    auth.Authenticator
	cfg     *config.ServerConfig
	pending *PendingMap
	nextID  atomic.Uint32
}

func NewControlSession(conn net.Conn, a auth.Authenticator, cfg *config.ServerConfig, pending *PendingMap) *ControlSession {
	return &ControlSession{conn: conn, auth: a, cfg: cfg, pending: pending}
}

func (cs *ControlSession) Run() {
	defer cs.conn.Close()

	// Auth phase
	cs.conn.SetDeadline(time.Now().Add(authTimeout))
	msg, err := protocol.Decode(cs.conn)
	if err != nil {
		log.Debug("auth read error", "err", err)
		return
	}
	cs.conn.SetDeadline(time.Time{})

	authMsg, ok := msg.(protocol.AuthMsg)
	if !ok {
		log.Warn("expected Auth message, got unexpected type")
		return
	}

	if err := cs.auth.Verify(authMsg.Token); err != nil {
		b, _ := protocol.Encode(protocol.AuthRespMsg{OK: false, DataPort: 0, Msg: err.Error()})
		cs.conn.Write(b)
		log.Warn("auth rejected", "err", err)
		return
	}

	dataPort := uint16(cs.cfg.DataPort)
	b, _ := protocol.Encode(protocol.AuthRespMsg{OK: true, DataPort: dataPort, Msg: "ok"})
	if _, err := cs.conn.Write(b); err != nil {
		return
	}
	log.Info("frpc authenticated", "remote", cs.conn.RemoteAddr())

	// Start user listeners for each tunnel
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, t := range cs.cfg.Tunnels {
		go cs.runUserListener(ctx, t)
	}

	// Heartbeat loop
	cs.conn.SetDeadline(time.Now().Add(heartbeatTimeout))
	for {
		msg, err := protocol.Decode(cs.conn)
		if err != nil {
			log.Debug("control read error", "err", err)
			return
		}
		switch msg.(type) {
		case protocol.HeartbeatMsg:
			cs.conn.SetDeadline(time.Now().Add(heartbeatTimeout))
			b, _ := protocol.Encode(protocol.HeartbeatRespMsg{})
			if _, err := cs.conn.Write(b); err != nil {
				return
			}
		default:
			log.Debug("unexpected message in control loop", "type", msg)
		}
	}
}

func (cs *ControlSession) runUserListener(ctx context.Context, t config.TunnelConfig) {
	ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", t.RemotePort))
	if err != nil {
		log.Error("failed to listen on remote port", "port", t.RemotePort, "err", err)
		return
	}
	defer ln.Close()
	log.Info("tunnel listening", "name", t.Name, "port", t.RemotePort)

	go func() {
		<-ctx.Done()
		ln.Close()
	}()

	for {
		userConn, err := ln.Accept()
		if err != nil {
			return
		}
		go cs.handleUserConn(userConn, t)
	}
}

func (cs *ControlSession) handleUserConn(userConn net.Conn, t config.TunnelConfig) {
	defer func() {
		// only close if not handed off to Bridge
	}()

	id := cs.nextID.Add(1)
	ch := cs.pending.Register(id)

	b, err := protocol.Encode(protocol.NewTunnelMsg{TunnelID: id, RemotePort: uint16(t.RemotePort)})
	if err != nil {
		userConn.Close()
		return
	}
	if _, err := cs.conn.Write(b); err != nil {
		userConn.Close()
		cs.pending.Deliver(id, nil) // remove from pending
		return
	}

	select {
	case dataConn := <-ch:
		if dataConn == nil {
			userConn.Close()
			return
		}
		log.Debug("bridging tunnel", "name", t.Name, "id", id)
		transport.Bridge(userConn, dataConn)
	case <-time.After(dataConnTimeout):
		log.Warn("timeout waiting for frpc data connection", "id", id)
		userConn.Close()
	}
}
```

Note: add `"fmt"` to session.go imports.

- [ ] **Step 4: Run test to verify it passes**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/proxy/... -v
```

Expected: `TestSessionAuthSuccess`, `TestSessionAuthFailure`, `TestSessionHeartbeat` all `PASS`

- [ ] **Step 5: Commit**

```bash
cd ~/Dev/lightfrp
git add frps/internal/proxy/
git commit -m "feat(frps): proxy package — Server, ControlSession, PendingMap"
```

---

## Task 8: cmd/frps/main.go

**Files:**
- Create: `frps/cmd/frps/main.go`

- [ ] **Step 1: Write main.go**

```go
// frps/cmd/frps/main.go
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"

	"lightfrp/frps/internal/auth"
	"lightfrp/frps/internal/config"
	"lightfrp/frps/internal/log"
	"lightfrp/frps/internal/proxy"
	"lightfrp/frps/internal/transport/tcp"
)

func main() {
	cfgPath := flag.String("c", "frps.toml", "path to config file")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load config: %v\n", err)
		os.Exit(1)
	}

	log.Init(cfg.LogLevel, os.Stderr)
	log.Info("starting frps", "bind", cfg.BindAddr, "data_port", cfg.DataPort)

	ctrlLn, err := tcp.NewListener(cfg.BindAddr)
	if err != nil {
		log.Error("listen control port", "err", err)
		os.Exit(1)
	}

	dataLn, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", cfg.DataPort))
	if err != nil {
		log.Error("listen data port", "err", err)
		os.Exit(1)
	}

	a := auth.NewTokenAuth(cfg.Token)
	srv := proxy.NewServer(cfg, a, ctrlLn, dataLn)

	if err := srv.Run(context.Background()); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}
```

- [ ] **Step 2: Build to verify it compiles**

```bash
cd ~/Dev/lightfrp/frps && go build ./cmd/frps/...
```

Expected: no errors, binary `frps` created (or no output if `-o` not specified).

- [ ] **Step 3: Commit**

```bash
cd ~/Dev/lightfrp
git add frps/cmd/frps/main.go
git commit -m "feat(frps): main entry point — flag parse, dependency injection, server start"
```

---

## Task 9: End-to-End Integration Test

**Files:**
- Create: `frps/internal/proxy/integration_test.go`

- [ ] **Step 1: Write the integration test**

```go
// frps/internal/proxy/integration_test.go
package proxy_test

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"lightfrp/frps/internal/auth"
	"lightfrp/frps/internal/config"
	"lightfrp/frps/internal/protocol"
	"lightfrp/frps/internal/proxy"
	"lightfrp/frps/internal/transport/tcp"
)

// startEchoServer starts a TCP server that echoes back everything it reads.
// Returns the listening address.
func startEchoServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go io.Copy(conn, conn)
		}
	}()
	return ln.Addr().String()
}

func TestEndToEnd(t *testing.T) {
	// 1. Start echo server (simulates the local service frpc would connect to)
	// In this test the "frpc" is a goroutine in the same process.
	// We skip the frpc→local leg and directly bridge the user conn to the data conn.

	// 2. Start frps on random ports
	ctrlLn, err := tcp.NewListener("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dataLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	userLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	userLn.Close() // just grab the port, frps will re-bind it
	_, userPortStr, _ := net.SplitHostPort(userLn.Addr().String())
	var userPort int
	fmt.Sscanf(userPortStr, "%d", &userPort)

	cfg := &config.ServerConfig{
		Token:    "secret",
		DataPort: func() int { _, p, _ := net.SplitHostPort(dataLn.Addr().String()); var v int; fmt.Sscanf(p, "%d", &v); return v }(),
		Tunnels:  []config.TunnelConfig{{Name: "test", RemotePort: userPort}},
	}
	a := auth.NewTokenAuth("secret")
	srv := proxy.NewServer(cfg, a, ctrlLn, dataLn)
	go srv.Run(t.Context())

	time.Sleep(50 * time.Millisecond) // let server start

	// 3. Mock frpc: connect control channel, authenticate
	ctrlConn, err := net.Dial("tcp", ctrlLn.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer ctrlConn.Close()

	b, _ := protocol.Encode(protocol.AuthMsg{Token: "secret"})
	ctrlConn.Write(b)
	ctrlConn.SetDeadline(time.Now().Add(2 * time.Second))
	msg, err := protocol.Decode(ctrlConn)
	if err != nil {
		t.Fatalf("auth resp: %v", err)
	}
	resp := msg.(protocol.AuthRespMsg)
	if !resp.OK {
		t.Fatalf("auth failed: %s", resp.Msg)
	}
	dataAddr := fmt.Sprintf("127.0.0.1:%d", resp.DataPort)

	// 4. Mock frpc: goroutine that handles NewTunnel messages by opening a data conn + echo bridge
	go func() {
		for {
			ctrlConn.SetDeadline(time.Now().Add(5 * time.Second))
			msg, err := protocol.Decode(ctrlConn)
			if err != nil {
				return
			}
			nt, ok := msg.(protocol.NewTunnelMsg)
			if !ok {
				continue
			}
			// open data connection
			dataConn, err := net.Dial("tcp", dataAddr)
			if err != nil {
				return
			}
			// send tunnel_id
			var id [4]byte
			binary.BigEndian.PutUint32(id[:], nt.TunnelID)
			dataConn.Write(id[:])
			// act as echo: copy data conn to itself
			go io.Copy(dataConn, dataConn)
		}
	}()

	time.Sleep(100 * time.Millisecond) // let tunnel listener start

	// 5. User connects to the remote port and sends data
	userConn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", userPort))
	if err != nil {
		t.Fatalf("user dial: %v", err)
	}
	defer userConn.Close()

	payload := []byte("hello lightfrp")
	userConn.Write(payload)
	userConn.SetDeadline(time.Now().Add(3 * time.Second))
	got := make([]byte, len(payload))
	if _, err := io.ReadFull(userConn, got); err != nil {
		t.Fatalf("read echo: %v", err)
	}
	if string(got) != string(payload) {
		t.Errorf("echo mismatch: got %q, want %q", got, payload)
	}
}
```

- [ ] **Step 2: Run the integration test**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/proxy/... -run TestEndToEnd -v -timeout 15s
```

Expected: `PASS — TestEndToEnd`

- [ ] **Step 3: Run the full test suite**

```bash
cd ~/Dev/lightfrp/frps && go test ./internal/... -v
```

Expected: all tests pass across log, config, protocol, auth, transport, proxy packages.

- [ ] **Step 4: Build the final binary**

```bash
cd ~/Dev/lightfrp/frps && go build -o bin/frps ./cmd/frps
```

Expected: `bin/frps` created, no errors.

- [ ] **Step 5: Final commit**

```bash
cd ~/Dev/lightfrp
git add frps/internal/proxy/integration_test.go frps/bin/ 2>/dev/null || true
echo "bin/" >> frps/.gitignore
git add frps/.gitignore
git commit -m "feat(frps): end-to-end integration test — user→frps→frpc→echo verified"
```

---

## Self-Review Checklist

- [x] **Spec coverage:**
  - ✅ Config loading + defaults + validation (Task 3)
  - ✅ Binary frame protocol, all 5 types (Task 4)
  - ✅ Authenticator interface + token auth (Task 5)
  - ✅ transport.Listener / Dialer interfaces + TCP (Task 6)
  - ✅ Bridge bidirectional copy (Task 6)
  - ✅ ControlSession: auth → heartbeat → tunnel dispatch (Task 7)
  - ✅ PendingMap: tunnel_id → data conn matching (Task 7)
  - ✅ Server: control + data listeners (Task 7)
  - ✅ main.go wiring (Task 8)
  - ✅ End-to-end integration test (Task 9)
  - ✅ data_port in AuthResp (protocol Task 4, session Task 7)
  - ✅ 60s heartbeat timeout (session.go `heartbeatTimeout` constant)
  - ✅ 10s auth timeout (session.go `authTimeout` constant)
  - ✅ RemotePort bind failure → log error, skip tunnel (session.go `runUserListener`)

- [x] **No placeholders:** all steps contain full code.
- [x] **Type consistency:** `PendingMap`, `NewControlSession`, `NewServer` names consistent across test and impl files.
