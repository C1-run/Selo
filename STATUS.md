# Selo status

> Generated from `landing/status.json` by `tools/selo-site/gen-status.mjs`.
> Do not edit by hand: edit the JSON, then run `node tools/selo-site/gen-status.mjs`.

Updated: 2026-12-20 · Version: v0.10.0 · Stage: pre-PMF: design-partner search

Selo is a signing layer for what AI coding agents do: policy checks before a change is accepted, and a signed receipt anyone can verify offline afterwards. This page lists what ships, what does not exist yet, what the security claims actually guarantee, and what is urgent.

## The number that matters

| Metric | Count |
| --- | ---: |
| Outreach sent | 0 |
| Calls held | 0 |
| Real-repo installs | 0 |
| Paid pilots or LOIs | 0 |

Kill gate at day 90: three external teams with written compliance willingness. Today: 0 of 3.

## Shipped

- **Signed receipts** — Ed25519 signature over canonical JSON. Any third party can verify offline with a pinned public key, no server or log required. Evidence: `internal/receipt/receipt.go`, `internal/receipt/sign.go`, `cmd/selo/cmd_verify.go`
- **Policy in selo run** — Forbidden files, forbidden claims, secret scan, allowed files, patch limits, and required commands that must pass before a verdict is signed. Evidence: `internal/pipeline/pipeline.go`, `internal/governor/governor.go`, `internal/runner/runner.go`
- **Two signing backends** — file (default, attributable) and command (SELO_SIGNER=command, key stays in an external program) plus --require-keysource=command. Evidence: `internal/receipt/signer.go`, `cmd/selo/cmd_verify.go`
- **Interoperable evidence** — in-toto Statement v1 / DSSE export, Sigstore Rekor logging, and opt-in RFC 3161 timestamps with --tsa-ca and --require-tsa. Evidence: `internal/receipt/dsse.go`, `internal/receipt/rekor.go`, `internal/receipt/tsa.go`, `cmd/selo/cmd_receipt.go`
- **MCP server (stdio)** — selo_check_diff, selo_preflight, and selo_scan_path over stdio for Claude Code, Cursor, and other MCP clients. Evidence: `internal/mcpserver/server.go`, `internal/mcpserver/tools.go`, `cmd/selo/cmd_mcp.go`
- **Browser verifier and policy generator** — Verification and policy generation run locally in the browser on a Zig-compiled WebAssembly Ed25519 kernel, with a Web Crypto fallback. Evidence: `landing/verify-core.js`, `tools/selo-site/src/verify.zig`, `landing/verify.html`, `landing/policy.html`
- **Verifiable release chain** — Four binaries, checksums.txt, cosign keyless signature, SLSA L3 provenance. install.sh verifies all three proofs and fails closed. Evidence: `.github/workflows/release.yml`, `install.sh`, `scripts/test-install.sh`
- **CI on every push** — Go tests on ubuntu and macOS, plus a site job running Zig unit tests and the Playwright suites against the real server. Evidence: `.github/workflows/ci.yml`, `tools/selo-site/test/public.test.mjs`, `tools/selo-site/test/internal.test.mjs`
- **MCP over HTTP/SSE** — selo mcp serve-http: JSON-RPC POST and SSE stream on loopback by default; bearer token required off-loopback, explicit CORS allowlist, 1 MiB body cap. Evidence: `internal/mcpserver/sse.go`, `cmd/selo/cmd_mcp.go`, `cmd/selo/cmd_mcp_test.go`
- **One-command YOLO wrapper** — selo yolo runs Claude Code, Codex, or OpenCode with permission prompts disabled inside selo run's worktree; file signer refused unless explicitly acknowledged. Evidence: `cmd/selo/cmd_yolo.go`, `cmd/selo/cmd_yolo_test.go`, `internal/runner/runner.go`
- **CI-witness signer** — selo receipt witness re-verifies the receipt and recomputes the diff from git; action.yml + workflow_run cosign-sign the statement with the workflow OIDC identity. Evidence: `cmd/selo/cmd_witness.go`, `action.yml`, `.github/workflows/ci-witness.yml`
- **External signer by default** — selo run fails closed unless SELO_SIGNER=command is configured; --allow-file-signer and --dev are explicit opt-outs, and forge.signer_policy pins the policy in config. Evidence: `cmd/selo/cmd_run.go`, `cmd/selo/cmd_init.go`, `cmd/selo/cmd_run_test.go`
- **Key rotation, multi-key trust, revocation** — ~/.selo/trust-store.json pins multiple Ed25519 keys. Rotation retires active keys but keeps historical receipts valid; revocation fails every receipt signed by that key. selo verify applies the store automatically, and --require-trusted-signer rejects unknown keys. Evidence: `internal/receipt/truststore.go`, `cmd/selo/cmd_keys.go`, `cmd/selo/cmd_verify.go`
- **Verification and receipt-query API** — selo verify serve exposes POST /verify, GET /receipts and GET /receipts/{id} on loopback by default, with bearer auth off-loopback, an explicit CORS allowlist and a 1 MiB body cap. Self-hosted; no public endpoint is operated. Evidence: `cmd/selo/cmd_verify_serve.go`, `cmd/selo/cmd_verify_serve_test.go`
- **SCITT Signed Statement profile** — selo receipt scitt exports a receipt as an RFC 9943 COSE_Sign1 Signed Statement; selo receipt scitt-verify checks the COSE signature, CWT claims and inner receipt. The profile explicitly does not claim a Transparency Service Receipt or an IETF Agent Record standard. Evidence: `internal/scitt/statement.go`, `cmd/selo/cmd_scitt.go`, `docs/scitt-profile.md`
- **Crypto review pack (prepared, not audited)** — Deterministic Go-generated RFC 8032 and SHA-256 vectors are cross-checked against the Zig WASM kernel in Playwright. Scope, threat model, claims, non-claims and a reviewer checklist are published. An external audit has not been obtained. Evidence: `docs/crypto-review/README.md`, `tools/selo-site/test/crypto-vectors.json`, `tools/selo-site/test/crypto.test.mjs`
- **Rebuilt site deployed** — The landing/ site is live at selo.c1.run on Cloudflare Pages (production branch main), including the browser verifier, transparency board, and v0.10.0 version label. Evidence: `landing/index.html`, `landing/transparency.html`

