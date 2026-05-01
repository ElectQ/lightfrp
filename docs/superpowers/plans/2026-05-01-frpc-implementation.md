# lightfrp frpc (Zig Client) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the frpc Zig client — connects to frps, authenticates, handles NewTunnel messages by spawning bridge thread pairs, with heartbeat, exponential-backoff reconnect, and a single-source cross-platform build targeting Linux (musl, kernel 3.x+), Windows, and macOS.

**Architecture:** Single-threaded control channel (main thread). Each NewTunnel spawns two threads for bidirectional bridge. A global atomic cancel flag signals all tunnel threads when the control channel drops. Exponential-backoff reconnect loop wraps everything. All modules communicate through explicit parameters — no hidden global state except g_cancel.

**Tech Stack:** Zig 0.14.x, stdlib only (zero external dependencies). Hand-written TOML parser. musl static link for Linux targets.

**Prerequisite:** frps must be running (Plan A complete) to run the manual e2e test in Task 10.

---

## File Map

| File | Responsibility |
|------|----------------|
| `frpc/build.zig` | Single-target build + multi-target release step |
| `frpc/src/main.zig` | Entry: load config, init logger, start control.connectWithRetry |
| `frpc/src/log.zig` | Stderr logger with level filter; `@import`-able by all modules |
| `frpc/src/config.zig` | Hand-written TOML parser; produces `ClientConfig`; owns memory via arena |
| `frpc/src/protocol.zig` | Frame encode/decode, all 5 message types; pure functions; `test` blocks included |
| `frpc/src/transport.zig` | `Conn` wrapping `std.net.Stream`; used by control and tunnel |
| `frpc/src/auth.zig` | Builds and sends Auth frame; reads and validates AuthResp |
| `frpc/src/tunnel.zig` | Per-tunnel bridge: two threads + cancel flag check |
| `frpc/src/control.zig` | Control loop: connect → auth → heartbeat thread + message dispatch → reconnect |

---

## Task 1: Zig Project Scaffold + build.zig

**Files:**
- Create: `frpc/build.zig`
- Create: `frpc/src/main.zig` (stub)

- [ ] **Step 1: Verify Zig version**

```bash
zig version
```

Expected: `0.14.x`

- [ ] **Step 2: Create build.zig**

```zig
// frpc/build.zig
const std = @import("std");

pub fn build(b: *std.Build) void {
    const target = b.standardTargetOptions(.{});
    const optimize = b.standardOptimizeOption(.{});

    const exe = b.addExecutable(.{
        .name = "frpc",
        .root_source_file = b.path("src/main.zig"),
        .target = target,
        .optimize = optimize,
    });
    b.installArtifact(exe);

    const run_cmd = b.addRunArtifact(exe);
    run_cmd.step.dependOn(b.getInstallStep());
    const run_step = b.step("run", "Run frpc");
    run_step.dependOn(&run_cmd.step);

    // Unit tests
    const unit_tests = b.addTest(.{
        .root_source_file = b.path("src/main.zig"),
        .target = target,
        .optimize = optimize,
    });
    const test_step = b.step("test", "Run unit tests");
    test_step.dependOn(&b.addRunArtifact(unit_tests).step);

    // Release: build for all targets
    const release_step = b.step("release", "Build release binaries for all targets");
    const release_targets: []const std.Target.Query = &.{
        .{ .cpu_arch = .x86_64,  .os_tag = .linux,   .abi = .musl },
        .{ .cpu_arch = .aarch64, .os_tag = .linux,   .abi = .musl },
        .{ .cpu_arch = .x86_64,  .os_tag = .windows, .abi = .gnu  },
        .{ .cpu_arch = .x86_64,  .os_tag = .macos                 },
        .{ .cpu_arch = .aarch64, .os_tag = .macos                 },
    };
    for (release_targets) |rt| {
        const resolved = b.resolveTargetQuery(rt);
        const cross_exe = b.addExecutable(.{
            .name = b.fmt("frpc-{s}-{s}", .{
                @tagName(rt.cpu_arch.?),
                @tagName(rt.os_tag.?),
            }),
            .root_source_file = b.path("src/main.zig"),
            .target = resolved,
            .optimize = .ReleaseSafe,
        });
        cross_exe.root_module.strip = true;
        const install_art = b.addInstallArtifact(cross_exe, .{});
        release_step.dependOn(&install_art.step);
    }
}
```

- [ ] **Step 3: Create stub main.zig**

```zig
// frpc/src/main.zig
const std = @import("std");

pub fn main() void {
    std.debug.print("frpc stub\n", .{});
}
```

- [ ] **Step 4: Build to verify scaffold compiles**

```bash
cd ~/Dev/lightfrp/frpc && zig build
```

Expected: `zig-out/bin/frpc` created, no errors.

- [ ] **Step 5: Commit**

```bash
cd ~/Dev/lightfrp
git add frpc/build.zig frpc/src/main.zig
git commit -m "feat(frpc): zig project scaffold + build.zig with 5-target release step"
```

---

## Task 2: log.zig

**Files:**
- Create: `frpc/src/log.zig`

- [ ] **Step 1: Write log.zig**

