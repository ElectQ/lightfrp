const std = @import("std");
const config    = @import("config.zig");
const log_mod   = @import("log.zig");
const proto     = @import("protocol.zig");
const transport = @import("transport.zig");
const control   = @import("control.zig");

pub fn main() void {
    std.debug.print("frpc stub\n", .{});
}

test {
    std.testing.refAllDecls(@This());
    _ = config;
    _ = log_mod;
    _ = proto;
    _ = transport;
    _ = control;
}
