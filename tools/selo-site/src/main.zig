//! selo-site — static file server for the Selo landing site, written in Zig.
//!
//! Usage:
//!   selo-site [--root landing] [--mount /internal=.internal-docs/audit-site]
//!             [--host 127.0.0.1] [--port 8080]
//!
//! Serves files from `--root` with strict path validation (no `..`, no hidden
//! segments, no NUL/backslash, percent-decoded once), clean URLs (`/verify`
//! resolves to `verify.html`), MIME types for the site's asset set, and
//! `GET`/`HEAD` only. `--mount <prefix>=<dir>` maps an extra directory under a
//! URL prefix (e.g. private internal pages that live outside the public site),
//! which can still reference `/site.css` and `/fonts/*` from the main root.
//! `GET /__health` returns a small JSON liveness document.
//!
//! Run from the repository root so the default `--root landing` resolves.

const std = @import("std");
const Io = std.Io;
const mem = std.mem;

const max_file_size: usize = 16 * 1024 * 1024;
const max_path_len: usize = 2048;

/// Mirrors landing/_headers: same policy for the dev server and static hosts.
const csp_value = "default-src 'self'; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' https://c1.run; form-action 'self' https://c1.run; frame-ancestors 'none'; base-uri 'self'; object-src 'none'";
const permissions_policy_value = "camera=(), microphone=(), geolocation=(), payment=(), usb=()";

const Options = struct {
    root: []const u8 = "landing",
    host: []const u8 = "127.0.0.1",
    port: u16 = 8080,
};

fn usage(io: Io) noreturn {
    Io.File.stdout().writeStreamingAll(io,
        \\selo-site — static server for the Selo landing site
        \\
        \\Usage: selo-site [options]
        \\
        \\Options:
        \\  --root <dir>             directory to serve (default: landing)
        \\  --mount <prefix>=<dir>   serve <dir> under URL <prefix> (repeatable)
        \\  --host <ip>              address to bind (default: 127.0.0.1)
        \\  --port <n>               port to listen on (default: 8080, 0 = ephemeral)
        \\  -h, --help               show this help
        \\
    ) catch {};
    std.process.exit(0);
}

fn fatal(io: Io, comptime fmt: []const u8, args: anytype) noreturn {
    var buf: [1024]u8 = undefined;
    const msg = std.fmt.bufPrint(&buf, fmt, args) catch "selo-site: fatal error\n";
    Io.File.stderr().writeStreamingAll(io, msg) catch {};
    std.process.exit(1);
}

pub fn main(init: std.process.Init) !void {
    const arena = init.arena.allocator();
    const gpa = init.gpa;
    const io = init.io;

    var argv = try init.minimal.args.iterateAllocator(arena);
    defer argv.deinit();
    _ = argv.skip();

    var opts: Options = .{};
    var mounts_buf: [8]Mount = undefined;
    var mount_count: usize = 0;
    while (argv.next()) |arg| {
        if (mem.eql(u8, arg, "-h") or mem.eql(u8, arg, "--help")) {
            usage(io);
        } else if (mem.eql(u8, arg, "--root")) {
            opts.root = argv.next() orelse usage(io);
        } else if (mem.eql(u8, arg, "--mount")) {
            const spec = argv.next() orelse usage(io);
            const eq = mem.indexOfScalar(u8, spec, '=') orelse
                fatal(io, "selo-site: --mount expects <prefix>=<dir>, got '{s}'\n", .{spec});
            const prefix = spec[0..eq];
            const dir_path = spec[eq + 1 ..];
            if (prefix.len < 2 or prefix[0] != '/' or prefix[prefix.len - 1] == '/' or dir_path.len == 0)
                fatal(io, "selo-site: --mount expects </prefix>=<dir>, got '{s}'\n", .{spec});
            if (mount_count >= mounts_buf.len)
                fatal(io, "selo-site: too many --mount entries (max {d})\n", .{mounts_buf.len});
            const dir = Io.Dir.cwd().openDir(io, dir_path, .{}) catch |err|
                fatal(io, "selo-site: cannot open mount dir '{s}': {t}\n", .{ dir_path, err });
            mounts_buf[mount_count] = .{ .prefix = prefix, .dir = dir };
            mount_count += 1;
        } else if (mem.eql(u8, arg, "--host")) {
            opts.host = argv.next() orelse usage(io);
        } else if (mem.eql(u8, arg, "--port")) {
            const v = argv.next() orelse usage(io);
            opts.port = std.fmt.parseInt(u16, v, 10) catch
                fatal(io, "selo-site: invalid port '{s}'\n", .{v});
        } else {
            fatal(io, "selo-site: unknown argument '{s}' (try --help)\n", .{arg});
        }
    }

    var root_dir = Io.Dir.cwd().openDir(io, opts.root, .{}) catch |err|
        fatal(io, "selo-site: cannot open root '{s}': {t}\n", .{ opts.root, err });
    defer root_dir.close(io);
    defer for (mounts_buf[0..mount_count]) |m| m.dir.close(io);

    const address = Io.net.IpAddress.parse(opts.host, opts.port) catch |err|
        fatal(io, "selo-site: invalid host '{s}': {t}\n", .{ opts.host, err });

    var http_server = address.listen(io, .{ .reuse_address = true }) catch |err|
        fatal(io, "selo-site: cannot listen on {s}:{d}: {t}\n", .{ opts.host, opts.port, err });
    defer http_server.deinit(io);

    const port = http_server.socket.address.getPort();
    const line = try std.fmt.allocPrint(arena, "selo-site serving {s} at http://{s}:{d}/\n", .{ opts.root, opts.host, port });
    Io.File.stdout().writeStreamingAll(io, line) catch {};

    var context: Context = .{
        .gpa = gpa,
        .io = io,
        .root_dir = root_dir,
        .mounts = mounts_buf[0..mount_count],
    };

    var group: Io.Group = .init;
    defer group.cancel(io);

    while (true) {
        const stream = http_server.accept(io) catch |err| switch (err) {
            error.Canceled => return,
            else => {
                std.log.err("accept failed: {t}", .{err});
                continue;
            },
        };
        group.async(io, handleConnection, .{ &context, stream });
    }
}

