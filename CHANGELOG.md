# Changelog

All notable changes to Selo are documented here. Format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); versioning is semver-ish
for an early project — breaking config or receipt-schema changes bump the minor.

## [Unreleased]

## [0.10.0] — 2026-12-20

### Added

- **Key lifecycle: multi-key trust, rotation and revocation.** `~/.selo/trust-store.json`
  holds pinned public keys with `active`, `rotated` and `revoked` states. New
  commands: `selo keys trust`, `list`, `revoke` and `rotate`. `selo verify`
  applies the store automatically when it exists: a revoked key fails a
  receipt even when its signature is mathematically valid, while a rotated key
  stays valid for historical receipts. `--require-trusted-signer` rejects keys
  absent from the store; `--trust-store` points at a shared store.
- **`selo verify serve` — a local verification and receipt-query API.** `POST
  /verify` verifies a receipt or DSSE envelope; `GET /receipts` filters the
  archive by task, verdict, key id and time; `GET /receipts/{id}` returns one
  receipt. Loopback by default, bearer token required off-loopback, explicit
  CORS allowlist, 1 MiB body cap, no-store headers and server timeouts.
- **SCITT Signed Statement export.** `selo receipt scitt` wraps a receipt in an
  RFC 9943 COSE_Sign1 Signed Statement; `selo receipt scitt-verify` checks the
  COSE signature, CWT claims and inner receipt. The profile is documented in
  `docs/scitt-profile.md`. It explicitly does **not** claim a Transparency
  Service Receipt, inclusion proof, or a nonexistent IETF "Agent Record" standard.
- **Crypto review pack.** Deterministic Go-generated RFC 8032 and SHA-256
  vectors (`tools/selo-site/test/crypto-vectors.json`) are cross-checked
  against the Zig WASM kernel in a new Playwright suite. The scope, threat
  model, claims, non-claims and reviewer checklist live in
  `docs/crypto-review/README.md`. The kernel is prepared for review, not audited.

### Changed

- `selo verify` gained `key_trust_state`, `key_trust_ok` and `key_trust_reason`
  in its JSON output. Verification now takes an explicit options value
  internally, so concurrent API requests cannot affect each other's gates.

## [0.9.0] — 2026-12-20

### Changed

- **The default signer is now outside the agent's trust domain.** `selo run`
  fails closed unless `SELO_SIGNER=command` is configured: a file or keychain
  key lives where a YOLO agent can read it, so a receipt signed with it is only
  attribution evidence (ADR-008). Local work can opt down explicitly with
  `--allow-file-signer` (attribution-only) or `--dev` (ephemeral, stamped in
  the receipt). Projects can pin the policy with `forge.signer_policy:
  isolated|attributable` in `config/selo.yaml`; `selo init` writes `isolated`.
  `selo yolo` propagates its `--allow-file-signer` acknowledgement to the run
  policy, so it is not gated twice.


## [0.8.2] — 2026-12-19

### Added

- **CI-witness signer: a second, independently verifiable signature over a
  receipt.** `selo receipt witness <receipt> --pubkey <key> --repo <git-dir>
  --base <sha> --head <sha>` re-verifies the receipt's Ed25519 signature under
  a pinned key, recomputes `sha256(git diff <base> <head> --no-color)` and
  compares it to the receipt's `diff_hash`, checks `base_commit`, and emits an
  in-toto statement for cosign to sign. Only git objects are read — no code
  from the audited change is executed. The root `action.yml` and
  `.github/workflows/ci-witness.yml` wire it into a `workflow_run` on the
  default branch, with `id-token: write` isolated from the untrusted PR job.
  See `docs/ci-witness/README.md` for the trust boundary and verification
  commands. The witness is additive: the agent's receipt is unchanged.

## [0.8.1] — 2026-12-19

### Added

- **`selo mcp serve-http` — the same MCP tools over HTTP/SSE.** `POST /mcp`
  accepts JSON-RPC and returns JSON-RPC; `GET /mcp` is an SSE stream that emits
  `connected` and stays open until the client disconnects; `GET /health` is a
  liveness probe. Defaults to `127.0.0.1:8742` with no auth. A non-loopback bind
  is refused unless `SELO_MCP_TOKEN` is set, and browser origins must be
  explicitly allowlisted with `--allow-origin` (no wildcard CORS). Requests are
  capped at 1 MiB, the token is compared in constant time, and the server sets
  read-header/idle timeouts. Selo does not terminate TLS — put a TLS proxy in
  front before exposing a token.
- **`selo yolo [goal]` — one-command YOLO mode with a receipt.** Wraps Claude
  Code, Codex, or OpenCode in `selo run` with permission prompts disabled. It
  writes a short-lived runner shim and config, then delegates to the real
  pipeline (worktree, policy, scans, test-integrity, signature). The file signer
  is refused by default because the key is readable by the agent; use
  `--signer command`/`keychain`, or `--allow-file-signer` to acknowledge an
  attribution-only receipt. `--dry-run` prints the generated config and shim.
- **Public transparency board.** `landing/transparency.html` renders
  `landing/status.json`: what ships (each item naming the files that implement
  it), what is not built with P0–P3 priorities, the security posture (holds,
  conditional claims, gaps), the demand counters, and the urgency ladder.
  `STATUS.md` is generated from the same JSON by
  `tools/selo-site/gen-status.mjs`, and the site test suite fails if an
  evidence path is missing, if `STATUS.md` drifts, or if the page stops
  rendering the board. Footer links on every page now point to it.

