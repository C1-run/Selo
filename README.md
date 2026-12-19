<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/logo-word-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="docs/brand/logo-word-light.svg">
    <img src="docs/brand/logo-word-light.svg" width="300" alt="Selo — Don't trust the agent. Verify the receipt.">
  </picture>
</p>

# Your AI coding agent says it's done. Selo shows you exactly what it did.

[![CI](https://github.com/C1-run/Selo/actions/workflows/ci.yml/badge.svg)](https://github.com/C1-run/Selo/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/C1-run/Selo)](https://github.com/C1-run/Selo/releases)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Go Report Card](https://goreportcard.com/badge/github.com/C1-run/selo)](https://goreportcard.com/report/github.com/C1-run/selo)

[Changelog](CHANGELOG.md) · [Verifier](https://selo.c1.run/verify.html) · [Policy generator](https://selo.c1.run/policy.html) · [Honest limits](#honest-limits-read-before-adopting) · [How it differs](#how-selo-differs-from-sigstore-slsa-and-code-review) · [Contributing](CONTRIBUTING.md) · [selo.c1.run](https://selo.c1.run)

## See it in 10 seconds (no repo, no account, no API key)

```bash
# Install — verifies SHA-256 + cosign signature, fails closed
curl -fsSL https://raw.githubusercontent.com/C1-run/Selo/main/install.sh | bash
# or: go install github.com/C1-run/selo/cmd/selo@latest

# Prove every safety control fires: plants a secret, .env edit, fake claim & deleted test
selo selftest
```

You'll see four violations caught, four receipts written, and `selo verify` confirming
each one's signature. No setup required — this is Selo's guarantee about itself.

**No install?** Verify the public sample receipt in your browser at
[selo.c1.run/verify.html](https://selo.c1.run/verify.html) — the Ed25519 check runs
locally (Zig-compiled WebAssembly kernel, Web Crypto fallback), nothing is uploaded.
Generate a starter `config/selo.yaml`, task, and CI workflow at
[selo.c1.run/policy.html](https://selo.c1.run/policy.html).

## What it does

Selo runs any AI coding agent (Claude Code, Cursor, OpenCode, GPT, …) in a **throwaway Git
worktree** — your checkout is never touched. After the agent finishes, Selo audits **the real
diff** against your rules and emits an Ed25519-signed receipt for every outcome, pass or fail.

The question changes from *"did the agent say it's done?"* to *"can I prove what it did?"*

```
Receipt:    c1f-1791161998185566000
Verdict:    FAILED_SAFETY   ← blocked a forbidden-file edit
Diff hash:  OK
Signature:  OK
Result:     VALID           ← verifiable offline by anyone
```

```bash
# Anyone can re-check this — not just you
selo verify runs/run-abc/receipt.json --pubkey <fingerprint>
```

![Selo catches a forbidden-file edit: the task is rejected with FAILED_SAFETY, and the receipt verifies](docs/demo.gif)

## What it checks

| Check | What fires |
|---|---|
| Forbidden files | Agent edited `.env`, a key file, or anything you declared off-limits |
| Scope violations | Changed file is outside your `permission_allowlist` globs |
| Secret scan | Hardcoded credential in the diff (with leetspeak/zero-width folding) |
| Forbidden claims | Agent wrote "tests pass" or "no errors" when they don't |
| Test tampering | Test deleted, skipped, or weakened to make a suite pass |
| Required commands | `go test ./...` (or any command you configure) exited non-zero |
| Patch/round limits | Agent exceeded the change budget you set |

## Wire into your MCP client (Claude Code, Cursor, OpenCode, Kiro)

```bash
# Claude Code — one command
claude mcp add selo -- selo mcp serve
```

Or add to your MCP config (`.mcp.json`, `.cursor/mcp.json`, `.kiro/settings/mcp.json`):

```json
{
  "mcpServers": {
    "selo": { "command": "selo", "args": ["mcp", "serve"] }
  }
}
```

### HTTP/SSE for remote MCP clients

`selo mcp serve-http` exposes the same tools over HTTP. It binds to
`127.0.0.1:8742` by default and needs no token on loopback:

```json
{ "mcpServers": { "selo": { "type": "sse", "url": "http://127.0.0.1:8742/mcp" } } }
```

A non-loopback bind requires `SELO_MCP_TOKEN` (bearer auth, constant-time
comparison); browser callers additionally need `--allow-origin https://your-app`
— there is no wildcard CORS. Requests are capped at 1 MiB. Selo does not
terminate TLS: put a TLS reverse proxy in front before sending a token over a
network. `GET /health` is a liveness probe.

## YOLO mode, but witnessed

`selo yolo` is the one-command version of running an agent with no permission
prompts. The agent runs in Selo's throwaway worktree; Selo runs the real policy,
limits, secret scan and test-integrity checks and signs a receipt:

```bash
# Team/CI use: the signer sits outside the agent's reach
SELO_SIGNER=command SELO_SIGNER_COMMAND="op run -- selo-sign" \
SELO_SIGNER_PUBKEY=<base64> selo yolo "fix the login bug" --agent claude

# Local experiment: attribution only, explicitly acknowledged
selo yolo "add a health endpoint" --agent codex --allow-file-signer

# Same downgrade for a plain run:
selo run "add a health endpoint" --allow-file-signer

# See what it would run without running it
selo yolo "refactor X" --agent opencode --dry-run
```

Need a signature the agent could not have produced? `docs/ci-witness/README.md`
wires a trusted `workflow_run` job that re-verifies the receipt, recomputes the
diff from git, and cosign-signs an in-toto witness with the workflow's OIDC
identity. The agent's receipt is unchanged; verifiers pin both identities.

Be honest about what this is: the agent has your user's privileges and Selo
does **not** provide an OS sandbox — containment is a git worktree. Since
v0.9.0 the default is an external `command` signer: `selo run` fails closed
rather than signing with a file the agent can read. Opting down to a `file`
signer is explicit (`--allow-file-signer` or `signer_policy: attributable`) and
yields attribution evidence only. Verify with `selo verify --pubkey <pinned>
--require-keysource=command` when the receipt has to convince someone outside
your machine (ADR-008).

## Why Selo

- **Contained.** Every task runs in a throwaway git worktree — the agent never touches your checkout.
- **Audited.** Seven check categories run on the real diff after the agent finishes.
- **Signed.** Every outcome gets an Ed25519-signed receipt over canonical JSON, with a content hash.
- **Verifiable.** `selo verify --pubkey <fingerprint> <receipt.json>` lets anyone — not just you — prove the receipt was signed by the trusted key and not doctored.
- **Surfaced.** Receipt cards render into GitHub job summaries and PR comments, where merge decisions happen.
- **Embeddable.** `selo mcp serve` exposes the real checks to any MCP client.

## Quick Start in your repo

```bash
selo keys generate                                          # one-time: writes ~/.selo/signing-key
selo init                                                   # writes config/selo.yaml
```

Edit `config/selo.yaml` before a real run. Default mock mode makes no code changes.
Use OpenCode (installed + authenticated), or `real` with an explicit command:

```yaml
runner:
  mode: opencode
```

```bash
selo run "fix the login bug"                                # runs in a throwaway git worktree
selo receipt list                                           # find the receipt ID
selo receipt show RUN_ID --format text                      # replace RUN_ID with the printed ID
selo verify runs/run-RUN_ID/receipt.json --pubkey <fp>      # fp from `selo keys pub`
```

A rejected run exits 1 and still writes a receipt. Inspect it, adjust the task or policy,
then rerun. Installation may bootstrap cosign and prompt for sudo.

## Honest limits (read before adopting)

- **Post-execution audit, not prevention.** Selo rejects violating changes inside a contained worktree; it does not intercept the agent mid-run.
- **Worktree containment, not a sandbox.** `containment.strategy: docker` or `local` is refused with an error. If you need container isolation, pair Selo with one.
- **Heuristics, not SAST.** Catches secrets, forbidden files, forbidden claims, scope violations, and test tampering — it does not find SQLi or CVEs.
- **Local key trust domain is opt-in.** `selo run` defaults to `signer_policy: isolated` and refuses file/keychain signers unless `--allow-file-signer`, `--dev`, or `signer_policy: attributable` is explicit. With an external command signer, a third party can enforce the separation using `selo verify --require-keysource=command --pubkey <fp>`. See [SECURITY.md](SECURITY.md#threat-model-what-a-receipt-does-and-does-not-prove).

<details>
<summary><strong>Full v0.10 capability &amp; threat-model reference (ADRs, TSA, Rekor, in-toto/DSSE)</strong></summary>

### What works in v0.10

| Capability | Status in v0.10 |
|---|---|
| Post-run safety audit (forbidden file edits, forbidden claims, secret scan, patch/round limits, test integrity) | Enforced on the diff and worktree after the agent runs. Violations reject the task (exit 1) and produce a signed receipt. Since v0.7.0 the **required-commands gate is on by default**: a configured command (`--commands`) that exits non-zero overrides the verdict to `FAILED_REQUIRED_COMMANDS`; `--no-require-commands-pass` restores recording-only. |
| `opencode.permission_allowlist` | Enforced as a post-run scope check: with a non-empty allowlist, any changed file that does not match it (repo-relative glob patterns; directory prefixes like `src/` or `src/**`) rejects the task. It does not sandbox the agent process itself. |
| `selo verify` | Re-checks a receipt's content hash and Ed25519 signature; `--anchor` also verifies the git anchor. With `--pubkey <fingerprint\|file>` it proves the signer (provenance); without it, reports `Provenance: UNPINNED_*` — internally consistent but not proven who signed. Since v0.10 it also applies `~/.selo/trust-store.json`: revoked keys fail, rotated keys remain valid for old receipts, and `--require-trusted-signer` rejects unknown keys. |
| Key lifecycle | `selo keys trust\|list\|revoke\|rotate` maintain a multi-key trust store. Rotation retires active keys without invalidating historical receipts; revocation is permanent and fails every receipt signed by that key. Share the store across verifiers with `--trust-store`. |
| `selo verify serve` | Local HTTP verifier: `POST /verify`, `GET /receipts` (task/verdict/key/time filters) and `GET /receipts/{id}`. Loopback by default; off-loopback requires a bearer token, CORS is an explicit allowlist, and bodies are capped at 1 MiB. It verifies locally and never signs. |
| SCITT profile | `selo receipt scitt` exports a receipt as an RFC 9943 COSE_Sign1 Signed Statement; `selo receipt scitt-verify` checks the COSE signature and claims. This is not a Transparency Service Receipt and claims no inclusion proof. See [docs/scitt-profile.md](docs/scitt-profile.md). |
| Crypto review pack | Deterministic Go-generated RFC 8032 and SHA-256 vectors are cross-checked against the Zig WASM kernel. Scope, threat model, claims, non-claims and reviewer checklist are in [docs/crypto-review/README.md](docs/crypto-review/README.md). The kernel is prepared for review, not audited. |
| `selo receipt` | `receipt list` and `receipt show` render a receipt as a decision card — always including its integrity state — with `--format github` ready for a CI job summary or a PR comment; `receipt show` also takes `--pubkey`. A reusable workflow posts the card as a sticky PR comment (see [Surfacing receipts on pull requests](#surfacing-receipts-on-pull-requests)). |
| `selo receipt export` | Re-signs a receipt as an **in-toto Statement v1** wrapped in a **DSSE** envelope (`--format in-toto`), so third parties can verify with standard tooling (cosign, slsa-verifier) without installing Selo. The signature covers the DSSE PAE over the exact statement bytes. `selo verify` accepts an envelope too. The native `receipt.json` is unchanged. |
| Signed receipts | Ed25519 over canonical receipt JSON. `selo keys generate` writes a signing key (mode 0600), which Selo then **loads automatically** (`~/.selo/signing-key`) — no env var needed. Signing is fail-closed: with no key at all, `selo run` exits non-zero unless you pass `--dev` (ephemeral per-process key, stamped `key_mode: ephemeral`). Every receipt records `key_mode`, and binds the audited change (`diff_hash`), the effective policy (`policy_hash`), the build (`selo_version`), and the check-set semantics (`checks_version`) into the signed bytes. |
| Pluggable signer | `SELO_SIGNER` picks where the key lives: `file` (opt-in via `--allow-file-signer`), `keychain` (seed in the OS keychain — `selo keys store --keychain`), or `command` (an external program signs; Selo holds no key at all — `SELO_SIGNER_COMMAND`). Only `command` with a non-extractable key moves the signer out of the agent's trust domain (ADR-008). Every receipt records the signed `key_source`, and a third party **enforces** that separation with `selo verify --require-keysource=command` — a receipt signed by the same user's `file` key is then rejected (ADR-008). |
| Trusted timestamp | `selo run --tsa <url>` obtains an **RFC3161 timestamp** over the receipt hash from an external authority (ADR-005), so the signing time cannot be back-dated. `selo receipt timestamp <id> --tsa <url>` retrofits one onto an existing receipt. `selo verify --tsa-ca <pem>` anchors the token to a trusted TSA (chain + timestamping EKU); `--require-tsa` gates on it. Fail-closed: an unreachable TSA fails the run unless `--tsa-soft` records the absence explicitly. |
| Transparency log | `selo run --rekor <url>` logs the receipt hash in a **Sigstore Rekor** log (ADR-006), so a receipt cannot be equivocated or quietly withdrawn. Only the hash is published — Rekor stores the envelope/payload *hashes*, never the receipt, task name, or file paths. `selo verify --rekor-pubkey <pem>` recomputes the RFC 6962 inclusion proof to the checkpoint root and verifies the log's checkpoint signature; `--require-rekor` gates on it. |
| Verified releases | Selo's own releases are signed and independently verifiable (ADR-002, ADR-003). Each ships `checksums.txt` (sorted SHA-256), `checksums.txt.sigstore.json` (cosign **keyless** signature over it — no long-lived key), and `multiple.intoto.jsonl` (**SLSA Build L3** provenance). `install.sh` verifies the checksum and the signature, pinning **both** the workflow identity and the OIDC issuer, and fails closed if either check fails or `cosign` is absent. Verify by hand with `cosign verify-blob` and `slsa-verifier` — see SECURITY.md "Verifying a release". A release gate also fails the build if a darwin binary lacks the Mach-O `LC_UUID` load command, which newer macOS dyld requires — integrity alone cannot prove a binary starts. |
| `selo mcp serve` | Exposes the real checks over the Model Context Protocol (stdio), so MCP clients audit with the actual engine instead of a reimplementation. |
| Containment | Git worktree only. `containment.strategy: docker` or `local` is refused with an error instead of silently running in a worktree. |
| Real-time interception | Does not exist. The audit is post-execution only. |

## Why not Selo

Honest counterpoints — read these before adopting:

- **It is post-execution audit, not prevention.** Selo documents and rejects violating changes inside
  a contained worktree; it does not intercept the agent mid-run. A violating change is contained and
  never merged, but it did happen.
- **The checks are heuristics, not SAST.** Forbidden claims and secret scans are pattern-based
  (with leetspeak/zero-width folding). Selo governs agent *behavior*; it does not find SQLi. Pair it
  with a real scanner — see [the pipeline](#the-pipeline) below.
- **Containment is worktree-only.** Docker isolation is refused, not silently degraded. If you need
  container isolation today, Selo is not it.
- **An explicit opt-down shares the signer's trust domain with the agent.** `selo run` defaults to
  `signer_policy: isolated` and refuses file/keychain signers. If you pass `--allow-file-signer` or
  set `signer_policy: attributable`, an agent running as the *same OS user* can still read
  `~/.selo/signing-key` and forge a receipt that passes `selo verify --pubkey`. Treat such a receipt
  as tamper-evident evidence of what Selo observed, **not** as non-repudiable proof of agent
  behavior. See [SECURITY.md](SECURITY.md#threat-model-what-a-receipt-does-and-does-not-prove).
  With the default `command` signer the separation is **enforceable**, not just advisory:
  `selo verify --require-keysource=command` rejects any receipt whose key was not delegated to an
  external signer (ADR-008). Pair it with `--pubkey`: `key_source` is self-asserted, so the gate
  alone cannot tell a genuinely external signer from a receipt signed locally and merely labelled
  `command`.
- **Attribution is conditional, not a default.** With `--tsa` (ADR-005) and `--rekor` (ADR-006)
  a receipt carries an externally verifiable signing time and a public, append-only log entry. But
  both attest to *a signature by some key* — so they only mean something when that key is outside the
  agent's trust domain (the ADR-008 `command` backend). Under the default isolated policy the
  signer is external; an explicit `file` opt-down has the honest ceiling of **operator-signed and
  tamper-evident**, with no non-repudiation claim. When the `command` signer uses a non-extractable
  key, `selo verify --require-keysource=command --pubkey <signer>` lets a third party **require**
  that the key was external. The gate is enforced
  only together with `--pubkey`, because `key_source` is self-asserted: without a pinned key a receipt
  that merely claims "command" would pass. See
  [ADR-007](docs/decisions/ADR-007-tiered-non-repudiation-claim.md) and
  [ADR-008](docs/decisions/ADR-008-signer-trust-domain.md).
- **No accuracy numbers.** There is no annotated dataset, so no claim is made about how often the
  checks are right.
- **Linux and macOS binaries.** Windows has no release artifacts yet (build from source works).
- **Young project.** v0.8, one maintainer, breaking config changes possible before 1.0 — tracked in
  the [changelog](CHANGELOG.md).
- **The receipts are run-signed, not receiver-signed.** The receipt-protocol literature
  ([arXiv 2606.04193](https://arxiv.org/abs/2606.04193)) draws the line we are on the wrong side of
  by default: a log produced by the party being recorded can be repudiated by that party. Selo's
  honest ceiling under the default setup is *operator-signed, tamper-evident* evidence (see the
  trust-domain bullet above); the structural answer — an independent receiver (CI) co-signing the
  receipt — is designed for, not built yet.

</details>

## How Selo differs from Sigstore, SLSA, and code review

Selo signs a different object. Sigstore and SLSA attestations answer *"where did this build
artifact come from"* — build provenance. Code review (human or Copilot-style) answers *"does a
reviewer like this change"*. Neither answers the question Selo is built for:

**What did one agent run actually touch, did it violate the rules I set, and can a third party
re-check that without trusting me?**

- **Sigstore / cosign / SLSA** sign build artifacts and CI provenance — not an agent run's policy
  audit. Selo reuses their formats (DSSE / in-toto export, Rekor transparency log) instead of
  inventing new ones.
- **Sandboxes** (containers, VMs) contain execution — they do not produce a portable, signed audit
  of the diff.
- **Agent code review** produces opinions — not a policy verdict bound to a content hash that
  rejects the run.
- **Claude Code hooks / Cursor rules** run inside one agent — Selo is cross-agent and post-run, so
  the evidence survives outside any single vendor's tooling.

If your question is build provenance, use Sigstore and SLSA — they are excellent, and Selo
verifies against them. If your question is "can I hand an agent-authored change to someone who
does not trust me", that is the gap Selo fills.

## Does Selo reduce token burn?

Not by intercepting the agent — the audit is post-run by design. But three mechanisms stop the
most expensive loop: the agent claiming "done" while it is not.

- **Iteration budget.** The policy's patch/round limits cap how many rounds one task may consume;
  a run that exceeds them is rejected, so a runaway agent cannot loop unbounded inside a task.
- **A hard verdict.** With `--commands` (on by default since v0.7), a failing test exits the run
  as `FAILED_REQUIRED_COMMANDS`. The decision comes from the receipt, not from the agent's
  optimism — which is usually what keeps you re-prompting.
- **A record you can stop on.** The signed receipt is the artifact that says "this task is dead,
  start a new one" — instead of another round of "try again".

What it does not do: stop a run mid-flight. If an agent is burning tokens right now, Selo is not a
kill switch; use your runner's timeout and budget for that. Selo makes the spend auditable and the
verdict final.

## Use in CI

Surface the verdict where the merge decision happens — a GitHub Actions job summary, no extra
permissions or tokens needed:

```yaml
- name: Run Selo task
  run: |
    go build -o selo ./cmd/selo/
    # `selo run` exits non-zero when the task is rejected — do NOT append
    # `|| true`. That would disable the gate this job exists to enforce.
    ./selo run "NOOP"

- name: Post receipt card
  if: always()   # still surface the receipt when the task was rejected
  run: |
    receipt=$(ls -t receipts/*.json | head -1)
    ./selo receipt show "$receipt" --format github >> "$GITHUB_STEP_SUMMARY"
```

The card always shows the receipt's integrity state. Anyone can reproduce the
check with `selo verify <receipt.json>`.

**A configured command that exits non-zero fails the run.** Since v0.7.0 the
required-commands gate is **on by default**: `--commands` entries are enforced,
not just recorded, and a non-zero exit overrides the verdict to
`FAILED_REQUIRED_COMMANDS` (which `selo run` exits 1 on). Pass
`--no-require-commands-pass` (or `require_commands_pass: false`) to go back to
recording-only behavior — the receipt still says `commands_ok: false`, but the
job passes:

```bash
./selo run "Add feature X" \
  --commands "go test ./..." --commands "go vet ./..."

# Recording-only, the pre-v0.7.0 behavior:
./selo run "Add feature X" --commands "go test ./..." --no-require-commands-pass
```

> ⚠️ **The default changed in v0.7.0** (introduced opt-in as
> `--require-tests-pass` in v0.6.5; renamed because `--commands` accepts any
> command, and a failing `go build` is not a failing test). With the gate on,
> SUCCESS implies every configured command exited 0. With it off, SUCCESS
> means only that the agent's run was not rejected — the command's exit code
> is still in the receipt. Both are honest; they answer different questions.
> Pick one deliberately and say so in your runbook. See
> [docs/releases/v0.7.0.md](docs/releases/v0.7.0.md).

<details>
<summary><strong>OpenCode integration</strong></summary>

Selo ships an OpenCode plugin providing safety tools directly in your editor:

```bash
# Start OpenCode in your project
opencode

# Use Selo tools
selo_daemon_status                     # Check queue state
selo_submit_task goal="fix the bug"    # Submit a task
selo_task_status taskId="run-xxx"      # Check receipt
selo_safety_scan                       # View safety results
selo_compliance_check stepsFile="steps.json"  # GateChain check
```

Or serve the checks over the Model Context Protocol: `selo mcp serve`.

</details>

<details>
<summary><strong>ZCode integration</strong></summary>

A ZCode skill teaches ZCode to submit tasks to the Selo daemon and surface the
receipt verdict in the conversation before claiming a task done:

```bash
# Into a project (tracked with the repo) or ~/.agents/skills/ (all projects)
cp -r .agents/skills/selo <project>/.agents/skills/
```

To wrap ZCode itself as the runner — Selo contains ZCode's run in a worktree,
audits the diff, and signs a receipt — see `config/selo.zcode.yaml`.

</details>

<details>
<summary><strong>Configuration</strong></summary>

Create `config/selo.yaml`:

```yaml
forge:
  poll_interval_sec: 5
  default_max_minutes: 30
  runner:
    mode: opencode
    command: opencode
  opencode:
    model: anthropic/claude-sonnet-4-5
    agent: default
    permission_allowlist:
      - "/project/src/*.go"
      - "/project/tests/*"
```

The loader refuses config Selo cannot honor (unimplemented containment
strategies, unknown runner modes) and warns about keys it does not read.

</details>

## The pipeline

Every task goes through:

1. **Governor**: Policy enforcement, forbidden claims detection
2. **Scans**: Secret scanning, forbidden file edit detection
3. **Pinocchio**: Consistency verification, test integrity checks
4. **GateChain**: Compliance validation, receipt generation

**Non-goals (yet).** Selo is not a vulnerability scanner. It governs agent
*behavior* — scope violations, test tampering, secret smuggling, false claims —
and produces auditable receipts. It does not find SQLi or CVEs; pair it with a
real SAST tool.

**Scope.** The verdict is a **post-execution audit** of the real diff, not
real-time inline interception. A violating change is contained in the worktree,
rejected with a signed receipt, and never merged — but it did happen.

### What the receipt says about tests

Two fields are easy to confuse. Read them carefully:

- **`scans_passed`** is about the **safety scans only** — forbidden files,
  forbidden claims, and the secret scan. It says **nothing** about whether your
  test suite passed. A run can have `scans_passed: true` while every configured
  command failed.
- **`commands_ok` / `command_exit_codes`** are about the **configured commands**,
  and are derived from their **exit codes**. `commands_ok` is `true` only when
  every configured command exited 0, `false` when at least one did not, and
  **absent** when no command was configured (there is then nothing to assert).
  `command_exit_codes` records each command's exit code in order; `-1` means the
  command never ran. (Named `tests_ok` / `test_exit_codes` before v0.7.0.)

Since v0.7.0 the **required-commands gate is on by default**: a configured
command that exits non-zero overrides the verdict to
`FAILED_REQUIRED_COMMANDS`. Before v0.7.0 the verdict keyed off the agent's
exit code and a failing command only showed up as `SUCCESS_WITH_RECEIPT` with
`commands_ok: false` — the recording-only behavior. Both modes are honest; they
answer different questions.

To restore the recording-only behavior:

```bash
selo run "<goal>" --commands "go test ./..." --no-require-commands-pass
# or: require_commands_pass: false in config/selo.yaml
```

`--no-require-commands-pass` keeps the receipt's `commands_ok` /
`command_exit_codes` record but leaves the verdict to the agent's exit code.

### Surfacing receipts on pull requests

A receipt nobody reads is a log, not evidence. Selo ships a reusable workflow
that verifies a receipt, renders its decision card, and posts it as a sticky
PR comment (updated in place on re-run) plus a job summary:

```yaml
jobs:
  selo-receipt:
    permissions:
      contents: read
      pull-requests: write
    uses: C1-run/Selo/.github/workflows/receipt-comment.yml@main
    with:
      receipt-path: runs/run-abc123/receipt.json
      # pubkey: <fingerprint or key file>  # pin the signer in the card
      # fail-on-invalid: true              # fail the job when verify fails
```

Selo dogfoods the whole arc on its own pull requests — every PR runs a
mock-mode task through the pipeline and posts the resulting card (see
`.github/workflows/receipt-dogfood.yml`).

## Architecture

```
selo/
├── cmd/selo/               # CLI commands (Cobra)
├── internal/
│   ├── containment/        # Unified isolation interface
│   ├── mcpserver/          # MCP stdio server (selo mcp serve)
│   ├── opencode/           # Native Go OpenCode adapter
│   ├── pipeline/           # Safety checks
│   ├── receipt/            # Cryptographic receipts
│   └── ...
├── landing/                # Static site (selo.c1.run): verifier, policy generator, solutions
├── tools/selo-site/        # Zig static server + WASM Ed25519 kernel + Playwright suites
├── pilot/                  # Early-access pilot materials
├── samples/                # Example configs, tasks, and receipts
├── docs/                   # Architecture, API, configuration, ADRs, release notes
├── .opencode/              # OpenCode plugin
└── .agents/skills/selo/    # ZCode skill
```

## Roadmap

Selo is v0.8 — one maintainer, moving deliberately. The near-term focus is the
engine: tighter checks, and the pieces needed for anyone to verify a receipt
independently. No accuracy claims until there is a dataset. See
[CHANGELOG.md](CHANGELOG.md) for what shipped, and
[What works](#what-works-in-v010) for the current capability list.

## Development

```bash
make check    # build + vet + gofmt-check + full test suite
make test     # SELO_HOME=$PWD go test ./... -count=1
make build    # go build -o selo ./cmd/selo/

# Landing site + Zig tooling (needs Zig 0.17.x and Node.js/Playwright)
tools/selo-site/test/run.sh   # Zig unit tests, release build, Playwright suites
```

## Uninstall / cleanup

1. Remove the MCP server entry from your client config (e.g. `claude mcp remove selo`,
   or delete the `selo` block from `.mcp.json` / your client's config file).
2. Remove the binary: delete `$(go env GOPATH)/bin/selo` if installed via `go install`,
   or the path printed by install.sh if installed via the script.
3. Delete the policy file you added (`config/selo.yaml`) and any Git worktrees created
   for runs (remove them with `git worktree remove <path>`).
4. Receipts already written to disk and receipt cards already posted to GitHub job
   summaries / PR comments are not removed by uninstalling — delete them manually if
   you need them gone.

Note: Selo does not modify Claude Code's own files; it reads your repo and runs agents
in separate worktrees.

## License

Apache-2.0 — see [LICENSE](LICENSE) for details.

Selo is maintained by [C1-run](https://github.com/C1-run) — reach the team at
team@c1.run. Forks must use a different name to avoid confusion.

**Open-core boundary:** everything in this repository is open source under
Apache-2.0 — the CLI, containment, every safety check, the receipt format,
the verifier, the plugins, and the MCP server. Hosted, org-scale features
(central receipt ledger, team policy distribution, SSO/RBAC, compliance
exports) may be offered as separate commercial services later; none of that
is in this repository, and none of it is being built yet. The checks and the
verifier will never be paywalled — a receipt you cannot verify independently
is not non-repudiable.
