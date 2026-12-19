# Crypto review pack — browser verifier

This pack is what an external reviewer needs to check the cryptographic parts
of the Selo browser verifier. It is **prepared**, not audited: Selo has not had
a third-party cryptographic review. Do not describe the verifier as audited.

## Scope

| Component | File | Role |
|---|---|---|
| Ed25519 + SHA-256 kernel | `tools/selo-site/src/verify.zig` | WASM exports `selo_verify`, `selo_sha256`, `selo_alloc`, `selo_free` |
| Canonical JSON mirror | `landing/verify-core.js` | Reconstructs `receipt.CanonicalJSON` in JS, including Go HTML-safe escaping |
| Engine selection | `landing/verify-core.js` | Prefers Zig WASM; falls back to Web Crypto |
| WASM artifact | `landing/verify.wasm` | Built by `zig build --release=safe` in `tools/selo-site/build.zig` |
| Cross-language vectors | `tools/selo-site/test/crypto-vectors.json` | Deterministic Go-generated Ed25519/SHA-256/Selo vectors |
| Vector suite | `tools/selo-site/test/crypto.test.mjs` | Runs the vectors against the real WASM module in Chromium |
| Go source of truth | `internal/receipt/sign.go` | `CanonicalJSON`, `SignReceipt`, `VerifyReceipt` |

## What the verifier actually checks

1. Canonical JSON is rebuilt from the receipt object in `ForgeReceipt` field
   order, with Go `omitempty` semantics and HTML-safe escaping.
2. Ed25519 verifies the signature over those canonical bytes with the receipt's
   embedded public key.
3. SHA-256 of the canonical bytes equals `receipt_hash`.
4. SHA-256 of the public key equals the pinned fingerprint, if a pin was given.
5. All of this runs locally in the browser; no receipt is uploaded.

The Zig kernel uses `std.crypto.sign.Ed25519.verifyStrict`, which is
cofactorless and matches Go's `crypto/ed25519.Verify`. The WASM module is
downloaded from the same origin as the page; if it fails to load, the page
falls back to Web Crypto.

## Threat model

- **In scope:** a forged or tampered receipt, a receipt with a mismatched hash,
  a wrong pinned key, malformed base64, length confusion, and a browser that
  silently falls back to a weaker engine.
- **Out of scope:** a compromised hosting origin serving a malicious
  `verify.wasm`, a compromised build machine, browser side-channel attacks,
  and weaknesses in the Web Crypto fallback (which is not constant-time
  guaranteed in every browser).
- **Trust anchor:** the verifier is only as good as the public key the operator
  pins. An unpinned receipt proves self-consistency, not identity.

## Claims we can support today

- RFC 8032 Ed25519 test vectors 1–3 verify in the Zig kernel; flipping a
  signature byte rejects them.
- NIST SHA-256 vectors for empty string, `abc`, and `selo` match the Zig kernel.
- A Go-signed Selo receipt verifies in the WASM kernel and its hash matches.
- The canonical JSON mirror agrees with Go for the receipt shapes in
  `tools/selo-site/test/crypto-vectors.json` and the site fixtures.
- The verifier performs no network request other than fetching the same-origin
  WASM module.

## Claims we do NOT make

- No third-party audit or formal verification of the Zig kernel.
- No side-channel-resistance guarantee in a browser environment.
- No proof that a receipt was logged in a transparency service (see
  `docs/scitt-profile.md`).
- No guarantee for receipt shapes outside the tested field set; the JS
  canonicalizer is a hand-maintained mirror and must be updated when
  `ForgeReceipt` changes.

## Reviewer checklist

| # | Item | Status |
|---:|---|---|
| 1 | Confirm `verifyStrict` matches Go `ed25519.Verify` on small-order and non-canonical points | **Needs external review** |
| 2 | Confirm WASM bounds handling in `selo_verify` for lengths 0, 32, 64 and oversized inputs | Covered by Zig tests; external review welcome |
| 3 | Confirm `selo_alloc`/`selo_free` cannot double-free or alias with JS views | Covered by unit test; external review welcome |
| 4 | Confirm JS canonicalizer matches Go for every `ForgeReceipt` field | Covered by vector + fixture tests; re-run after field changes |
| 5 | Rebuild `verify.wasm` from source and compare behavior with the committed artifact | Run `tools/selo-site/test/run.sh` |
| 6 | Confirm CSP permits WASM but forbids remote script execution | Covered by `public.test.mjs` CSP assertions |
| 7 | Confirm fallback engine is reported to the user, not silently substituted | Covered by `engine()` and result `engine` field |
| 8 | Review the Web Crypto fallback independently; it is not audited | **Needs external review** |

## Reproduce the vectors

```sh
# Regenerate deterministic vectors from Go (no randomness).
go run tools/selo-site/gen-crypto-vectors.go

# Build the WASM kernel, serve the site, and run Zig + Playwright + vectors.
PORT=8931 tools/selo-site/test/run.sh
```

The suite prints a per-vector pass/fail summary. CI runs it on every push via
the `site` job in `.github/workflows/ci.yml`.

## Questions for a reviewer

1. Does Zig 0.17.1's `verifyStrict` reject all small-order public keys that Go
   rejects, and accept exactly the same valid signatures?
2. Is the `selo_alloc` pointer contract safe when WASM memory grows between
   allocation and the JS `Uint8Array` view?
3. Is there a practical browser-side test for canonical JSON that does not
   reimplement the same bug in both languages?
4. What is the minimum evidence needed before dropping the Web Crypto fallback?
