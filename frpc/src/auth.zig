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
