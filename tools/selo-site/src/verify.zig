//! Selo receipt verification kernel, compiled to WebAssembly (wasm32-freestanding).
//!
//! Exports:
//!   selo_alloc(len) -> ptr|null     allocate scratch bytes in wasm memory
//!   selo_free(ptr, len)             free scratch bytes
//!   selo_verify(canon, len, sig, pub) -> 1 valid / 0 invalid
//!   selo_sha256(ptr, len, out32)    SHA-256 digest
//!
//! The canonical JSON is built by the caller (verify-core.js) to mirror
//! internal/receipt.CanonicalJSON; this module performs the Ed25519
//! verification with strict (cofactorless) checks, matching Go's
//! crypto/ed25519.Verify.

const std = @import("std");
const builtin = @import("builtin");
const Ed25519 = std.crypto.sign.Ed25519;
const Sha256 = std.crypto.hash.sha2.Sha256;

const is_wasm = builtin.target.cpu.arch == .wasm32 and builtin.os.tag == .freestanding;
const allocator = if (is_wasm) std.heap.wasm_allocator else std.heap.page_allocator;

export fn selo_alloc(len: u32) ?[*]u8 {
    const slice = allocator.alloc(u8, len) catch return null;
    return slice.ptr;
}

export fn selo_free(ptr: [*]u8, len: u32) void {
    allocator.free(ptr[0..len]);
}

export fn selo_verify(
    canon_ptr: [*]const u8,
    canon_len: u32,
    sig_ptr: [*]const u8,
    pub_ptr: [*]const u8,
) i32 {
    const sig = Ed25519.Signature.fromBytes(sig_ptr[0..64].*);
    const pk = Ed25519.PublicKey.fromBytes(pub_ptr[0..32].*) catch return 0;
    sig.verifyStrict(canon_ptr[0..canon_len], pk) catch return 0;
    return 1;
}

export fn selo_sha256(ptr: [*]const u8, len: u32, out: [*]u8) void {
    var h = Sha256.init(.{});
    h.update(ptr[0..len]);
    h.final(out[0..32]);
}

fn hexN(comptime N: usize, comptime s: []const u8) [N]u8 {
    @setEvalBranchQuota(10000);
    var out: [N]u8 = undefined;
    for (0..N) |i| {
        const hi = std.fmt.charToDigit(s[i * 2], 16) catch unreachable;
        const lo = std.fmt.charToDigit(s[i * 2 + 1], 16) catch unreachable;
        out[i] = (hi << 4) | lo;
    }
    return out;
}

test "RFC 8032 test vector 1 (empty message) verifies" {
    const pubkey = hexN(32, "d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a");
    const sig = hexN(64, "e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b");
    const msg = [_]u8{};
    try std.testing.expectEqual(@as(i32, 1), selo_verify(&msg, 0, &sig, &pubkey));
    // one flipped message byte must fail
    const bad = [_]u8{'x'};
    try std.testing.expectEqual(@as(i32, 0), selo_verify(&bad, 1, &sig, &pubkey));
    // one flipped signature byte must fail
    var bad_sig = sig;
    bad_sig[0] ^= 0x01;
    try std.testing.expectEqual(@as(i32, 0), selo_verify(&msg, 0, &bad_sig, &pubkey));
    // a different public key must fail
    var bad_pub = pubkey;
    bad_pub[31] ^= 0x80;
    try std.testing.expectEqual(@as(i32, 0), selo_verify(&msg, 0, &sig, &bad_pub));
}

test "selo_sha256 matches NIST vector for 'abc'" {
    const msg = "abc";
    var out: [32]u8 = undefined;
    selo_sha256(msg.ptr, msg.len, &out);
    const want = hexN(32, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
    try std.testing.expectEqualSlices(u8, &want, &out);
}

test "alloc/free roundtrip" {
    const p = selo_alloc(64) orelse return error.OutOfMemory;
    @memset(p[0..64], 0xAB);
    try std.testing.expectEqual(@as(u8, 0xAB), p[63]);
    selo_free(p, 64);
}
