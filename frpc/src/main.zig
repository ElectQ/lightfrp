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