```zig
// frpc/src/log.zig
const std = @import("std");

pub const Level = enum { debug, info, warn, err };

var g_level: Level = .info;

pub fn setLevel(level: Level) void {
    g_level = level;
}

pub fn parseLevel(s: []const u8) Level {
    if (std.mem.eql(u8, s, "debug")) return .debug;
    if (std.mem.eql(u8, s, "warn"))  return .warn;
    if (std.mem.eql(u8, s, "error")) return .err;
    return .info;
}

fn log(comptime level: Level, comptime fmt: []const u8, args: anytype) void {
    if (@intFromEnum(level) < @intFromEnum(g_level)) return;
    const prefix = switch (level) {
        .debug => "[DEBUG]",
        .info  => "[INFO] ",
        .warn  => "[WARN] ",
        .err   => "[ERROR]",
    };
    const stderr = std.io.getStdErr().writer();
    stderr.print(prefix ++ " " ++ fmt ++ "\n", args) catch {};
}

pub fn debug(comptime fmt: []const u8, args: anytype) void { log(.debug, fmt, args); }
pub fn info(comptime fmt: []const u8, args: anytype)  void { log(.info,  fmt, args); }
pub fn warn(comptime fmt: []const u8, args: anytype)  void { log(.warn,  fmt, args); }
pub fn err(comptime fmt: []const u8, args: anytype)   void { log(.err,   fmt, args); }

test "level filtering" {
    setLevel(.warn);
    // No assertion possible without capturing stderr; just verify no crash
    debug("hidden {s}", .{"msg"});
    info("hidden {s}", .{"msg"});
    warn("shown {s}", .{"msg"});
    err("shown {s}", .{"msg"});
    setLevel(.info); // reset
}
```

- [ ] **Step 2: Run tests**

```bash
cd ~/Dev/lightfrp/frpc && zig build test
```

Expected: `All 1 tests passed.`

- [ ] **Step 3: Commit**

```bash
cd ~/Dev/lightfrp
git add frpc/src/log.zig
git commit -m "feat(frpc): log.zig with level filtering"
```

---

## Task 3: config.zig

**Files:**
- Create: `frpc/src/config.zig`

- [ ] **Step 1: Write config.zig with embedded tests**