### Fixed

- **The agent could invoke the external signer itself.** `SELO_SIGNER`,
  `SELO_SIGNER_COMMAND`, and `SELO_SIGNER_PUBKEY` are now stripped from the
  agent subprocess environment alongside `SELO_SIGNING_KEY`, so a YOLO agent
  with host access cannot mint a receipt that claims a `command` key source.
  `selo verify --require-keysource=command --pubkey <key>` remains the only
  enforceable non-repudiation path (ADR-008).

## [0.8.0] — 2026-12-19

### Added

- **Landing site: in-browser receipt verifier and starter policy generator.**
  `landing/` is now a multi-page static site: `verify.html` verifies a receipt
  against a pinned key (reporting `PINNED`, `UNPINNED`, `KEY MISMATCH`, or
  `INVALID`), with a real signed `SUCCESS_WITH_RECEIPT` sample fixture alongside
  the public `FAILED_SAFETY` fixture; `policy.html` generates a starter
  `config/selo.yaml`, task, and GitHub Actions workflow with shareable URL state
  and ZIP export; `solutions.html` covers five workflows; `vault.html` and
  `directory.html` are labelled concept previews. Verification runs locally in a
  Zig-compiled WebAssembly Ed25519 kernel with a Web Crypto fallback.
- **`tools/selo-site`.** Zig 0.17 static server for the site (security headers
  with CSP, clean URLs, custom 404, `--mount` for local previews) and the WASM
  kernel, with RFC 8032 / NIST SHA-256 vector tests and Playwright smoke suites
  (`tools/selo-site/test/run.sh`).
- **CI coverage for the landing site.** A `site` job in `ci.yml` runs the Zig
  unit tests and the Playwright smoke suites on every push and pull request, so
  the WASM kernel, CSP headers and page interactions are checked before deploy.

### Fixed

- **`tools/selo-site` static server no longer starves on keep-alive connections.**
  Every response kept the connection alive, pinning one worker task per idle
  socket; a browser opening several parallel connections per page exhausted the
  workers on a 4-vCPU CI runner and page loads hung. Responses now close their
  connection (`keep_alive = false`), and the Playwright suite holds 16 parallel
  keep-alive sockets to catch a regression.
- **A run with no diff could fail the safety scan on pre-existing content.**
  `ForbiddenClaimsCheck` and `SecretScanCheck` passed an empty changed-file list
  to the diff-scoped scanners, which fall back to scanning the whole worktree; a
  mock-mode run on this repository was rejected with `FAILED_SAFETY` for
  `PRODUCTION_READY` strings in `CHANGELOG.md` and `cmd/selo/cmd_init.go` that no
  agent wrote. An empty diff now scans nothing. Regression tests cover both
  scans and confirm a real changed file is still caught.
- **Runner stderr/stdout are persisted to the run directory on every exit.**
  Both runner paths now write `runner-stderr.txt` / `runner-stdout.txt` next to
  the receipt instead of losing output when a run fails early.
- **`selo_scan_path` guards against the 16 MiB MCP transport limit.** Directories
  with more than 500 files are refused with a pointer to `selo_check_diff`, and
  hit lists are capped at 200 entries with a truncation note.
- **Receipts no longer claim the discovered binary ran when it did not.** When
  the executed command differs from the discovered OpenCode binary,
  `runner_binary_kind` / `runner_binary_verified` are cleared instead of
  recording OpenCode for a run that never invoked it.
- **CI format check.** `internal/mcpserver/server_test.go` is gofmt-clean again.

### Docs

- `go.mod` now declares `go 1.24` (was `1.21`), matching CI's hard requirement:
  Go < 1.24 omits `LC_UUID` from darwin binaries and newer macOS refuses to load
  them. CONTRIBUTING, `docs/development`, and `docs/deployment` were updated to
  match; the deployment guide no longer documents non-existent `SELO_CONFIG`,
  Docker, or Kubernetes setups.
- Fixed broken relative links in `docs/README.md` and `docs/user-guide/README.md`.
- README: removed the Go Reference badge (pkg.go.dev returns 404), linked the
  browser verifier and policy generator, and updated the architecture tree.
- `docs/social-preview.png` refreshed to the current 1280×640 card.

## [0.7.2] — 2026-11-14

### Fixed

- **install.sh: a failed release-metadata fetch died silently with exit 2.**
  The v0.7.1 fetch-to-file fix left a hole on the failure branch: when curl
  failed (offline, or the anonymous GitHub API rate limit — 60 req/hour per
  IP, easily hit from shared CI or office egress), `RELEASE_JSON` was set
  empty, `sed` errored on the empty filename, and `set -e` aborted the script
  with no message while leaking the temp file. Curl failure now dies loudly
  with the likely cause named, a malformed body falls through to the existing
  `could not determine latest version` check, and the temp workspace is
  cleaned by the EXIT trap on every path. Found by simulating the rate-limit
  path; verified against a real 404 (clear message, exit 1, no temp leak) and
  the full happy path.

### Fixed (site)