## Not built

| Priority | Item | Detail |
| --- | --- | --- |
| P2 | Public hosted verify endpoint | selo verify serve ships as a self-hostable, loopback-by-default server. No public endpoint is operated by the project; hosting, TLS and abuse controls remain owner-gated. |
| P2 | Upload refreshed GitHub social preview | docs/social-preview.png is updated in the repo but GitHub's social preview is set only through the repository Settings web UI. There is no REST or GraphQL API for it; it needs a signed-in browser session. |
| P2 | Shared queryable receipt log | The query API reads a local archive. There is no shared append-only log or cross-organization receipt index. |
| P2 | SCITT Transparency Service registration | Signed Statement export ships. There is no VDS, no registration, and no SCITT Receipt with an inclusion proof in unprotected header 394. |
| P3 | External cryptographic review | The review pack and cross-language vectors are published. No third party has audited the Zig WASM verifier or the Web Crypto fallback. |

## Security posture

### Holds

- Receipts are tamper-evident. A third party can verify offline with a pinned public key. Evidence: `internal/receipt/receipt.go`, `cmd/selo/cmd_verify.go`
- Policy is evaluated in selo run, outside the agent's discretion. Evidence: `internal/pipeline/pipeline.go`, `internal/runner/runner.go`
- The command backend delegates signing to an external program, so the private key never enters Selo or an agent-readable file. Evidence: `internal/receipt/signer.go`
- Receipts export as DSSE and in-toto statements, and the verifier accepts both. Evidence: `internal/receipt/dsse.go`, `cmd/selo/cmd_verify.go`
- A revoked signing key fails verification even when its receipt signature is mathematically valid; rotated keys remain valid for historical receipts. Evidence: `internal/receipt/truststore.go`, `cmd/selo/cmd_verify.go`

### Conditional

- Non-repudiation is enforceable only with the command backend, --require-keysource=command, and a pinned --pubkey. The default file backend is attributable and tamper-evident, not enforceable. Evidence: `internal/receipt/signer.go`, `SECURITY.md`
- A SCITT Signed Statement proves who issued the statement. It is not a SCITT Receipt and does not claim VDS registration, inclusion, or non-equivocation. Evidence: `docs/scitt-profile.md`, `internal/scitt/statement.go`

### Gaps

- No OS sandbox. Containment is a git worktree only; docker and local strategies are refused. Selo limits what is accepted and recorded, not what the agent executes.
- Timestamps and Rekor are opt-in follow-up commands, not part of selo run. Offline runs record Timestamp: ABSENT.
- The Zig WebAssembly verifier kernel is unaudited, and the project has a single maintainer.
- No public hosted verifier or shared receipt log. The verification API must be self-hosted; there is no project-operated endpoint.

## What is urgent

The highest risk is not a missing feature. It is another week of building without a single conversation.

- **1 · now** — The tracker has 0 rows. Send 10 messages a day for 3 days.
- **2 · gate** — 30 sent → 10 calls → 3 real-repo installs → 1 paid pilot or LOI.
- **3 · signal** — "Can we run this in CI?" → build the CI-witness action.yml (P0).
- **4 · no signal** — Replies without installs: wrong wedge. No replies: wrong channel. No pain: kill.

Kill gate at day 90: three external teams with written compliance willingness. Today: 0 of 3.