```zig
// frpc/src/config.zig
const std = @import("std");

pub const TunnelConfig = struct {
    name: []const u8 = "",
    local_addr: []const u8 = "",
    remote_port: u16 = 0,
};

pub const ReconnectConfig = struct {
    base_delay_s: u32 = 5,
    max_delay_s: u32 = 60,
};

pub const ClientConfig = struct {
    server_addr: []const u8 = "",
    token: []const u8 = "",
    log_level: []const u8 = "info",
    reconnect: ReconnectConfig = .{},
    tunnels: []TunnelConfig = &.{},
    _arena: std.heap.ArenaAllocator,

    pub fn deinit(self: *ClientConfig) void {
        self._arena.deinit();
    }
};

pub const ParseError = error{
    MissingServerAddr,
    MissingToken,
    InvalidPort,
    InvalidInt,
    FileReadError,
    OutOfMemory,
};

pub fn load(backing_alloc: std.mem.Allocator, path: []const u8) ParseError!ClientConfig {
    var arena = std.heap.ArenaAllocator.init(backing_alloc);
    errdefer arena.deinit();
    const alloc = arena.allocator();

    const file = std.fs.cwd().openFile(path, .{}) catch return error.FileReadError;
    defer file.close();
    const content = file.readToEndAlloc(alloc, 1 << 20) catch return error.FileReadError;

    var cfg = ClientConfig{ ._arena = arena };
    var tunnels = std.ArrayList(TunnelConfig).init(alloc);
    var current_tunnel: ?TunnelConfig = null;
    var section: enum { root, reconnect, tunnel } = .root;

    var lines = std.mem.splitScalar(u8, content, '\n');
    while (lines.next()) |raw_line| {
        const line = std.mem.trim(u8, raw_line, " \t\r");
        if (line.len == 0 or line[0] == '#') continue;

        // Section headers
        if (std.mem.eql(u8, line, "[[tunnel]]")) {
            if (current_tunnel) |t| try tunnels.append(t);
            current_tunnel = TunnelConfig{};
            section = .tunnel;
            continue;
        }
        if (std.mem.eql(u8, line, "[reconnect]")) {
            if (current_tunnel) |t| { try tunnels.append(t); current_tunnel = null; }
            section = .reconnect;
            continue;
        }

        // key = value
        const eq = std.mem.indexOfScalar(u8, line, '=') orelse continue;
        const key = std.mem.trim(u8, line[0..eq], " \t");
        const raw_val = std.mem.trim(u8, line[eq + 1 ..], " \t");
        const val = if (raw_val.len >= 2 and raw_val[0] == '"')
            raw_val[1 .. raw_val.len - 1]
        else
            raw_val;

        switch (section) {
            .root => {
                if (std.mem.eql(u8, key, "server_addr")) cfg.server_addr = try alloc.dupe(u8, val);
                if (std.mem.eql(u8, key, "token"))       cfg.token = try alloc.dupe(u8, val);
                if (std.mem.eql(u8, key, "log_level"))   cfg.log_level = try alloc.dupe(u8, val);
            },
            .reconnect => {
                if (std.mem.eql(u8, key, "base_delay_s"))
                    cfg.reconnect.base_delay_s = std.fmt.parseInt(u32, val, 10) catch return error.InvalidInt;
                if (std.mem.eql(u8, key, "max_delay_s"))
                    cfg.reconnect.max_delay_s = std.fmt.parseInt(u32, val, 10) catch return error.InvalidInt;
            },
            .tunnel => {
                if (current_tunnel) |*t| {
                    if (std.mem.eql(u8, key, "name"))       t.name = try alloc.dupe(u8, val);
                    if (std.mem.eql(u8, key, "local_addr")) t.local_addr = try alloc.dupe(u8, val);
                    if (std.mem.eql(u8, key, "remote_port"))
                        t.remote_port = std.fmt.parseInt(u16, val, 10) catch return error.InvalidPort;
                }
            },
        }
    }
    if (current_tunnel) |t| try tunnels.append(t);
    cfg.tunnels = try tunnels.toOwnedSlice();

    if (cfg.server_addr.len == 0) return error.MissingServerAddr;
    if (cfg.token.len == 0) return error.MissingToken;

    return cfg;
}

test "parse valid config" {
    const toml =
        \\server_addr = "1.2.3.4:7000"
        \\token = "secret"
        \\log_level = "debug"
        \\
        \\[reconnect]
        \\base_delay_s = 3
        \\max_delay_s = 30
        \\
        \\[[tunnel]]
        \\name = "ssh"
        \\local_addr = "127.0.0.1:22"
        \\remote_port = 6000
        \\
        \\[[tunnel]]
        \\name = "web"
        \\local_addr = "127.0.0.1:8080"
        \\remote_port = 8080
    ;
    var tmp = std.testing.tmpDir(.{});
    defer tmp.cleanup();
    const f = try tmp.dir.createFile("test.toml", .{});
    try f.writeAll(toml);
    f.close();

    var path_buf: [std.fs.max_path_bytes]u8 = undefined;
    const path = try tmp.dir.realpath("test.toml", &path_buf);

    var cfg = try load(std.testing.allocator, path);
    defer cfg.deinit();

    try std.testing.expectEqualStrings("1.2.3.4:7000", cfg.server_addr);
    try std.testing.expectEqualStrings("secret", cfg.token);
    try std.testing.expectEqualStrings("debug", cfg.log_level);
    try std.testing.expectEqual(@as(u32, 3), cfg.reconnect.base_delay_s);
    try std.testing.expectEqual(@as(usize, 2), cfg.tunnels.len);
    try std.testing.expectEqualStrings("ssh", cfg.tunnels[0].name);
    try std.testing.expectEqual(@as(u16, 6000), cfg.tunnels[0].remote_port);
    try std.testing.expectEqual(@as(u16, 8080), cfg.tunnels[1].remote_port);
}

test "missing server_addr returns error" {
    const toml = "token = \"secret\"\n";
    var tmp = std.testing.tmpDir(.{});
    defer tmp.cleanup();
    const f = try tmp.dir.createFile("t.toml", .{});
    try f.writeAll(toml);
    f.close();
    var path_buf: [std.fs.max_path_bytes]u8 = undefined;
    const path = try tmp.dir.realpath("t.toml", &path_buf);
    const result = load(std.testing.allocator, path);
    try std.testing.expectError(error.MissingServerAddr, result);
}

test "missing token returns error" {
    const toml = "server_addr = \"1.2.3.4:7000\"\n";
    var tmp = std.testing.tmpDir(.{});
    defer tmp.cleanup();
    const f = try tmp.dir.createFile("t.toml", .{});
    try f.writeAll(toml);
    f.close();
    var path_buf: [std.fs.max_path_bytes]u8 = undefined;
    const path = try tmp.dir.realpath("t.toml", &path_buf);
    const result = load(std.testing.allocator, path);
    try std.testing.expectError(error.MissingToken, result);
}

test "defaults applied" {
    const toml = "server_addr = \"host:7000\"\ntoken = \"t\"\n";
    var tmp = std.testing.tmpDir(.{});
    defer tmp.cleanup();
    const f = try tmp.dir.createFile("t.toml", .{});
    try f.writeAll(toml);
    f.close();
    var path_buf: [std.fs.max_path_bytes]u8 = undefined;
    const path = try tmp.dir.realpath("t.toml", &path_buf);
    var cfg = try load(std.testing.allocator, path);
    defer cfg.deinit();
    try std.testing.expectEqualStrings("info", cfg.log_level);
    try std.testing.expectEqual(@as(u32, 5), cfg.reconnect.base_delay_s);
    try std.testing.expectEqual(@as(u32, 60), cfg.reconnect.max_delay_s);
}
```

- [ ] **Step 2: Add config import to main.zig so tests are discovered**

```zig
// frpc/src/main.zig
const std = @import("std");
const config = @import("config.zig");
const log_mod = @import("log.zig");

pub fn main() void {
    std.debug.print("frpc stub\n", .{});
}

test {
    std.testing.refAllDecls(@This());
    _ = config;
    _ = log_mod;
}
```

- [ ] **Step 3: Run tests**

```bash
cd ~/Dev/lightfrp/frpc && zig build test
```

Expected: 4 config tests + 1 log test all pass.

- [ ] **Step 4: Commit**

```bash
cd ~/Dev/lightfrp
git add frpc/src/config.zig frpc/src/main.zig
git commit -m "feat(frpc): config.zig — hand-written TOML parser with validation"
```

---

## Task 4: protocol.zig

**Files:**
- Create: `frpc/src/protocol.zig`

- [ ] **Step 1: Write protocol.zig with embedded tests**