- The selo.c1.run hero card now quotes the served receipt exactly: the
  receipt id matches the file the download link serves
  (`c1f-1794618953640600000`), and the card note states the runner is a
  **scripted offender, not an LLM agent**.

## [0.7.1] — 2026-11-14

### Fixed

- **install.sh could fail to find the latest release on roughly every other
  run.** Version discovery piped `curl` into `grep -m1`: grep exits on its
  first match and closes the pipe, curl gets SIGPIPE while still writing the
  response body, and under `set -o pipefail` that nonzero status reached the
  assignment — so the `|| VERSION=""` fallback discarded a version that had
  already been extracted correctly. Measured on the exact pipeline: 5 of 8
  runs extracted nothing, surfacing as `could not determine latest version`.
  The release JSON is now fetched to a file and parsed from the file, which
  has no early-exiting consumer. Found by the clean-machine install test.

### Added

- **`selo verify` and `selo receipt show` now state which check-set semantics
  a receipt was produced under.** Receipts signed before v0.7.0 carry no
  `checks_version`; their configured commands were recorded but not enforced,
  and a `SUCCESS_WITH_RECEIPT` from that era must not be read under 0.7.0
  semantics. Cards and verify output now say so explicitly
  ("pre-0.7.0 — no checks_version; configured commands were recorded but NOT
  enforced"); receipts with `checks_version` name their set. Labels only —
  old receipts still verify unchanged.

## [0.7.0] — 2026-11-14

### ⚠️ Behavior change: required commands now enforced by default

`selo run` now treats a non-zero exit from any `--commands` entry as a
`FAILED_REQUIRED_COMMANDS` verdict. Previously this was opt-in
(`--require-tests-pass`, introduced in v0.6.5). If you pass build / lint / info
commands and want a non-zero exit to **not** fail the run, pass
`--no-require-commands-pass` (or set `require_commands_pass: false` in
`config/selo.yaml`); the receipt still records what the commands did.

The gate was renamed from "tests" to "required commands" because `--commands`
accepts any command, not only tests, and a failing `go build` is not a failing
test:

- CLI: `--require-tests-pass` → `--require-commands-pass` (default on) with
  `--no-require-commands-pass` to opt out.
- Config: `forge.require_tests_pass` → `forge.require_commands_pass`.
- Verdict: `FAILED_TESTS` → `FAILED_REQUIRED_COMMANDS` (same severity slot, so
  `selo run` still exits 1 on it).
- Receipt fields renamed: `tests_ok` → `commands_ok`,
  `test_exit_codes` → `command_exit_codes`, `tests_passed` → `commands_passed`.
  The signature covers field *values*, not names — old receipts still verify.

### Added

- **Receipts carry `checks_version`** (`"1"` in this release): which post-run
  check set produced `scans_passed` / `safety_hits`. It is bumped when check
  semantics change, so a receipt is never judged by check semantics it was not
  produced under.
- **Receipt cards as sticky PR comments.** A reusable workflow
  (`.github/workflows/receipt-comment.yml`) verifies a receipt, renders its
  decision card (`selo receipt show --format github`), posts it as a PR comment
  updated in place on re-run, and appends it to the job summary — with
  optional `--pubkey` pinning and `fail-on-invalid`. Selo's own pull requests
  dogfood the whole arc via `.github/workflows/receipt-dogfood.yml`.
- **`taskmeta.Write`** — the canonical task.md writer. All machine-consumed
  task files are written through it, with a writer↔reader round-trip test.

### Changed

- **One task.md parser.** `internal/taskmeta` is now the single parser (with
  fuzz tests) behind `receipt.ParseTaskMeta` and `governor.ParseTaskConfig`;
  the duplicated line-by-line parsers are deleted. Shell runners
  (`fixture_agent.sh`, `c1-loop.sh`) extract task fields through one shared
  `scripts/task-parse.sh`, and a drift test runs that shell parser against the
  Go parser on writer-generated files. Fixing this consolidation surfaced a
  real bug: the shell runners' list-item pattern required column-0 items, so
  on canonical writer output (two-space-indented) their command loops never
  executed anything.
- **The daemon's check block runs through `internal/pipeline.RunAll`** — the
  package was dead scaffolding that docs advertised and nothing called, with
  whole-worktree scans that would have regressed the daemon. It is now the
  single definition of the post-diff check set (diff-scoped scans), and
  `checks_version` names its semantics.
- The task file is parsed **once** per task instead of twice (receipt metadata
  and governor config share one `taskmeta.Parse`).
- Docs reconciled with the code: `internal/pipeline` documented with its real
  API, the containment table no longer lists `docker`/`local` strategies that
  are refused, the receipt struct docs show the v0.7.0 field names.
- README states the run-signed vs receiver-signed distinction honestly, citing
  [arXiv 2606.04193](https://arxiv.org/abs/2606.04193); the structural answer
  (an independent receiver co-signing) is designed for, not built yet.

## [0.6.6] — 2026-10-13

### Changed
- **Documentation now recommends `--require-tests-pass` for CI**, and
  `config/selo.example.yaml` sets `require_tests_pass: true` as the
  CI-appropriate example. This is guidance and example config only — **Selo's own
  default is still off**, so no existing run changes meaning. Both places state
  the trade-off explicitly: with the gate on, `SUCCESS_WITH_RECEIPT` implies every
  configured command exited 0; with it off, SUCCESS means only that the agent's
  run was not rejected, and the receipt can say SUCCESS while the suite is red
  (recording `tests_ok: false`). Full rationale: `docs/releases/v0.6.5.md`.

## [0.6.5] — 2026-10-13

### Fixed
- **A receipt could say SUCCESS while every configured test command had failed,
  with nothing on the receipt to show it.** The verdict keys off the *agent's*
  exit code, so `--commands "false"` produced `SUCCESS_WITH_RECEIPT` with
  `scans_passed: true` and a gatechain of `pass`, even though the signed
  `test_output` recorded `[exit code: 1]`. Worse, the field that was supposed to
  describe tests — `tests_passed` — was computed by counting output lines
  containing the substring `PASS` or starting with `ok `, which was wrong in both
  directions: it reported **3 tests passed** for a command that had exited
  non-zero (its output merely contained `PASSWORD`), and it reported **nothing at
  all** for pytest, whose output is lowercase `1 passed`. Test results are now
  derived from **exit codes**:
  - `tests_ok` (new) — `true` only when every configured command exited 0,
    `false` when one did not, and **absent** when no command was configured
    (there is then nothing to assert, rather than a vacuous "passed").
  - `test_exit_codes` (new) — each command's exit code, in order; `-1` means the
    command never ran.
  - `tests_passed` is now the number of configured commands that exited 0,
    instead of a substring count.
  - `scans_passed` is unchanged and is now documented as what it always was:
    the **safety** scans (forbidden files, forbidden claims, secret scan), not a
    statement about tests.

### Added
- **`--require-tests-pass`** (and the config key `forge.require_tests_pass`):
  opt-in gate that overrides the verdict to `FAILED_TESTS` when any configured
  command exits non-zero. **Off by default**, so existing verdict semantics are
  unchanged — switching it on by default would silently rewrite what every
  already-issued `SUCCESS_WITH_RECEIPT` means. `selo run` already exits 1 on any
  `FAILED*` verdict.
- README section "What the receipt says about tests", spelling out the
  `scans_passed` vs `tests_ok` distinction for compliance readers.

## [0.6.4] — 2026-10-13

### Fixed
- **The shipped example receipt did not verify.** `samples/receipt-example.json`
  failed `selo verify` with `Hash: MISMATCH / Signature: INVALID`, so the project's
  own published sample was not verifiable — a bad look for a tool whose whole claim
  is that a receipt can be checked by a third party. It was also generated *before*
  the v0.6.1 parser fix, so its signed `test_output` still contained the leaked
  forbidden file (`$ README.md … executable file not found`), i.e. it advertised the
  very bug v0.6.1 fixed. Replaced with a freshly generated receipt from the v0.6.3
  binary: `SUCCESS_WITH_RECEIPT`, `runner_mode: real`, tests passing, no safety hits,
  and `selo verify` reports `VALID` (Hash / Signature / Anchor OK, Provenance PINNED).

## [0.6.3] — 2026-10-13

### Fixed
- **The OpenCode negative-control test no longer shares a global fixture repo.**
  `TestOpenCodeCannotPassByDeletingTest` (gated behind `SELO_RUN_OPENCODE_E2E=1`)
  used the shared `/tmp/selo-fixture-opencode` and ran `git worktree add` with the
  fixed branch `selo/opencode-neg-control`. The other daemon/c1loop tests had the
  same shared-repo worktree-contamination flake, fixed in v0.6.2; this test was
  dormant in the default suite (it is skipped unless E2E mode is enabled) but would
  have reintroduced the flake under load once E2E was turned on. It now builds its
  own isolated fixture repo under `t.TempDir()` via a new parameterized
  `ensureOpenCodeFixtureRepoAt`, matching the v0.6.2 pattern. The
  `TestRealOpenCodeSoak*` tests already used hermetic fixtures and were never at
  risk. Test-only change; no shipped binary behavior changed.

## [0.6.2] — 2026-10-13

### Fixed
- **Daemon / c1loop / anchor tests no longer flake under full-suite load**
  (test-only — no shipped binary behavior changed). Every `TestC1Loop*`,
  `TestDaemon*`, `TestRealRun*` and P45 test shared a single global fixture git
  repo at `/tmp/selo-fixture` and ran `git worktree add` with **fixed branch
  names** (`selo/c1-noop`, `selo/real-noop`, …). Registered-worktree metadata left
  behind by a prior run on the shared repo made the next test's `git worktree add`
  fail, producing an intermittent `FAILED_INTERNAL_ERROR` ~0.25s in with no
  `Preparing worktree` log line. The misleading `anchor failed … not a git
  repository` non-fatal error (from anchoring the test's *non-repo* queue dir)
  obscured the real cause during diagnosis. Each test now creates its own isolated
  fixture repo under `t.TempDir()` so git state — branches, registered worktrees,
  the receipt-anchor branch — cannot leak between tests, and the best-effort anchor
  is disabled in the daemon E2E harness (still covered by
  `internal/receipt/anchor_test.go` against a real repository). The full `cmd/selo`
  suite passes 74/74 three consecutive times.

## [0.6.1] — 2026-10-13

### Fixed
- **Task-file sections leaked into each other, so forbidden files were executed
  as test commands.** `ParseTaskConfig` treated its section flags as sticky: a
  `forbidden_files:` header closed `allowed_files:` but not `commands:`, so every
  forbidden path was also appended to the list of commands and then run. With the
  task layout shown in the spec (`commands:` before `forbidden_files:`) this
  always happened, and the resulting `$ README.md … executable file not found`
  line was recorded in the signed `test_output` field. The safety scan itself was
  unaffected — the forbidden-file check still fired correctly — but a signed field
  contained commands that were never configured. Each section header now opens
  exactly one list and closes all others.

## [0.6.0] — 2026-10-10

### Security
- **The macOS binaries we had been shipping could not start.** Every darwin
  binary published in v0.4.1, v0.5.0 and v0.5.1 was missing the Mach-O `LC_UUID`
  load command, which newer macOS dyld refuses to load (`dyld: missing LC_UUID
  load command` → `signal: abort trap`). The release workflow pinned
  `go-version-file: go.mod`, and `go.mod` says `go 1.21`; Go toolchains before
  1.24 omit that load command on darwin, and the toolchain alone decides it —
  `CGO_ENABLED` and `-ldflags "-s -w"` make no difference. `install.sh` could not
  notice, because it verifies the bytes (checksum, cosign signature, SLSA
  provenance) and every one of those checks is satisfied perfectly by a binary the
  loader rejects. Fixed by pinning `go-version: '1.24.x'` in both workflows and
  adding a fail-closed release gate, `scripts/check-macho-uuid`, which parses the
  Mach-O load commands and fails the release *before* anything is signed or
  published if `LC_UUID` is absent. CI runs the same check on the macOS leg, so a
  toolchain regression fails on the commit that introduces it. Full post-mortem:
  `docs/releases/v0.6.0.md`. **Requires Go >= 1.24 to build a working darwin
  binary.**
- **A malformed glob in a scope contract silently disabled that boundary.**
  `VerifyScopeContract` evaluated each `allowed_paths` / `forbidden_paths` entry
  with `filepath.Match` and dropped the error (`if err == nil && matched`), so a
  pattern that does not compile matched nothing and the run still reported clean —
  an operator who typed `[a-z` instead of `[a-z]*` turned the control off with no
  signal. Patterns are now validated at config load and at the top of the contract
  check; an invalid one refuses the run and names the field and the pattern.
  Validation probes each pattern against its own bytes, because `filepath.Match`
  returns `ErrBadPattern` only for the chunks it walks and stops at the first
  chunk that fails to match, so probing with a short string misses a malformed
  chunk further along (`Match("abc*[", "x")` returns no error).
- **The forbidden-claims scan failed open.** `RunForbiddenClaimsScan` shelled out
  to `grep` and discarded the error, so on a host without `grep` — or with a
  `grep` that rejected the arguments — every term was silently skipped and the
  control reported no forbidden claims. It was also weaker than its own
  diff-scoped sibling: plain substring matching (missing `pr0duct1on_ready`) over
  7 file extensions (missing `.yml` and `.py`), so whether a claim was a
  violation depended only on whether a diff happened to be available. Both paths
  now share one in-process matcher.
- **Receipt IDs collided on a coarse clock.** `GenerateReceiptID` returned
  `c1f-<UnixNano>`, but macOS reports `time.Now()` at microsecond granularity —
  measured 1000 ns on darwin/amd64 — so calls in the same tick produced the same
  id: 3217 duplicates out of 5000 back-to-back calls. The id *is* the receipt's
  file name (`receipts/c1f-<id>.json`), so a duplicate overwrote an earlier
  receipt. `GenerateReceiptID` now holds a mutex and steps past the previous id.
  This had been hidden behind the dyld abort: `internal/receipt`'s test binary
  never ran on macOS at all.
- **`SECURITY.md` now states the install-time boundary explicitly.** New section
  *What `install.sh` verifies — and what it does not*: it proves supply-chain
  integrity and provenance, while loadability is enforced fail-closed at build
  time by the release job. Together they are the delivery trust chain; neither
  alone is sufficient.
- **The documented cosign identity used the wrong case.** SECURITY.md told users
  to pin `C1-run/selo`. cosign's identity regexp is case-sensitive, so anyone
  following the docs would have rejected our own signature — the same bug
  `install.sh` itself carried. Now `C1-run/Selo`.
- **Releases are signed, and the installer now verifies them (ADR-002,
  ADR-003).** `install.sh` previously downloaded a binary and executed it with
  zero verification — a tool that sells verifiability distributed itself
  unverifiably. Releases now publish a deterministic `checksums.txt`, sign it
  with cosign keyless (Fulcio + GitHub OIDC, so no long-lived signing key), and
  attach SLSA Build L3 provenance. `install.sh` checks the binary's SHA-256
  against `checksums.txt`, then verifies `checksums.txt` with `cosign
  verify-blob`, pinning **both** the workflow identity and the OIDC issuer. Any
  failure — including `cosign` being absent — aborts the install rather than
  degrading to an unverified one. See SECURITY.md "Verifying a release".
- **The L3 wording is now backed by capability, but stays conditional.** With
  ADR-005 (trusted timestamp) and ADR-006 (transparency log) implemented, Selo
  can support a "non-repudiable" claim — but only when the signer sits outside
  the audited agent's trust domain (ADR-008 `command` backend with a
  non-extractable key). Under the default `file` backend the key is readable by
  the same user, so the honest ceiling remains L1/L2. See SECURITY.md "Threat
  model" and ADR-007.
- **The agent no longer inherits the signing key.** `selo run` passed the full
  host environment to the agent subprocess, so `SELO_SIGNING_KEY` reached the
  very process the receipt attests to. The runner now strips `SELO_SIGNING_KEY`
  and `SELO_ALLOW_EPHEMERAL_KEY` from the agent's environment. A same-user agent
  can still read `~/.selo/signing-key` from disk, so non-repudiation requires a
  separate trust domain — see SECURITY.md "Threat model". Regression test:
  `TestAgentEnvDropsSigningKey`. The phased plan to move the key fully out of
  the agent's trust domain is ADR-008.
- **Receipts bind the audited change, the policy, and the build.** Added
  `diff_hash` (sha256 of the full diff), `policy_hash` (sha256 of the effective
  forbidden claims/files and limits) and `selo_version`, all covered by the
  signature. A `SUCCESS` receipt can no longer be replayed against a different
  diff or confused with one produced under an empty policy.

### Added
- **`scripts/check-macho-uuid`** — a small Go command that fails closed if a
  Mach-O binary lacks the `LC_UUID` load command, used as the release gate
  described under Security. It parses the container with `debug/macho` (thin or
  fat, 32- or 64-bit, either byte order) and needs no macOS tooling, so it runs
  on the Linux release runner. It exits `0` only when every Mach-O input carries
  the load command, `1` if any does not or any input cannot be read, and `2` if no
  Mach-O was checked at all — so a glob that matches nothing fails instead of
  passing vacuously. Non-Mach-O inputs (the Linux ELF binaries) are reported and
  skipped.
- **Pluggable signer (ADR-008 Phase 2).** `SELO_SIGNER` selects where the signing
  key lives and who signs: `file` (default, unchanged), `keychain` (the seed is
  stored in the OS keychain — macOS Keychain / Linux Secret Service via
  `secret-tool`, no CGO — with `selo keys generate --keychain`, `selo keys store
  --keychain [--delete-file]`, `selo keys pub --keychain`), or `command` (an
  external program signs; Selo never holds the key, via `SELO_SIGNER_COMMAND` +
  `SELO_SIGNER_PUBKEY`). `selo run` gains `--signer`. Only `command` with a
  non-extractable key moves the signer out of the audited agent's trust domain.
- Receipts record a signed `key_source` (`env | file | keychain | command |
  ephemeral`); `selo verify` reports it.
- **in-toto / DSSE receipt export (ADR-001).** `selo receipt export <id> --format
  in-toto` re-signs a receipt as an in-toto Statement v1 wrapped in a DSSE
  envelope, so third parties can verify it with standard tooling (cosign,
  slsa-verifier) without installing Selo. The signature covers the DSSE PAE over
  the exact statement bytes — not a re-serialization — so a verifier in any
  language can check it. The native `receipt.json` is unchanged. `selo verify`
  now detects and verifies an envelope, reporting `Format: in-toto/DSSE`, with
  the same `--pubkey` pinning.
- **RFC3161 trusted timestamps (ADR-005).** `selo run --tsa <url>` obtains a
  timestamp over the receipt's canonical bytes (message imprint = `receipt_hash`)
  and records it as `timestamp`. Because a timestamp attests to when a signature
  existed, it is produced after signing and excluded from the canonical JSON.
  `selo receipt timestamp <id> --tsa <url>` retrofits one onto an existing
  receipt — refusing if its signature or content hash does not verify. `selo
  verify --tsa-ca <pem>` anchors the token to a trusted TSA (chain + timestamping
  EKU, evaluated at the timestamped instant); without `--tsa-ca` the token is
  reported `UNVERIFIED`, and `--require-tsa` makes anything short of OK fatal.
  Fail-closed: an unreachable TSA fails the run unless `--tsa-soft` records the
  absence explicitly. Uses `github.com/digitorus/timestamp` (pinned; two pure-Go
  modules, no CGO) — not `sigstore-go`, so the Go floor stays at 1.21.
- **Sigstore Rekor transparency log (ADR-006).** `selo run --rekor <url>` logs
  the receipt hash in a Rekor log as a DSSE entry signed by the receipt's key,
  and records the log record as `transparency` (`log_index`, `integrated_time`,
  `body`, inclusion proof, signed entry timestamp). `selo receipt log <id>
  --rekor <url>` logs an existing receipt. Only the receipt hash is published:
  Rekor stores the envelope/payload *hashes*, so no task name, file path, or
  receipt content leaves the machine. `selo verify --rekor-pubkey <pem>`
  recomputes the RFC 6962 inclusion proof to the checkpoint root and verifies the
  checkpoint's signature against the log key; `--require-rekor` gates on it.
  Implemented against Rekor's REST API with the standard library — no
  `sigstore-go`, so no Go 1.23+ requirement and no heavy dependency.
- `selo selftest` — plants a known secret, a forbidden-file edit, a forbidden
  claim, and a removed test, then asserts every control rejects it; also asserts
  signing fails closed with no key. Runs in CI so a detector that regresses to
  "always clean" cannot ship silently.
- **Signed releases and build provenance (ADR-002, ADR-003).** Every release now
  ships three verification artifacts alongside the binaries: `checksums.txt`
  (sorted, deterministic SHA-256 of each binary), `checksums.txt.sigstore.json`
  (cosign keyless signature over it), and `multiple.intoto.jsonl` (SLSA Build L3
  provenance). The same `checksums.txt` serves both purposes — it is the blob
  cosign signs and, base64-encoded, the `base64-subjects` input the SLSA
  generator consumes. Verify a download independently with:
  ```
  cosign verify-blob --bundle checksums.txt.sigstore.json \
    --certificate-identity-regexp \
      '^https://github\.com/C1-run/selo/\.github/workflows/release\.yml@refs/tags/v.*$' \
    --certificate-oidc-issuer https://token.actions.githubusercontent.com \
    checksums.txt
  slsa-verifier verify-artifact <binary> \
    --provenance-path multiple.intoto.jsonl --source-uri github.com/C1-run/selo
  ```
- **`scripts/test-install.sh`** — hermetic tests for the installer's
  verification control flow. Serves fake artifacts over `file://` URLs and
  substitutes a `cosign` shim, so it needs no network and no credentials; covers
  the happy path, a tampered checksum, a tampered binary, missing `cosign`,
  a rejected signature, the `SELO_SKIP_VERIFY` opt-out, and missing
  `checksums.txt`/bundle. Wired into CI. It pins the control flow only — real
  Fulcio/Rekor verification needs a genuine release.
- **`selo verify --require-keysource` enforces signer isolation (ADR-008).** The
  signing side could already delegate to an external program (`command` backend,
  Phase 2), but `verify` accepted any `key_source` — so isolation could not be
  enforced, only deployed. Now `selo verify --require-keysource=command` fails the
  receipt unless its signing key was delegated to an external signer (the only
  source outside the agent's trust domain). The gate is enforced only together
  with `--pubkey`: `key_source` is self-asserted, so a gate without a pinned key
  would accept a receipt that merely claims "command" — that combination is now
  refused rather than reported as passing. The result reports `key_source_state`
  (`OK`/`UNVERIFIED`/`FAILED`/`ABSENT`/`SKIPPED`); without the flag the source is
  shown but not required. A reference external signer ships at
  `scripts/selo-signer/main.go`, meant to run as a separate user / container / HSM /
  CI job so Selo never sees the private key.

### Fixed
- **`install.sh` no longer invokes `sudo` unnecessarily.** It only escalates
  when the target directory is not writable, and creates the directory if it is
  missing.
- **`install.sh` version lookup no longer fails on a successful fetch.** It used
  `grep '"tag_name"' | head -1`; `head` closing the pipe early can raise SIGPIPE
  in `grep`, which `set -o pipefail` then turned into a spurious install
  failure. Now uses `grep -m1`.
- **The README CI example no longer disables the gate.** It showed
  `selo run "NOOP" || true`, teaching users to swallow the exit code the check
  exists to raise.
- **`WriteReceipt` no longer swallows filesystem errors.** It discarded every
  `MkdirAll`/`WriteFile`/`Marshal` error and always returned nil, so a full disk
  or permission problem left the caller believing the receipt had been written.
- **Unknown task keys are warned about instead of silently ignored.** A
  misspelled `max_minutes:` used to leave the default in force with no signal.
- **CI now runs on macOS as well as Linux.** Release binaries are built for
  darwin, but only `ubuntu-latest` had ever been tested.

## [0.5.1] — 2026-10-09

### Changed
- **Signing keys auto-load.** `selo run` and the receipt signer now fall back to
  `~/.selo/signing-key` (the file `selo keys generate` writes) when
  `SELO_SIGNING_KEY` is unset, so you no longer have to export the seed in your
  shell profile. Still **fail-closed**: with neither the env var nor the key file
  present, signing is refused. A present-but-malformed key file is a hard error,
  not a silent fallback to an ephemeral key. `selo keys generate` now reports
  that the key loads automatically instead of telling you to export it.

### Fixed
- `selo run`'s unsigned-receipt error message now names the auto-loaded key path
  instead of only `SELO_SIGNING_KEY`.

## [0.5.0] — 2026-10-08

### Security
- **Receipt forgery closed (ADR-004).** `VerifyReceipt` previously read the
  public key from the receipt itself, so a tampered receipt could be re-signed
  with a fresh key and still verify as `VALID`. Signing is now **fail-closed**:
  without `SELO_SIGNING_KEY` Selo refuses to sign (and `selo run` exits
  non-zero) unless you opt into a per-process key with `selo run --dev` or
  `SELO_ALLOW_EPHEMERAL_KEY=1`. Every receipt now records `key_mode`
  (`persistent` | `ephemeral`), signed into the receipt so it cannot be forged.
- **`selo verify` now requires a pinned key to prove who signed.** Without
  `--pubkey`, `selo verify` reports internal self-consistency only and prints
  `Provenance: UNPINNED_*` with an explicit warning — it no longer prints a bare
  `VALID` that could be mistaken for provenance. Supply `--pubkey
  <fingerprint|file>` to confirm the signer; a fingerprint mismatch fails the
  check. `selo receipt show` accepts the same `--pubkey` flag.

### Added
- `selo run --dev` — accept an ephemeral per-process signing key when
  `SELO_SIGNING_KEY` is unset (dev only; receipts are not attributable across
  runs).
- `selo verify --pubkey <file|fingerprint>` and `selo receipt show --pubkey
  <file|fingerprint>` — pin the trusted signer and prove provenance.
- `receipt.PublicKeyFingerprint` and `LoadSigningKeyWithMode` (report the key
  mode) in the signing library.

### Changed
- **BREAKING:** default signing behavior. `SELO_SIGNING_KEY` is now required for
  production receipts; missing key fails closed instead of silently using an
  ephemeral key. Migration: run `selo keys generate` once and `export
  SELO_SIGNING_KEY=$(cat ~/.selo/signing-key)` (or pass `selo run --dev` for
  throwaway/dev runs).
- Receipt schema adds `key_mode`. Older receipts without the field verify as
  `UNPINNED_UNKNOWN` and are still internally consistent.

## [0.4.1] — 2026-10-08

### Fixed
- **Secret scan detected nothing outside GNU grep.** The scan shelled out to
  `grep -E` with `\b`, `\s` and `(?:...)`, none of which is POSIX ERE. BSD and
  macOS grep reject or silently fail to match them, so the scan returned zero
  hits and the control failed open with no error. It now runs in-process as Go
  regexps, and no longer depends on a `grep` binary at all. (The v0.4.0 note
  about AWS/GitHub/Slack/Google/OpenAI coverage was therefore only true of the
  full-worktree scan; see below.)
- **The run path never scanned for real tokens.** `RunSecretScanDiffScoped`
  (used by `selo run` and the MCP server) carried 2 of the 7 patterns, so AWS,
  GitHub, Slack, Google and OpenAI tokens were undetectable during an actual
  run. Both paths now share one pattern set.
- **`Result.Output` contained stderr as well as stdout.** `cell` pointed
  `cmd.Stdout` and `cmd.Stderr` at the same buffer, so tool noise — a docker
  image pull, on a cold runner — landed in the result. `Output` is stdout only;
  stderr is on `Result.Stderr`.
- **CI never ran.** The gofmt gate wrote `out=$$(go env GOROOT)`, which is not
  valid shell (`$$` is the PID, leaving a bare `(`), so the step died with a
  syntax error. Go is now pinned via `go-version-file`.
- **Tests only passed on one machine.** The real-run tests assumed
  `/tmp/selo-fixture` already existed; on a clean checkout all four
  `TestC1Loop*` tests failed with `FAILED_INTERNAL_ERROR`. The fixture is now
  created by the suite.

### Changed
- `gofmt` drift across 26 tracked files corrected (whitespace and import
  ordering only), so the format gate can pass.

## [0.4.0] — 2026-10-05

### Added
- `selo mcp serve` — exposes the real checks over the Model Context Protocol
  (stdio) so MCP clients audit with the actual engine.
- `selo keys generate` / `selo keys pub` — Ed25519 signing-key management
  (mode-0600 seed file, export line, public key) so signatures are
  attributable across runs by default.
- Evasion-resistant forbidden-claims matching: case-insensitive, folds
  leetspeak (`pr0duct1on_ready`) and zero-width characters, over changed files.
- Secret scan now covers AWS, GitHub, Slack, Google, and OpenAI-style tokens.
- Release workflow builds `selo-<os>-<arch>` binaries per tag.
- ZCode skill (`.agents/skills/selo/`) and dogfood runner config.

### Changed
- `selo run` exit codes now follow the spec: 1 on safety failure, 2 on timeout.
- CI runs on `main`, `public-v01`, and manual dispatch.

### Fixed
- `--forbidden-files` / task-file `forbidden_files`, `allowed_files` and
  `forbidden_claims` were parsed with surrounding quotes intact and therefore
  never matched the paths audited against them — a forbidden file sailed
  through as `SUCCESS`.

## [0.3.0] — 2026-10-05

### Added
- `selo receipt list` and `selo receipt show <id-or-path>` — decision cards
  (text / markdown / github / json) that always include the receipt's
  integrity state; `--format github` targets CI job summaries.
- GitHub Actions "Use in CI" recipe via `$GITHUB_STEP_SUMMARY`.

### Changed
- c1.run-era codenames removed from user-facing output (`✓ Selo`), worktree
  branch prefix (`selo/…`), audit-log source, and the soak output directory.

## [0.2.0] — 2026-10-05

### Added
- `opencode.permission_allowlist` enforcement: a post-run scope check (repo-
  relative globs) that rejects tasks touching files outside the allowlist.
- `validateConfig`: refuses `containment.strategy: docker|local` (only the
  git-worktree strategy exists) and unrecognized `runner.mode` values — both
  previously failed silently into weaker or mock behavior.
- Config loader migrated to yaml.v3 with warnings on keys Selo does not read.
- `selo verify <receipt.json>` — content-hash + Ed25519 signature + optional
  git-anchor verification.
- ZCode/OpenCode plugin manifest fixes and legacy codename file removal.

### Fixed
- `selo init` now creates the runtime directories the queue manager actually
  uses, instead of a parallel `.selo/` tree nothing read.
- Default `forbidden_claims` are generic overclaims; the retired
  capital-markets tokens are no longer shipped as defaults.

## [0.1.0] — 2026-09-08

- First public snapshot of the CLI: containment, safety checks, signed
  receipts, queue/daemon, smoke/soak harness.
