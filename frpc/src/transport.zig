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

    /// Shut down the write half of the connection so the peer receives EOF
    /// without fully closing the socket (the read half stays open).
    pub fn closeWrite(self: *Conn) void {
        std.posix.shutdown(self.stream.handle, .send) catch {};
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

test "splitHostPort domain" {
    const r = try splitHostPort("example.com:9000");
    try std.testing.expectEqualStrings("example.com", r.host);
    try std.testing.expectEqual(@as(u16, 9000), r.port);
}