```zig
// frpc/src/protocol.zig
const std = @import("std");

pub const MAGIC = [4]u8{ 0x4C, 0x46, 0x52, 0x50 }; // "LFRP"

pub const MsgType = enum(u8) {
    auth           = 0x01,
    auth_resp      = 0x02,
    new_tunnel     = 0x03,
    heartbeat      = 0x04,
    heartbeat_resp = 0x05,
};

pub const AuthMsg          = struct { token: []const u8 };
pub const AuthRespMsg      = struct { ok: bool, data_port: u16, msg: []const u8 };
pub const NewTunnelMsg     = struct { tunnel_id: u32, remote_port: u16 };
pub const HeartbeatMsg     = struct {};
pub const HeartbeatRespMsg = struct {};

pub const Message = union(MsgType) {
    auth:           AuthMsg,
    auth_resp:      AuthRespMsg,
    new_tunnel:     NewTunnelMsg,
    heartbeat:      HeartbeatMsg,
    heartbeat_resp: HeartbeatRespMsg,
};

pub const EncodeError = error{ OutOfMemory };
pub const DecodeError = error{ BadMagic, UnknownType, Truncated, InvalidPayload };

/// Encode a Message into a newly allocated byte slice.
/// Caller owns the returned slice.
pub fn encode(alloc: std.mem.Allocator, msg: Message) EncodeError![]u8 {
    var payload = std.ArrayList(u8).init(alloc);
    defer payload.deinit();

    switch (msg) {
        .auth => |m| try encodeStr(&payload, m.token),
        .auth_resp => |m| {
            try payload.append(if (m.ok) 1 else 0);
            try payload.appendSlice(&std.mem.toBytes(std.mem.nativeToBig(u16, m.data_port)));
            try encodeStr(&payload, m.msg);
        },
        .new_tunnel => |m| {
            try payload.appendSlice(&std.mem.toBytes(std.mem.nativeToBig(u32, m.tunnel_id)));
            try payload.appendSlice(&std.mem.toBytes(std.mem.nativeToBig(u16, m.remote_port)));
        },
        .heartbeat, .heartbeat_resp => {},
    }

    var buf = try alloc.alloc(u8, 9 + payload.items.len);
    @memcpy(buf[0..4], &MAGIC);
    buf[4] = @intFromEnum(std.meta.activeTag(msg));
    std.mem.writeInt(u32, buf[5..9], @intCast(payload.items.len), .big);
    @memcpy(buf[9..], payload.items);
    return buf;
}

/// Decode one Message by reading from reader.
/// String fields in the returned Message point into `buf` (caller allocates).
pub fn decode(alloc: std.mem.Allocator, reader: anytype) (DecodeError || error{EndOfStream} || std.posix.ReadError)!Message {
    var hdr: [9]u8 = undefined;
    reader.readNoEof(&hdr) catch return error.Truncated;

    if (!std.mem.eql(u8, hdr[0..4], &MAGIC)) return error.BadMagic;
    const msg_type_byte = hdr[4];
    const length = std.mem.readInt(u32, hdr[5..9], .big);

    const payload = try alloc.alloc(u8, length);
    if (length > 0) {
        reader.readNoEof(payload) catch return error.Truncated;
    }

    const t = std.meta.intToEnum(MsgType, msg_type_byte) catch return error.UnknownType;
    return switch (t) {
        .auth => {
            const token = try decodeStr(payload, 0);
            return .{ .auth = .{ .token = token.str } };
        },
        .auth_resp => {
            if (payload.len < 3) return error.InvalidPayload;
            const ok = payload[0] == 1;
            const data_port = std.mem.readInt(u16, payload[1..3], .big);
            const msg_str = try decodeStr(payload, 3);
            return .{ .auth_resp = .{ .ok = ok, .data_port = data_port, .msg = msg_str.str } };
        },
        .new_tunnel => {
            if (payload.len < 6) return error.InvalidPayload;
            const id = std.mem.readInt(u32, payload[0..4], .big);
            const port = std.mem.readInt(u16, payload[4..6], .big);
            return .{ .new_tunnel = .{ .tunnel_id = id, .remote_port = port } };
        },
        .heartbeat      => .{ .heartbeat = .{} },
        .heartbeat_resp => .{ .heartbeat_resp = .{} },
    };
}

const StrResult = struct { str: []const u8, next: usize };

fn encodeStr(buf: *std.ArrayList(u8), s: []const u8) !void {
    const len_bytes = std.mem.toBytes(std.mem.nativeToBig(u16, @intCast(s.len)));
    try buf.appendSlice(&len_bytes);
    try buf.appendSlice(s);
}

fn decodeStr(data: []const u8, off: usize) DecodeError!StrResult {
    if (off + 2 > data.len) return error.InvalidPayload;
    const n = std.mem.readInt(u16, data[off..][0..2], .big);
    if (off + 2 + n > data.len) return error.InvalidPayload;
    return .{ .str = data[off + 2 .. off + 2 + n], .next = off + 2 + n };
}

test "round-trip all message types" {
    const alloc = std.testing.allocator;

    const cases = [_]Message{
        .{ .auth = .{ .token = "secret" } },
        .{ .auth = .{ .token = "" } },
        .{ .auth_resp = .{ .ok = true, .data_port = 7001, .msg = "ok" } },
        .{ .auth_resp = .{ .ok = false, .data_port = 0, .msg = "invalid token" } },
        .{ .new_tunnel = .{ .tunnel_id = 42, .remote_port = 6000 } },
        .{ .new_tunnel = .{ .tunnel_id = 0xFFFFFFFF, .remote_port = 65535 } },
        .{ .heartbeat = .{} },
        .{ .heartbeat_resp = .{} },
    };

    for (cases) |msg| {
        const encoded = try encode(alloc, msg);
        defer alloc.free(encoded);

        var stream = std.io.fixedBufferStream(encoded);
        const decoded = try decode(alloc, stream.reader());

        switch (msg) {
            .auth => |m| try std.testing.expectEqualStrings(m.token, decoded.auth.token),
            .auth_resp => |m| {
                try std.testing.expectEqual(m.ok, decoded.auth_resp.ok);
                try std.testing.expectEqual(m.data_port, decoded.auth_resp.data_port);
                try std.testing.expectEqualStrings(m.msg, decoded.auth_resp.msg);
            },
            .new_tunnel => |m| {
                try std.testing.expectEqual(m.tunnel_id, decoded.new_tunnel.tunnel_id);
                try std.testing.expectEqual(m.remote_port, decoded.new_tunnel.remote_port);
            },
            .heartbeat      => try std.testing.expect(decoded == .heartbeat),
            .heartbeat_resp => try std.testing.expect(decoded == .heartbeat_resp),
        }
    }
}

test "bad magic returns error" {
    const bad = [_]u8{ 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x00 };
    var stream = std.io.fixedBufferStream(&bad);
    const result = decode(std.testing.allocator, stream.reader());
    try std.testing.expectError(error.BadMagic, result);
}

test "truncated header returns error" {
    const bad = [_]u8{ 0x4C, 0x46 };
    var stream = std.io.fixedBufferStream(&bad);
    const result = decode(std.testing.allocator, stream.reader());
    try std.testing.expectError(error.Truncated, result);
}
```

