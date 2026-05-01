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
    debug("hidden {s}", .{"msg"});
    info("hidden {s}", .{"msg"});
    warn("shown {s}", .{"msg"});
    err("shown {s}", .{"msg"});
    setLevel(.info); // reset
}