const Context = struct {
    gpa: mem.Allocator,
    io: Io,
    root_dir: Io.Dir,
    mounts: []const Mount,
};

const Mount = struct {
    prefix: []const u8,
    dir: Io.Dir,
};

const MountMatch = struct {
    dir: Io.Dir,
    rest: []const u8,
    prefix_len: usize,
};

/// Longest matching mount prefix for a validated absolute path, if any.
fn matchMount(mounts: []const Mount, path: []const u8) ?MountMatch {
    var best: ?MountMatch = null;
    for (mounts) |m| {
        if (path.len < m.prefix.len) continue;
        if (!mem.startsWith(u8, path, m.prefix)) continue;
        if (path.len > m.prefix.len and path[m.prefix.len] != '/') continue;
        const rest = if (path.len == m.prefix.len) "/" else path[m.prefix.len..];
        if (best == null or m.prefix.len > best.?.prefix_len) {
            best = .{ .dir = m.dir, .rest = rest, .prefix_len = m.prefix.len };
        }
    }
    return best;
}

fn handleConnection(context: *Context, stream: Io.net.Stream) void {
    const io = context.io;
    defer stream.close(io);

    // Each connection runs on a worker task from the accept group. An idle
    // keep-alive connection would pin its worker while waiting for the next
    // request; a browser opens several parallel connections per page
    // (Chromium ~6), so on a small runner the workers get exhausted and new
    // requests never complete (observed as Playwright `page.goto` timeouts).
    // Every response is therefore sent with `keep_alive = false`: one request
    // per connection, worker released immediately.

    var recv_buffer: [16 * 1024]u8 = undefined;
    var send_buffer: [16 * 1024]u8 = undefined;
    var conn_reader = stream.reader(io, &recv_buffer);
    var conn_writer = stream.writer(io, &send_buffer);
    var server = std.http.Server.init(&conn_reader.interface, &conn_writer.interface);

    while (server.reader.state == .ready) {
        var request = server.receiveHead() catch |err| switch (err) {
            error.HttpConnectionClosing => return,
            else => return,
        };
        serveRequest(&request, context) catch |err| {
            std.log.err("error serving {s}: {t}", .{ request.head.target, err });
            return;
        };
    }
}

