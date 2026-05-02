const std = @import("std");

pub fn build(b: *std.Build) void {
    const target = b.standardTargetOptions(.{});
    const optimize = b.standardOptimizeOption(.{});

    const exe = b.addExecutable(.{
        .name = "frpc",
        .root_source_file = b.path("src/main.zig"),
        .target = target,
        .optimize = optimize,
    });
    b.installArtifact(exe);

    const run_cmd = b.addRunArtifact(exe);
    run_cmd.step.dependOn(b.getInstallStep());
    const run_step = b.step("run", "Run frpc");
    run_step.dependOn(&run_cmd.step);

    // Unit tests
    const unit_tests = b.addTest(.{
        .root_source_file = b.path("src/main.zig"),
        .target = target,
        .optimize = optimize,
    });
    const test_step = b.step("test", "Run unit tests");
    test_step.dependOn(&b.addRunArtifact(unit_tests).step);

    // Release: build for all targets
    const release_step = b.step("release", "Build release binaries for all targets");
    const release_targets: []const std.Target.Query = &.{
        .{ .cpu_arch = .x86_64,  .os_tag = .linux,   .abi = .musl },
        .{ .cpu_arch = .aarch64, .os_tag = .linux,   .abi = .musl },
        .{ .cpu_arch = .x86_64,  .os_tag = .windows, .abi = .gnu  },
        .{ .cpu_arch = .x86_64,  .os_tag = .macos                 },
        .{ .cpu_arch = .aarch64, .os_tag = .macos                 },
    };
    for (release_targets) |rt| {
        const resolved = b.resolveTargetQuery(rt);
        const cross_exe = b.addExecutable(.{
            .name = b.fmt("frpc-{s}-{s}", .{
                @tagName(rt.cpu_arch.?),
                @tagName(rt.os_tag.?),
            }),
            .root_source_file = b.path("src/main.zig"),
            .target = resolved,
            .optimize = .ReleaseSafe,
        });
        cross_exe.root_module.strip = true;
        const install_art = b.addInstallArtifact(cross_exe, .{});
        release_step.dependOn(&install_art.step);
    }
}
