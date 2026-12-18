const std = @import("std");

pub fn build(b: *std.Build) void {
    const target = b.standardTargetOptions(.{});
    const optimize = b.standardOptimizeOption(.{ .preferred_optimize_mode = .ReleaseSafe });

    // 1) Host static server for landing/
    const site = b.addExecutable(.{
        .name = "selo-site",
        .root_module = b.createModule(.{
            .root_source_file = b.path("src/main.zig"),
            .target = target,
            .optimize = optimize,
        }),
    });
    b.installArtifact(site);

    // 2) Ed25519 verification kernel, compiled to wasm32-freestanding and
    //    installed into landing/ as verify.wasm (served by the site).
    const wasm_target = b.resolveTargetQuery(.{
        .cpu_arch = .wasm32,
        .os_tag = .freestanding,
    });
    const wasm = b.addExecutable(.{
        .name = "verify",
        .root_module = b.createModule(.{
            .root_source_file = b.path("src/verify.zig"),
            .target = wasm_target,
            .optimize = .ReleaseSmall,
        }),
    });
    wasm.entry = .disabled;
    wasm.rdynamic = true;

    // Copy the kernel into the site source tree so landing/verify.wasm is
    // always the freshly built module (also works with `zig build test`).
    const update_wasm = b.addUpdateSourceFiles();
    update_wasm.addCopyFileToSource(wasm.getEmittedBin(), "../../landing/verify.wasm");
    b.getInstallStep().dependOn(&update_wasm.step);

    // 3) Tests for the server and kernel sources
    const site_tests = b.addTest(.{
        .root_module = b.createModule(.{
            .root_source_file = b.path("src/main.zig"),
            .target = target,
            .optimize = optimize,
        }),
    });
    const run_site_tests = b.addRunArtifact(site_tests);
    const test_step = b.step("test", "Run selo-site unit tests");
    test_step.dependOn(&run_site_tests.step);

    const wasm_tests = b.addTest(.{
        .root_module = b.createModule(.{
            .root_source_file = b.path("src/verify.zig"),
            .target = target,
            .optimize = optimize,
        }),
    });
    const run_wasm_tests = b.addRunArtifact(wasm_tests);
    test_step.dependOn(&run_wasm_tests.step);
}