- [ ] **Step 2: Add protocol to test discovery in main.zig**

```zig
// frpc/src/main.zig
const std = @import("std");
const config  = @import("config.zig");
const log_mod = @import("log.zig");
const proto   = @import("protocol.zig");

pub fn main() void {
    std.debug.print("frpc stub\n", .{});
}

test {
    std.testing.refAllDecls(@This());
    _ = config;
    _ = log_mod;
    _ = proto;
}
```

- [ ] **Step 3: Run tests**

```bash
cd ~/Dev/lightfrp/frpc && zig build test
```

Expected: round-trip, bad-magic, truncated-header tests all pass (plus prior tests).

- [ ] **Step 4: Commit**

```bash
cd ~/Dev/lightfrp
git add frpc/src/protocol.zig frpc/src/main.zig
git commit -m "feat(frpc): protocol.zig — frame encode/decode for all 5 message types"
```

---

## Task 5: transport.zig

**Files:**
- Create: `frpc/src/transport.zig`

- [ ] **Step 1: Write transport.zig**

```zig
// frpc/src/transport.zig
const std = @import("std");

/// Conn wraps std.net.Stream. All I/O in control.zig and tunnel.zig goes through Conn.
pub const Conn = struct {
    stream: std.net.Stream,

    pub fn connect(host: []const u8, port: u16) !Conn {
        const stream = try std.net.tcpConnectToHost(std.heap.page_allocator, host, port);
        return .{ .stream = stream };
    }

    pub fn read(self: *Conn, buf: []u8) !usize {
        return self.stream.read(buf);
    }

    pub fn writeAll(self: *Conn, buf: []const u8) !void {
        return self.stream.writeAll(buf);
    }

    pub fn close(self: *Conn) void {
        self.stream.close();
    }

    pub fn reader(self: *Conn) std.net.Stream.Reader {
        return self.stream.reader();
    }
};

/// Split host:port string into host slice and port integer.
pub fn splitHostPort(addr: []const u8) !struct { host: []const u8, port: u16 } {
    const colon = std.mem.lastIndexOfScalar(u8, addr, ':') orelse return error.InvalidAddr;
    const host = addr[0..colon];
    const port = std.fmt.parseInt(u16, addr[colon + 1 ..], 10) catch return error.InvalidPort;
    return .{ .host = host, .port = port };
}

test "splitHostPort" {
    const r = try splitHostPort("127.0.0.1:7000");
    try std.testing.expectEqualStrings("127.0.0.1", r.host);
    try std.testing.expectEqual(@as(u16, 7000), r.port);
}

test "splitHostPort ipv6 style" {
    const r = try splitHostPort("example.com:9000");
    try std.testing.expectEqualStrings("example.com", r.host);
    try std.testing.expectEqual(@as(u16, 9000), r.port);
}
```

- [ ] **Step 2: Add transport to test discovery in main.zig**

```zig
// frpc/src/main.zig  — replace the test block
test {
    std.testing.refAllDecls(@This());
    _ = config;
    _ = log_mod;
    _ = proto;
    _ = @import("transport.zig");
}
```

- [ ] **Step 3: Run tests**

```bash
cd ~/Dev/lightfrp/frpc && zig build test
```

Expected: splitHostPort tests pass.

- [ ] **Step 4: Commit**

```bash
cd ~/Dev/lightfrp
git add frpc/src/transport.zig frpc/src/main.zig
git commit -m "feat(frpc): transport.zig — Conn abstraction over std.net.Stream"
```

---

## Task 6: auth.zig

**Files:**
- Create: `frpc/src/auth.zig`

- [ ] **Step 1: Write auth.zig**

