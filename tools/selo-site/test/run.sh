#!/bin/sh
# End-to-end test runner for the Selo site tooling.
#
#   tools/selo-site/test/run.sh
#
# 1. Runs the Zig unit tests (server helpers + Ed25519 kernel vectors).
# 2. Builds the release server and the WASM kernel (landing/verify.wasm).
# 3. Serves landing/ on a local port (plus /internal when the gitignored
#    .internal-docs/audit-site directory is present).
# 4. Runs the Playwright smoke suites against it, then stops the server.
#
# Environment:
#   PORT             port to serve on (default 8931)
#   PLAYWRIGHT_PATH  directory of the playwright package if not resolvable
#   CHROME_PATH      browser executable (default: local Chrome or bundled Chromium)

set -eu

here=$(cd "$(dirname "$0")" && pwd)
tool=$(cd "$here/.." && pwd)
root=$(cd "$tool/../.." && pwd)
port="${PORT:-8931}"
base="http://127.0.0.1:${port}"

echo "== zig build test"
(cd "$tool" && zig build test --summary all)

echo "== zig build --release=safe"
(cd "$tool" && zig build --release=safe)
# The copied kernel inherits the build artifact's executable bit; keep the
# served asset a plain data file.
chmod 644 "$root/landing/verify.wasm" 2>/dev/null || true

mount_args=""
if [ -d "$root/.internal-docs/audit-site" ]; then
  mount_args="--mount /internal=$root/.internal-docs/audit-site"
fi

echo "== serving $root/landing on $base"
# shellcheck disable=SC2086
"$tool/zig-out/bin/selo-site" --root "$root/landing" --port "$port" $mount_args &
server_pid=$!
trap 'kill "$server_pid" 2>/dev/null || true' EXIT INT TERM

i=0
until curl -fsS --noproxy '*' "$base/__health" >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -gt 50 ]; then
    echo "server did not become healthy on $base" >&2
    exit 1
  fi
  sleep 0.1
done

status=0
echo "== public site tests"
BASE_URL="$base" node "$here/public.test.mjs" || status=1
echo "== internal pages tests"
BASE_URL="$base" node "$here/internal.test.mjs" || status=1
echo "== cross-language crypto vectors"
BASE_URL="$base" node "$here/crypto.test.mjs" || status=1

exit "$status"
