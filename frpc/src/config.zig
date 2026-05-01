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