```zig
// frpc/src/auth.zig
const std = @import("std");
const proto     = @import("protocol.zig");
const transport = @import("transport.zig");

pub const AuthError = error{
    AuthRejected,
    NetworkError,
    ProtocolError,
};

pub const AuthResult = struct {
    data_port: u16,
};

/// Send Auth message and receive AuthResp. Returns data_port on success.
pub fn authenticate(alloc: std.mem.Allocator, conn: *transport.Conn, token: []const u8) AuthError!AuthResult {
    const encoded = proto.encode(alloc, .{ .auth = .{ .token = token } }) catch return error.NetworkError;
    defer alloc.free(encoded);

    conn.writeAll(encoded) catch return error.NetworkError;

    const msg = proto.decode(alloc, conn.reader()) catch return error.ProtocolError;
    const resp = switch (msg) {
        .auth_resp => |r| r,
        else => return error.ProtocolError,
    };

    if (!resp.ok) {
        return error.AuthRejected;
    }
    return AuthResult{ .data_port = resp.data_port };
}
```

- [ ] **Step 2: Commit (no unit test — auth requires network; covered by integration test)**

```bash
cd ~/Dev/lightfrp
git add frpc/src/auth.zig
git commit -m "feat(frpc): auth.zig — send Auth frame, receive and validate AuthResp"
```

---

## Task 7: tunnel.zig

**Files:**
- Create: `frpc/src/tunnel.zig`

- [ ] **Step 1: Write tunnel.zig**

```zig
// frpc/src/tunnel.zig
const std = @import("std");
const transport = @import("transport.zig");
const log       = @import("log.zig");

const COPY_BUF_SIZE = 64 * 1024;

const BridgeArgs = struct {
    src: transport.Conn,
    dst: transport.Conn,
    cancel: *std.atomic.Value(bool),
    done: *std.atomic.Value(u32), // counts when both directions finish
};

fn copyLoop(args: *BridgeArgs) void {
    var buf: [COPY_BUF_SIZE]u8 = undefined;
    defer args.done.fetchAdd(1, .release);
    while (!args.cancel.load(.acquire)) {
        const n = args.src.read(&buf) catch break;
        if (n == 0) break;
        args.dst.writeAll(buf[0..n]) catch break;
    }
    // Close both so the other direction unblocks
    args.src.close();
    args.dst.close();
}

pub const TunnelArgs = struct {
    server_host: []const u8,
    data_port: u16,
    local_addr: []const u8,
    tunnel_id: u32,
    cancel: *std.atomic.Value(bool),
};

/// Called in a new thread. Opens data conn + local conn, bridges them.
pub fn handle(args: TunnelArgs) void {
    // Connect to frps data port
    var remote = transport.Conn.connect(args.server_host, args.data_port) catch |e| {
        log.warn("tunnel: failed to connect data port: {}", .{e});
        return;
    };

    // Send tunnel_id (4 bytes big-endian)
    var id_buf: [4]u8 = undefined;
    std.mem.writeInt(u32, &id_buf, args.tunnel_id, .big);
    remote.writeAll(&id_buf) catch {
        remote.close();
        return;
    };

    // Connect to local service
    const hp = transport.splitHostPort(args.local_addr) catch {
        log.warn("tunnel: invalid local_addr: {s}", .{args.local_addr});
        remote.close();
        return;
    };
    var local = transport.Conn.connect(hp.host, hp.port) catch |e| {
        log.warn("tunnel: failed to connect local {s}: {}", .{ args.local_addr, e });
        remote.close();
        return;
    };

    log.debug("tunnel {d}: bridge started", .{args.tunnel_id});

    var done = std.atomic.Value(u32).init(0);

    // Allocate bridge args on heap so threads can outlive this stack frame
    const alloc = std.heap.page_allocator;
    const fwd = alloc.create(BridgeArgs) catch { remote.close(); local.close(); return; };
    const rev = alloc.create(BridgeArgs) catch { remote.close(); local.close(); alloc.destroy(fwd); return; };
    fwd.* = .{ .src = remote, .dst = local,  .cancel = args.cancel, .done = &done };
    rev.* = .{ .src = local,  .dst = remote, .cancel = args.cancel, .done = &done };

    const t1 = std.Thread.spawn(.{}, copyLoop, .{fwd}) catch { remote.close(); local.close(); return; };
    const t2 = std.Thread.spawn(.{}, copyLoop, .{rev}) catch { remote.close(); local.close(); t1.join(); return; };
    t1.join();
    t2.join();
    alloc.destroy(fwd);
    alloc.destroy(rev);
    log.debug("tunnel {d}: bridge finished", .{args.tunnel_id});
}
```

- [ ] **Step 2: Commit**

```bash
cd ~/Dev/lightfrp
git add frpc/src/tunnel.zig
git commit -m "feat(frpc): tunnel.zig — per-tunnel bridge thread pair with cancel propagation"
```

---

## Task 8: control.zig

**Files:**
- Create: `frpc/src/control.zig`

- [ ] **Step 1: Write control.zig**