fn serveRequest(request: *std.http.Server.Request, context: *Context) !void {
    switch (request.head.method) {
        .GET, .HEAD => {},
        else => return respondText(request, .method_not_allowed, "405 method not allowed\n", .{ .name = "allow", .value = "GET, HEAD" }),
    }

    const target = request.head.target;
    if (target.len == 0 or target[0] != '/') {
        return respondText(request, .bad_request, "400 bad request\n", null);
    }

    const raw_path = stripQuery(target);

    if (mem.eql(u8, raw_path, "/__health")) {
        return request.respond(
            "{\"ok\":true,\"server\":\"selo-site\",\"runtime\":\"zig\"}\n",
            .{ .keep_alive = false, .extra_headers = &.{
                .{ .name = "content-type", .value = "application/json; charset=utf-8" },
                .{ .name = "cache-control", .value = "no-store" },
            } },
        );
    }

    var decoded_buf: [max_path_len]u8 = undefined;
    const decoded = decodePath(raw_path, &decoded_buf) catch |err| switch (err) {
        error.TooLong => return respondText(request, .uri_too_long, "414 uri too long\n", null),
        else => return respondText(request, .bad_request, "400 bad path\n", null),
    };

    if (!pathIsSafe(decoded)) {
        return respondText(request, .bad_request, "400 bad path\n", null);
    }

    if (matchMount(context.mounts, decoded)) |m| {
        return serveFromDir(request, context, m.dir, m.rest);
    }
    return serveFromDir(request, context, context.root_dir, decoded);
}

/// Serve `abs_path` (a validated absolute URL path) from `dir`.
fn serveFromDir(request: *std.http.Server.Request, context: *Context, dir: Io.Dir, abs_path: []const u8) !void {
    var path_buf: [max_path_len]u8 = undefined;
    const rel = normalizeRelative(abs_path, &path_buf) catch {
        return respondText(request, .uri_too_long, "414 uri too long\n", null);
    };

    if (rel.len == 0) {
        // A directory request without an index file.
        return respondNotFound(request, context);
    }

    // Host config files are not content.
    if (mem.eql(u8, rel, "_headers") or mem.eql(u8, rel, "_redirects") or mem.eql(u8, rel, "wrangler.toml")) {
        return respondNotFound(request, context);
    }

    // 1) exact file, 2) clean-URL `.html` fallback for extensionless paths
    var html_buf: [max_path_len]u8 = undefined;
    const body = blk: {
        if (try loadFile(context, dir, rel)) |bytes| {
            break :blk .{ bytes, mimeFor(rel) };
        }
        if (!hasExtension(rel)) {
            const html_rel = std.fmt.bufPrint(&html_buf, "{s}.html", .{rel}) catch {
                return respondText(request, .uri_too_long, "414 uri too long\n", null);
            };
            if (try loadFile(context, dir, html_rel)) |bytes| {
                break :blk .{ bytes, "text/html; charset=utf-8" };
            }
        }
        return respondNotFound(request, context);
    };

    defer context.gpa.free(body[0]);

    const cache_control: []const u8 = if (mem.startsWith(u8, body[1], "text/html"))
        "no-cache"
    else
        "public, max-age=600";

    var headers: [7]std.http.Header = .{
        .{ .name = "content-type", .value = body[1] },
        .{ .name = "cache-control", .value = cache_control },
        .{ .name = "x-content-type-options", .value = "nosniff" },
        .{ .name = "referrer-policy", .value = "strict-origin-when-cross-origin" },
        .{ .name = "x-frame-options", .value = "DENY" },
        .{ .name = "permissions-policy", .value = permissions_policy_value },
        .{ .name = "content-security-policy", .value = csp_value },
    };

    try request.respond(body[0], .{ .keep_alive = false, .extra_headers = &headers });
}

fn respondText(
    request: *std.http.Server.Request,
    status: std.http.Status,
    body: []const u8,
    extra: ?std.http.Header,
) !void {
    var headers_buf: [4]std.http.Header = undefined;
    headers_buf[0] = .{ .name = "content-type", .value = "text/plain; charset=utf-8" };
    headers_buf[1] = .{ .name = "cache-control", .value = "no-store" };
    headers_buf[2] = .{ .name = "x-content-type-options", .value = "nosniff" };
    var count: usize = 3;
    if (extra) |h| {
        headers_buf[count] = h;
        count += 1;
    }
    try request.respond(body, .{
        .status = status,
        .keep_alive = false,
        .extra_headers = headers_buf[0..count],
    });
}

