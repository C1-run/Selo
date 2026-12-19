# CI witness: make the receipt somebody else can challenge

`selo receipt witness` and the `C1-run/Selo` GitHub Action add a second signer
to a Selo run. The agent's receipt keeps its own Ed25519 signature. A trusted
CI job then re-verifies that receipt, recomputes the audited diff from **git
objects**, and cosign-signs an in-toto statement with the workflow's OIDC
identity. The result is a pair of independently verifiable claims:

1. **Agent receipt** — signed by the key pinned with `selo verify --pubkey`.
2. **CI witness** — signed by GitHub OIDC, binding the receipt hash and the
   recomputed diff hash to a specific workflow on a specific ref.

This is the deployment described in [ADR-008](../../decisions/ADR-008-signer-trust-domain.md)
for putting the signer outside the agent's trust domain. It is a **witness**,
not a re-signature of the agent's receipt: the receipt is unchanged.

## What the witness checks (fail closed)

`selo receipt witness receipt.json --repo <git-dir> --base <sha> --head <sha> --pubkey <key>`

| Check | Why |
| --- | --- |
| `--pubkey` present and matching | Without an out-of-band key pin, a receipt signed by any key would pass. No pin, no witness. |
| Ed25519 signature valid | The receipt's canonical JSON must verify under that pinned key. Tampered receipts are refused. |
| `git diff <base> <head> --no-color` sha256 == `receipt.diff_hash` | The agent cannot claim one diff while CI witnesses another. Only git objects are read — no PR code is checked out or executed. |
| `receipt.base_commit` matches the resolved base | A receipt from a different starting point cannot be replayed. |

The emitted statement records both the receipt's own claims and the values CI
recomputed, so a verifier can see exactly what was checked.

## Trust boundary (do not skip)

The action must run in a **`workflow_run` workflow defined on the default
branch**, triggered by an untrusted `pull_request` workflow that only uploads
artifacts. GitHub grants `id-token: write` and secrets to the `workflow_run`
job — never to the fork PR job. See [`.github/workflows/ci-witness.yml`](../../.github/workflows/ci-witness.yml)
for the complete wiring.

Rules:

- Never `actions/checkout` the PR ref in the witness job. Fetch the two commit
  SHAs and read their objects; execute nothing from the change.
- Grant `actions: read`, `contents: read`, `id-token: write` — nothing else.
- Pin both identities when verifying: the agent key with `--pubkey`, and the
  CI signer with cosign `--certificate-identity-regexp` and
  `--certificate-oidc-issuer`. Neither alone is sufficient.
- Pin `selo-ref` to a tag, not a moving branch, in production.
- `cosign` is fetched at a pinned digest (v3.1.2,
  `f7622ed3…e7cf`). `sigstore/cosign-installer@v3` cannot install cosign v3.x.

## Use it

In the trusted workflow, after downloading the receipt artifact:

```yaml
permissions:
  actions: read
  contents: read
  id-token: write

steps:
  - uses: C1-run/Selo@v0.8.2
    with:
      receipt-path: _incoming/receipt.json
      base-sha: ${{ steps.meta.outputs.base }}
      head-sha: ${{ steps.meta.outputs.head }}
      pubkey: ${{ vars.SELO_AGENT_PUBKEY }}
      repo-path: _selo-objects
      selo-ref: v0.8.2
      identity-regexp: '^https://github.com/OWNER/REPO/\.github/workflows/ci-witness\.yml@refs/heads/main$'
```

Verify the result offline:

```bash
selo verify --pubkey <agent-pubkey> --require-keysource=command receipt.json
cosign verify-blob --bundle witness.statement.json.sigstore.json \
  --certificate-identity-regexp '^https://github.com/OWNER/REPO/\.github/workflows/ci-witness\.yml@refs/heads/main$' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  witness.statement.json
```

`--require-keysource=command` still has to be satisfied by the **agent**
receipt: the CI witness proves who observed it, not that the agent's own signer
was external. If the agent ran with the `file` backend, the witness tells you
so in `receipt_key_source`.

## What this does not prove

- It does not prove the audit *logic* was correct. A verifier still has to
  trust the pinned Selo version (`selo_version` / `checks_version` fields).
- It does not provide a trusted timestamp or transparency proof by itself.
  Combine with `--tsa` (ADR-005) and `--rekor` (ADR-006) on the agent run.
- It cannot make a `file`-backend receipt enforceably non-repudiable. For that,
  the agent run itself must use `SELO_SIGNER=command` with a non-extractable key.