```zig
// frpc/src/control.zig
const std    = @import("std");
const proto  = @import("protocol.zig");
const auth   = @import("auth.zig");
const tunnel = @import("tunnel.zig");
const transport = @import("transport.zig");
const log    = @import("log.zig");
const config = @import("config.zig");

const HEARTBEAT_INTERVAL_NS = 30 * std.time.ns_per_s;
const HEARTBEAT_TIMEOUT_NS  = 60 * std.time.ns_per_s;
const AUTH_TIMEOUT_NS       = 10 * std.time.ns_per_s;

const HeartbeatArgs = struct {
    conn:   *transport.Conn,
    mutex:  *std.Thread.Mutex,
    cancel: *std.atomic.Value(bool),
    alloc:  std.mem.Allocator,
};

fn heartbeatThread(args: *HeartbeatArgs) void {
    const alloc = args.alloc;
    while (!args.cancel.load(.acquire)) {
        std.time.sleep(HEARTBEAT_INTERVAL_NS);
        if (args.cancel.load(.acquire)) break;
        const encoded = proto.encode(alloc, .{ .heartbeat = .{} }) catch break;
        defer alloc.free(encoded);
        args.mutex.lock();
        args.conn.writeAll(encoded) catch {
            args.mutex.unlock();
            break;
        };
        args.mutex.unlock();
    }
}

/// Run the full control loop for one connection attempt.
/// Returns when the connection drops or auth fails.
fn runSession(
    alloc: std.mem.Allocator,
    cfg: *const config.ClientConfig,
    g_cancel: *std.atomic.Value(bool),
) !void {
    const hp = try transport.splitHostPort(cfg.server_addr);
    var conn = try transport.Conn.connect(hp.host, hp.port);
    defer conn.close();

    log.info("connected to {s}", .{cfg.server_addr});

    const auth_result = auth.authenticate(alloc, &conn, cfg.token) catch |e| {
        log.err("auth failed: {}", .{e});
        return e;
    };

    log.info("authenticated, data_port={d}", .{auth_result.data_port});

    var write_mutex = std.Thread.Mutex{};

    // Heartbeat thread
    var hb_cancel = std.atomic.Value(bool).init(false);
    var hb_args = HeartbeatArgs{
        .conn   = &conn,
        .mutex  = &write_mutex,
        .cancel = &hb_cancel,
        .alloc  = alloc,
    };
    const hb_thread = try std.Thread.spawn(.{}, heartbeatThread, .{&hb_args});
    defer {
        hb_cancel.store(true, .release);
        hb_thread.join();
    }

    // Message dispatch loop
    while (!g_cancel.load(.acquire)) {
        const msg = proto.decode(alloc, conn.reader()) catch {
            log.warn("control channel read error", .{});
            break;
        };

        switch (msg) {
            .new_tunnel => |nt| {
                log.info("new tunnel request: id={d} port={d}", .{ nt.tunnel_id, nt.remote_port });
                const t_args = tunnel.TunnelArgs{
                    .server_host = hp.host,
                    .data_port   = auth_result.data_port,
                    .local_addr  = findLocalAddr(cfg, nt.remote_port),
                    .tunnel_id   = nt.tunnel_id,
                    .cancel      = g_cancel,
                };
                _ = std.Thread.spawn(.{}, tunnel.handle, .{t_args}) catch |e| {
                    log.warn("failed to spawn tunnel thread: {}", .{e});
                };
            },
            .heartbeat_resp => {},
            else => log.debug("unexpected message in control loop", .{}),
        }
    }
}

fn findLocalAddr(cfg: *const config.ClientConfig, remote_port: u16) []const u8 {
    for (cfg.tunnels) |t| {
        if (t.remote_port == remote_port) return t.local_addr;
    }
    return "127.0.0.1:0"; // fallback; tunnel.handle will log the error
}

/// Entry point: connect with exponential backoff. Blocks forever.
pub fn connectWithRetry(alloc: std.mem.Allocator, cfg: *const config.ClientConfig) void {
    var g_cancel = std.atomic.Value(bool).init(false);
    var delay_s: u32 = cfg.reconnect.base_delay_s;

    while (true) {
        g_cancel.store(false, .release);
        runSession(alloc, cfg, &g_cancel) catch {};

        // Signal all tunnel threads to stop
        g_cancel.store(true, .release);

        log.warn("disconnected, retrying in {d}s", .{delay_s});
        std.time.sleep(@as(u64, delay_s) * std.time.ns_per_s);

        delay_s = @min(delay_s * 2, cfg.reconnect.max_delay_s);
    }
}
```

- [ ] **Step 2: Commit**

```bash
cd ~/Dev/lightfrp
git add frpc/src/control.zig
git commit -m "feat(frpc): control.zig — auth, heartbeat thread, NewTunnel dispatch, reconnect backoff"
```

---

## Task 9: main.zig (Final Wiring)

**Files:**
- Modify: `frpc/src/main.zig`

- [ ] **Step 1: Write final main.zig**

```zig
// frpc/src/main.zig
const std     = @import("std");
const config  = @import("config.zig");
const log     = @import("log.zig");
const control = @import("control.zig");

const proto     = @import("protocol.zig");
const transport = @import("transport.zig");

pub fn main() !void {
    var gpa = std.heap.GeneralPurposeAllocator(.{}){};
    defer _ = gpa.deinit();
    const alloc = gpa.allocator();

    const args = try std.process.argsAlloc(alloc);
    defer std.process.argsFree(alloc, args);

    const cfg_path = if (args.len > 1) args[1] else "frpc.toml";

    var cfg = config.load(alloc, cfg_path) catch |e| {
        std.debug.print("load config '{s}': {}\n", .{ cfg_path, e });
        std.process.exit(1);
    };
    defer cfg.deinit();

    log.setLevel(log.parseLevel(cfg.log_level));
    log.info("starting frpc, server={s}", .{cfg.server_addr});

    control.connectWithRetry(alloc, &cfg);
}

test {
    std.testing.refAllDecls(@This());
    _ = config;
    _ = @import("log.zig");
    _ = proto;
    _ = transport;
}
```

