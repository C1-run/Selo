# Deployment Guide

How to install and run Selo where your repositories live.

Selo is a CLI, not a hosted service. It runs inside your repository (or your CI
runner), executes the coding agent in a throwaway Git worktree, audits the
resulting diff, and writes a signed receipt. Nothing is uploaded, and there is
no server component to operate.

## Install

### Release binary (recommended)

`install.sh` downloads the release asset for your platform, verifies
`checksums.txt` against the cosign **keyless** signature and the SLSA build
provenance, and fails closed if verification cannot be completed.

```bash
curl -fsSL https://raw.githubusercontent.com/C1-run/Selo/main/install.sh | bash
```

You can also download an asset directly from
[Releases](https://github.com/C1-run/Selo/releases). Each release ships:

| Asset | Purpose |
|---|---|
| `selo-linux-amd64`, `selo-linux-arm64` | Linux binaries |
| `selo-darwin-amd64`, `selo-darwin-arm64` | macOS binaries |
| `checksums.txt` | Sorted SHA-256 of every binary |
| `checksums.txt.sigstore.json` | Cosign keyless signature over `checksums.txt` |
| `multiple.intoto.jsonl` | SLSA Build L3 provenance |

Verify by hand with `cosign verify-blob` and `slsa-verifier` — see
[SECURITY.md](../../SECURITY.md#verifying-a-release).

### Go install

```bash
go install github.com/C1-run/selo/cmd/selo@latest
```

### Build from source

Go **1.24 or newer** is required. Go < 1.24 omits the Mach-O `LC_UUID` load
command from darwin binaries, and newer macOS `dyld` refuses to load them.

```bash
git clone https://github.com/C1-run/selo.git
cd selo
CGO_ENABLED=0 go build -ldflags="-s -w" -o selo ./cmd/selo/
sudo mv selo /usr/local/bin/
```

Confirm the binary starts:

```bash
selo --help
```

## Run in CI

The common deployment is a GitHub Actions workflow in your own repository.
See [Use in CI](../../README.md#use-in-ci) for a complete example. The
reusable workflow `.github/workflows/receipt-comment.yml` verifies a receipt,
renders its decision card, and posts it as a sticky PR comment:

```yaml
jobs:
  selo-receipt:
    permissions:
      contents: read
      pull-requests: write
    uses: C1-run/Selo/.github/workflows/receipt-comment.yml@main
    with:
      receipt-path: runs/run-abc123/receipt.json
      # pubkey: <fingerprint>     # optional: pin the signer in the card
      # fail-on-invalid: true     # optional: fail the job when verify fails
```

Store the base64 signing seed from `selo keys generate` as a repository secret
(for example `SELO_SIGNING_KEY`) and export it in the job that runs
`selo run`. Do not pass `--dev` in CI: an ephemeral key makes the receipt
unattributable across runs.

Selo's own pull requests are dogfooded by
`.github/workflows/receipt-dogfood.yml`, which builds the binary from the PR's
source and runs a mock-mode task through the full pipeline.

## Configuration

Selo reads `config/selo.yaml` relative to the repository root by default; the
global `--config <path>` flag points elsewhere. `selo init` writes a starter
file. The full option reference is in
[configuration/README.md](../configuration/README.md).

Signing key resolution:

- Default: `~/.selo/signing-key` (written by `selo keys generate`, mode 0600).
- `SELO_SIGNER=keychain`: seed stored in the OS keychain (`selo keys store --keychain`).
- `SELO_SIGNER=command`: an external program signs (`SELO_SIGNER_COMMAND`);
  Selo holds no key. Third parties enforce this with
  `selo verify --require-keysource=command --pubkey <fp>`.

Containment is a Git worktree only. `containment.strategy: docker` or `local`
is refused with an error rather than silently degraded; pair Selo with your
own sandbox if you need container isolation.

## Running the daemon (optional)

`selo run` executes one task and exits. `selo daemon` processes tasks from the
repository's queue (`queue/pending`) continuously; `--one-shot` processes one
pending task and exits. Both take the global `--config` flag.

```bash
# Process queued tasks in the current repository
selo daemon --config config/selo.yaml
```

There is no bundled systemd unit or container image. If you run the daemon
under a process supervisor, point it at the repository:

```ini
[Unit]
Description=Selo task daemon
After=network.target

[Service]
Type=simple
User=selo
WorkingDirectory=/srv/your-repo
ExecStart=/usr/local/bin/selo daemon --config /srv/your-repo/config/selo.yaml
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

Runtime state lives inside the repository and is gitignored: `runs/` (per-run
receipts, logs, diffs), `receipts/`, `queue/`, `worktrees/`, and `.selo/`
(lock files). Back up `runs/` and `receipts/` if you need the audit history;
the worktrees are disposable.

## Security notes

- Every task runs in a throwaway Git worktree; your checkout is never touched.
- The default `~/.selo/signing-key` is readable by any process running as the
  same OS user. For enforceable separation between the agent and the signer,
  use `SELO_SIGNER=command` with a non-extractable key and verify with
  `--require-keysource=command --pubkey`.
- Receipts prove what was checked and what the audit found; they are not a
  security certification. See [SECURITY.md](../../SECURITY.md) for the threat
  model.
