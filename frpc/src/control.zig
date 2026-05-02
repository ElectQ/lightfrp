const std    = @import("std");
const proto  = @import("protocol.zig");
const auth   = @import("auth.zig");
const tunnel = @import("tunnel.zig");
const transport = @import("transport.zig");
const log    = @import("log.zig");
const config = @import("config.zig");

const HEARTBEAT_INTERVAL_NS: u64 = 30 * std.time.ns_per_s;
const HEARTBEAT_TICK_NS:     u64 = 250 * std.time.ns_per_ms;

const HeartbeatArgs = struct {
    conn:   *transport.Conn,
    mutex:  *std.Thread.Mutex,
    cancel: *std.atomic.Value(bool),
    alloc:  std.mem.Allocator,
};

fn heartbeatThread(args: *HeartbeatArgs) void {
    const alloc = args.alloc;
    var elapsed: u64 = 0;
    while (!args.cancel.load(.acquire)) {
        std.time.sleep(HEARTBEAT_TICK_NS);
        elapsed += HEARTBEAT_TICK_NS;
        if (elapsed < HEARTBEAT_INTERVAL_NS) continue;
        elapsed = 0;
        if (args.cancel.load(.acquire)) break;
        const encoded = proto.encode(alloc, .{ .heartbeat = .{} }) catch break;
        defer alloc.free(encoded);
        args.mutex.lock();
        args.conn.writeAll(encoded) catch {
            args.mutex.unlock();
            break;
        };
        args.mutex.unlock();
    }
}

fn findLocalAddr(cfg: *const config.ClientConfig, remote_port: u16) []const u8 {
    for (cfg.tunnels) |t| {
        if (t.remote_port == remote_port) return t.local_addr;
    }
    return "127.0.0.1:0"; // fallback; tunnel.handle will log the error
}

/// Run the full control loop for one connection attempt.
fn runSession(
    alloc: std.mem.Allocator,
    cfg: *const config.ClientConfig,
    g_cancel: *std.atomic.Value(bool),
) !void {
    const hp = try transport.splitHostPort(cfg.server_addr);
    var conn = try transport.Conn.connect(hp.host, hp.port);
    defer conn.close();

    log.info("connected to {s}", .{cfg.server_addr});

    // authenticate — handle AuthRejected here so connectWithRetry can detect it
    const auth_result = auth.authenticate(alloc, &conn, cfg.token) catch |e| {
        log.err("auth failed: {}", .{e});
        return e;
    };

    log.info("authenticated, data_port={d}", .{auth_result.data_port});

    var write_mutex = std.Thread.Mutex{};
    var hb_cancel = std.atomic.Value(bool).init(false);
    var hb_args = HeartbeatArgs{
        .conn   = &conn,
        .mutex  = &write_mutex,
        .cancel = &hb_cancel,
        .alloc  = alloc,
    };
    const hb_thread = try std.Thread.spawn(.{}, heartbeatThread, .{&hb_args});
    defer {
        hb_cancel.store(true, .release);
        hb_thread.join();
    }

    // Message dispatch loop
    while (!g_cancel.load(.acquire)) {
        const msg = proto.decode(alloc, conn.reader()) catch {
            log.warn("control channel read error", .{});
            break;
        };

        switch (msg) {
            .new_tunnel => |nt| {
                log.info("new tunnel request: id={d} port={d}", .{ nt.tunnel_id, nt.remote_port });
                const t_args = tunnel.TunnelArgs{
                    .server_host = hp.host,
                    .data_port   = auth_result.data_port,
                    .local_addr  = findLocalAddr(cfg, nt.remote_port),
                    .tunnel_id   = nt.tunnel_id,
                    .cancel      = g_cancel,
                };
                _ = std.Thread.spawn(.{}, tunnel.handle, .{t_args}) catch |e| {
                    log.warn("failed to spawn tunnel thread: {}", .{e});
                };
            },
            .heartbeat_resp => {},
            else => log.debug("unexpected message in control loop", .{}),
        }
    }
}

/// Entry point: connect with exponential backoff. Blocks until process exit.
pub fn connectWithRetry(alloc: std.mem.Allocator, cfg: *const config.ClientConfig) void {
    var delay_s: u32 = cfg.reconnect.base_delay_s;

    while (true) {
        // Allocate a fresh cancel flag per session so tunnel threads from a prior
        // session never see their cancel pointer reset to false by the next session.
        // The flag is intentionally not freed: tunnel threads may still be checking
        // it after this session ends, and reconnects are rare enough that the leak
        // is negligible for process-lifetime operation.
        const session_cancel = alloc.create(std.atomic.Value(bool)) catch {
            log.err("OOM allocating session cancel", .{});
            std.process.exit(1);
        };
        session_cancel.* = std.atomic.Value(bool).init(false);

        runSession(alloc, cfg, session_cancel) catch |e| {
            if (e == error.AuthRejected) {
                log.err("invalid token, exiting", .{});
                std.process.exit(1);
            }
        };

        session_cancel.store(true, .release);

        log.warn("disconnected, retrying in {d}s", .{delay_s});
        std.time.sleep(@as(u64, delay_s) * std.time.ns_per_s);

        delay_s = @min(delay_s * 2, cfg.reconnect.max_delay_s);
    }
}
