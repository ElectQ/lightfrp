const std = @import("std");
const transport = @import("transport.zig");
const log       = @import("log.zig");

const COPY_BUF_SIZE = 64 * 1024;

const BridgeArgs = struct {
    src: transport.Conn,
    dst: transport.Conn,
    cancel: *std.atomic.Value(bool),
    done: *std.atomic.Value(u32),
};

fn copyLoop(args: *BridgeArgs) void {
    var buf: [COPY_BUF_SIZE]u8 = undefined;
    defer _ = args.done.fetchAdd(1, .release);
    while (!args.cancel.load(.acquire)) {
        const n = args.src.read(&buf) catch break;
        if (n == 0) break;
        args.dst.writeAll(buf[0..n]) catch break;
    }
    // Half-close the destination write side so the peer gets EOF in that direction
    // while the sibling thread can still drain data coming back the other way.
    args.dst.closeWrite();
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

    const alloc = std.heap.page_allocator;
    const fwd = alloc.create(BridgeArgs) catch { remote.close(); local.close(); return; };
    const rev = alloc.create(BridgeArgs) catch { remote.close(); local.close(); alloc.destroy(fwd); return; };
    fwd.* = .{ .src = remote, .dst = local,  .cancel = args.cancel, .done = &done };
    rev.* = .{ .src = local,  .dst = remote, .cancel = args.cancel, .done = &done };

    const t1 = std.Thread.spawn(.{}, copyLoop, .{fwd}) catch {
        remote.close(); local.close();
        alloc.destroy(fwd); alloc.destroy(rev);
        return;
    };
    const t2 = std.Thread.spawn(.{}, copyLoop, .{rev}) catch {
        remote.close(); local.close();
        t1.join(); alloc.destroy(fwd); alloc.destroy(rev);
        return;
    };
    t1.join();
    t2.join();
    // Both half-closes have been sent; now fully close both connections.
    remote.close();
    local.close();
    alloc.destroy(fwd);
    alloc.destroy(rev);
    log.debug("tunnel {d}: bridge finished", .{args.tunnel_id});
}