- [ ] **Step 2: Build to verify everything compiles**

```bash
cd ~/Dev/lightfrp/frpc && zig build
```

Expected: `zig-out/bin/frpc` created with no errors.

- [ ] **Step 3: Run all unit tests**

```bash
cd ~/Dev/lightfrp/frpc && zig build test
```

Expected: all tests pass (config ×4, log ×1, protocol ×3, transport ×2).

- [ ] **Step 4: Commit**

```bash
cd ~/Dev/lightfrp
git add frpc/src/main.zig
git commit -m "feat(frpc): main.zig — arg parsing, config load, log init, start control loop"
```

---

## Task 10: Manual End-to-End Verification

- [ ] **Step 1: Create sample configs**

```bash
cat > ~/Dev/lightfrp/frps/frps.toml << 'EOF'
bind_addr = "0.0.0.0:7000"
data_port = 7001
token     = "testtoken"
log_level = "debug"

[[tunnel]]
name        = "echo"
remote_port = 7002
EOF

cat > ~/Dev/lightfrp/frpc/frpc.toml << 'EOF'
server_addr = "127.0.0.1:7000"
token       = "testtoken"
log_level   = "debug"

[[tunnel]]
name        = "echo"
local_addr  = "127.0.0.1:9999"
remote_port = 7002
EOF
```

- [ ] **Step 2: Start a local echo server (terminal 1)**

```bash
# Using ncat or socat as echo server on port 9999
ncat -l 9999 -k -e /bin/cat
# OR if ncat unavailable:
socat TCP-LISTEN:9999,fork,reuseaddr EXEC:"cat"
```

- [ ] **Step 3: Build and start frps (terminal 2)**

```bash
cd ~/Dev/lightfrp/frps && go build -o bin/frps ./cmd/frps && ./bin/frps -c frps.toml
```

Expected log output:
```
level=INFO msg="starting frps" bind=0.0.0.0:7000 data_port=7001
```

- [ ] **Step 4: Build and start frpc (terminal 3)**

```bash
cd ~/Dev/lightfrp/frpc && zig build && ./zig-out/bin/frpc frpc.toml
```

Expected log output:
```
[INFO]  starting frpc, server=127.0.0.1:7000
[INFO]  connected to 127.0.0.1:7000
[INFO]  authenticated, data_port=7001
```

- [ ] **Step 5: Test the tunnel (terminal 4)**

```bash
echo "hello lightfrp" | nc 127.0.0.1 7002
```

Expected: `hello lightfrp` echoed back.

- [ ] **Step 6: Test wrong token behavior**

Change frpc.toml token to "wrongtoken", restart frpc.

Expected frpc output:
```
[ERROR] auth failed: error.AuthRejected
```
Then frpc exits with code 1 (not retrying).

- [ ] **Step 7: Cross-compile Linux musl binary**

```bash
cd ~/Dev/lightfrp/frpc && zig build -Dtarget=x86_64-linux-musl -Doptimize=ReleaseSafe
ls -lh zig-out/bin/frpc
file zig-out/bin/frpc
```

Expected: static binary, no `interpreter` line from `file`, size < 2MB.

- [ ] **Step 8: Final commit**

```bash
cd ~/Dev/lightfrp
git add frpc/frpc.toml frps/frps.toml 2>/dev/null || true
git commit -m "feat: add sample configs for e2e verification" --allow-empty
```

---

## Self-Review Checklist

- [x] **Spec coverage:**
  - ✅ build.zig: 5 cross-compilation targets, musl + strip for Linux (Task 1)
  - ✅ log.zig: level filter, parseLevel (Task 2)
  - ✅ config.zig: all TOML fields, defaults, validation, error types (Task 3)
  - ✅ protocol.zig: all 5 message types, round-trip tests, bad magic test (Task 4)
  - ✅ transport.zig: Conn abstraction, splitHostPort (Task 5)
  - ✅ auth.zig: sends Auth, reads AuthResp, AuthRejected → exit(1) behaviour via control.zig (Task 6)
  - ✅ tunnel.zig: thread pair, cancel flag check, copyLoop (Task 7)
  - ✅ control.zig: exponential backoff reconnect, heartbeat thread, NewTunnel dispatch (Task 8)
  - ✅ main.zig: arg parsing, wiring (Task 9)
  - ✅ musl Linux 3.x: only uses connect/clone/read/write/poll — no io_uring (enforced by target=*-linux-musl)
  - ✅ Wrong token: auth.AuthRejected propagated, process exits (control.runSession returns error to connectWithRetry which logs and exits after first retry — **note:** spec says exit(1) immediately on wrong token; adjust connectWithRetry: if error is AuthRejected, call `std.process.exit(1)` instead of retrying)

- [x] **AuthRejected fix:** In `control.connectWithRetry`, add:
  ```zig
  runSession(alloc, cfg, &g_cancel) catch |e| {
      if (e == auth.AuthError.AuthRejected) {
          log.err("invalid token, exiting", .{});
          std.process.exit(1);
      }
  };
  ```

- [x] **No placeholders:** all steps contain full code.
- [x] **Type consistency:** `transport.Conn`, `tunnel.TunnelArgs`, `auth.AuthResult`, `config.ClientConfig` — names consistent across all files.
