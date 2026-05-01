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

/// Encode a Message into a newly allocated byte slice. Caller owns the returned slice.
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

/// Decode one Message by reading from reader. String fields point into allocated payload (owned by alloc).
pub fn decode(alloc: std.mem.Allocator, reader: anytype) anyerror!Message {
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

        // Use an arena so the payload buffer allocated inside decode is freed together.
        var arena = std.heap.ArenaAllocator.init(alloc);
        defer arena.deinit();

        var stream = std.io.fixedBufferStream(encoded);
        const decoded = try decode(arena.allocator(), stream.reader());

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