/// 404: serve the site's `404.html` from the main root when present, else text.
fn respondNotFound(request: *std.http.Server.Request, context: *Context) !void {
    if (try loadFile(context, context.root_dir, "404.html")) |page| {
        defer context.gpa.free(page);
        var headers: [7]std.http.Header = .{
            .{ .name = "content-type", .value = "text/html; charset=utf-8" },
            .{ .name = "cache-control", .value = "no-store" },
            .{ .name = "x-content-type-options", .value = "nosniff" },
            .{ .name = "referrer-policy", .value = "strict-origin-when-cross-origin" },
            .{ .name = "x-frame-options", .value = "DENY" },
            .{ .name = "permissions-policy", .value = permissions_policy_value },
            .{ .name = "content-security-policy", .value = csp_value },
        };
        return request.respond(page, .{ .status = .not_found, .keep_alive = false, .extra_headers = &headers });
    }
    return respondText(request, .not_found, "404 not found\n", null);
}

fn loadFile(context: *Context, dir: Io.Dir, rel: []const u8) !?[]u8 {
    return dir.readFileAlloc(
        context.io,
        rel,
        context.gpa,
        .limited(max_file_size),
    ) catch |err| switch (err) {
        error.FileNotFound,
        error.NotDir,
        error.AccessDenied,
        error.IsDir,
        => return null,
        else => return err,
    };
}

fn stripQuery(target: []const u8) []const u8 {
    var end = target.len;
    for (target, 0..) |c, i| {
        if (c == '?' or c == '#') {
            end = i;
            break;
        }
    }
    return target[0..end];
}

fn hexVal(c: u8) ?u8 {
    return switch (c) {
        '0'...'9' => c - '0',
        'a'...'f' => c - 'a' + 10,
        'A'...'F' => c - 'A' + 10,
        else => null,
    };
}

fn decodePath(raw: []const u8, out: []u8) ![]const u8 {
    var i: usize = 0;
    var o: usize = 0;
    while (i < raw.len) {
        const c = raw[i];
        if (c == '%') {
            if (i + 2 >= raw.len) return error.BadPath;
            const hi = hexVal(raw[i + 1]) orelse return error.BadPath;
            const lo = hexVal(raw[i + 2]) orelse return error.BadPath;
            const b = (hi << 4) | lo;
            if (b == 0) return error.BadPath;
            if (o >= out.len) return error.TooLong;
            out[o] = b;
            o += 1;
            i += 3;
        } else {
            if (c == 0 or c == '\\') return error.BadPath;
            if (o >= out.len) return error.TooLong;
            out[o] = c;
            o += 1;
            i += 1;
        }
    }
    return out[0..o];
}

/// Reject `..`, `.` and hidden segments, and backslash/NUL anywhere.
fn pathIsSafe(decoded: []const u8) bool {
    if (decoded.len == 0 or decoded[0] != '/') return false;
    var it = mem.splitScalar(u8, decoded, '/');
    while (it.next()) |seg| {
        if (seg.len == 0) continue;
        if (seg[0] == '.') return false;
        for (seg) |c| {
            if (c == 0 or c == '\\') return false;
        }
    }
    return true;
}

/// Turn a validated absolute URL path into a path relative to the root.
/// Returns "" when the path names a directory with no index.
fn normalizeRelative(decoded: []const u8, buf: []u8) ![]const u8 {
    const trimmed = mem.trimStart(u8, decoded, "/");
    if (trimmed.len == 0) {
        return std.fmt.bufPrint(buf, "index.html", .{});
    }
    if (decoded[decoded.len - 1] == '/') {
        return std.fmt.bufPrint(buf, "{s}index.html", .{trimmed});
    }
    // Collapse duplicate slashes.
    var o: usize = 0;
    var prev_slash = false;
    for (trimmed) |c| {
        if (c == '/') {
            if (prev_slash) continue;
            prev_slash = true;
        } else {
            prev_slash = false;
        }
        if (o >= buf.len) return error.NoSpaceLeft;
        buf[o] = c;
        o += 1;
    }
    return buf[0..o];
}

fn hasExtension(rel: []const u8) bool {
    const base = if (mem.lastIndexOfScalar(u8, rel, '/')) |i| rel[i + 1 ..] else rel;
    return mem.lastIndexOfScalar(u8, base, '.') != null;
}

