const std = @import("std");
const log_mod = @import("log.zig");

pub fn main() void {
    std.debug.print("frpc stub\n", .{});
}

test {
    std.testing.refAllDecls(@This());
    _ = log_mod;
}
