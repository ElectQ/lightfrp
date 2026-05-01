const std = @import("std");

pub fn main() void {
    std.debug.print("frpc stub\n", .{});
}

test {
    std.testing.refAllDecls(@This());
}