fn mimeFor(rel: []const u8) []const u8 {
    const ext = if (mem.lastIndexOfScalar(u8, rel, '.')) |i| rel[i + 1 ..] else "";
    if (eqlIgnoreCase(ext, "html") or eqlIgnoreCase(ext, "htm")) return "text/html; charset=utf-8";
    if (eqlIgnoreCase(ext, "css")) return "text/css; charset=utf-8";
    if (eqlIgnoreCase(ext, "js") or eqlIgnoreCase(ext, "mjs")) return "text/javascript; charset=utf-8";
    if (eqlIgnoreCase(ext, "wasm")) return "application/wasm";
    if (eqlIgnoreCase(ext, "json")) return "application/json; charset=utf-8";
    if (eqlIgnoreCase(ext, "txt")) return "text/plain; charset=utf-8";
    if (eqlIgnoreCase(ext, "xml")) return "application/xml; charset=utf-8";
    if (eqlIgnoreCase(ext, "woff2")) return "font/woff2";
    if (eqlIgnoreCase(ext, "woff")) return "font/woff";
    if (eqlIgnoreCase(ext, "png")) return "image/png";
    if (eqlIgnoreCase(ext, "jpg") or eqlIgnoreCase(ext, "jpeg")) return "image/jpeg";
    if (eqlIgnoreCase(ext, "svg")) return "image/svg+xml";
    if (eqlIgnoreCase(ext, "ico")) return "image/x-icon";
    if (eqlIgnoreCase(ext, "webmanifest")) return "application/manifest+json";
    if (eqlIgnoreCase(ext, "map")) return "application/json; charset=utf-8";
    return "application/octet-stream";
}

fn eqlIgnoreCase(a: []const u8, b: []const u8) bool {
    if (a.len != b.len) return false;
    for (a, b) |x, y| {
        if (std.ascii.toLower(x) != std.ascii.toLower(y)) return false;
    }
    return true;
}

test "pathIsSafe rejects traversal and hidden segments" {
    var buf: [64]u8 = undefined;
    try std.testing.expect(pathIsSafe("/index.html"));
    try std.testing.expect(pathIsSafe("/fonts/red-hat-mono.woff2"));
    try std.testing.expect(!pathIsSafe("/../etc/passwd"));
    try std.testing.expect(!pathIsSafe("/fonts/../index.html"));
    try std.testing.expect(!pathIsSafe("/.git/config"));
    try std.testing.expect(!pathIsSafe("/a\\b"));
    try std.testing.expect(!pathIsSafe("index.html"));
    // encoded traversal is caught after decoding
    try std.testing.expect(!pathIsSafe(try decodePath("/%2e%2e/x", &buf)));
    try std.testing.expect(!pathIsSafe(try decodePath("/fonts/%2e%2e/x", &buf)));
}

test "decodePath handles percent escapes" {
    var buf: [64]u8 = undefined;
    try std.testing.expectEqualStrings("/a b", try decodePath("/a%20b", &buf));
    try std.testing.expectError(error.BadPath, decodePath("/%zz", &buf));
    try std.testing.expectError(error.BadPath, decodePath("/%00", &buf));
}

test "normalizeRelative resolves clean URLs" {
    var buf: [64]u8 = undefined;
    try std.testing.expectEqualStrings("index.html", try normalizeRelative("/", &buf));
    try std.testing.expectEqualStrings("verify.html", try normalizeRelative("/verify.html", &buf));
    try std.testing.expectEqualStrings("fonts/x.woff2", try normalizeRelative("/fonts//x.woff2", &buf));
    try std.testing.expectEqualStrings("fonts/index.html", try normalizeRelative("/fonts/", &buf));
}

test "mimeFor covers site assets" {
    try std.testing.expectEqualStrings("application/wasm", mimeFor("verify.wasm"));
    try std.testing.expectEqualStrings("font/woff2", mimeFor("fonts/a.woff2"));
    try std.testing.expectEqualStrings("text/html; charset=utf-8", mimeFor("verify.html"));
    try std.testing.expectEqualStrings("text/javascript; charset=utf-8", mimeFor("verify-core.js"));
}

test "matchMount picks the longest prefix and respects segment boundaries" {
    const fake_a: Io.Dir = undefined;
    const fake_b: Io.Dir = undefined;
    const mounts = [_]Mount{
        .{ .prefix = "/internal", .dir = fake_a },
        .{ .prefix = "/internal/deep", .dir = fake_b },
    };
    try std.testing.expect(matchMount(&mounts, "/internal") != null);
    try std.testing.expectEqualStrings("/", matchMount(&mounts, "/internal").?.rest);
    try std.testing.expectEqualStrings("/audit.html", matchMount(&mounts, "/internal/audit.html").?.rest);
    try std.testing.expectEqualStrings("/x.html", matchMount(&mounts, "/internal/deep/x.html").?.rest);
    try std.testing.expect(matchMount(&mounts, "/internalx/audit.html") == null);
    try std.testing.expect(matchMount(&mounts, "/") == null);
}
