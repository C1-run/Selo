# Selo profile for SCITT Signed Statements

This document defines how a Selo receipt is represented as a SCITT Signed
Statement. It is intentionally narrow.

- Baseline: **RFC 9943**, *An Architecture for Trustworthy and Transparent
  Digital Supply Chains* (Proposed Standard, June 2026).
- COSE receipts: **RFC 9942** (`COSE_Sign1`).
- Media type: `application/scitt-statement+cose` (CoAP Content-Format 277).
- Profile identifier: `https://selo.c1.run/attestation/v1/scitt`.

## What this is — and is not

This profile emits a **Signed Statement**. It proves that a named issuer
issued the statement and that the statement contains a specific Selo receipt.
It is **not** a SCITT **Receipt** from a Transparency Service: Selo does not
operate a VDS, does not issue inclusion proofs, and does not claim
non-equivocation. Do not present the output of `selo receipt scitt` as proof
that a transparency service registered the statement.

There is **no adopted IETF "Agent Record" specification** as of this release.
Earlier internal notes used that phrase as a direction, not as a standard.
This profile is Selo's own mapping onto RFC 9943 and makes no claim to an
Agent Record conformance that does not exist.

## Payload

The COSE payload is the complete Selo receipt JSON, including its own Ed25519
signature and `receipt_hash`. It is the exact bytes a third party passes to
`selo verify <receipt.json>`. The TS sees the payload as opaque (`application/json`).

```json
{
  "receipt_id": "c1f-...",
  "task_id": "...",
  "verdict": "SUCCESS_WITH_RECEIPT",
  "receipt_hash": "sha256(canonical receipt)",
  "public_key": "base64 Ed25519 public key",
  "signature": "base64 Ed25519 signature",
  "key_mode": "persistent",
  "key_source": "command"
}
```

## Protected header (COSE label → value)

| Label | Name | Value |
|---:|---|---|
| `1` | `alg` | `-8` (EdDSA, Ed25519) |
| `3` | `content_type` | `"application/json"` |
| `4` | `kid` | raw 32-byte Ed25519 public key |
| `15` | `CWT Claims` | `{ 1: "https://selo.c1.run", 2: "urn:selo:receipt:<receipt_id>" }` |
| `"selo.receipt_hash"` | extension | hex `receipt_hash` from the payload |
| `"selo.profile"` | extension | `https://selo.c1.run/attestation/v1/scitt` |

The protected header is CBOR-encoded and then wrapped as a byte string, as
required by RFC 9943. Integer labels are encoded as CBOR integers; the two
Selo extension labels are CBOR text strings, which RFC 9943 permits
(`label = int / tstr`).

The unprotected header is an empty map. RFC 9943 requires this before a
Signed Statement is registered; receipts would be added later under label
`394` by a real transparency service.

## Signature

`COSE_Sign1` is signed over RFC 9052 `Sig_structure`:

```text
[
  "Signature1",
  protected_bstr,
  h'',          ; external_aad is empty
  payload_bstr
]
```

The signing key is resolved exactly like receipt signing: `SELO_SIGNER=command`
by default, with `SELO_SIGNER_COMMAND` and `SELO_SIGNER_PUBKEY`. `selo receipt
scitt` refuses to export a receipt whose own signature or hash does not
verify, and re-verifies its own SCITT output before printing it.

## Registration policy (for a future transparency service)

A TS registering this profile MUST:

1. Authenticate the client.
2. Verify the COSE_Sign1 signature over `Sig_structure` with the `kid` key.
3. Require the protected header labels above; reject unknown `alg` values.
4. Require `iss == https://selo.c1.run` and `sub` of the form
   `urn:selo:receipt:<id>`.
5. Verify the inner Selo receipt signature and `receipt_hash`.
6. Reject a statement whose unprotected header is non-empty at registration.
7. Register the statement and return a COSE Receipt (RFC 9942) with an
   inclusion proof, per RFC 9943.

Selo does not perform steps 1 and 7 today.

## Verification

```sh
# Create a Signed Statement from a receipt (default: base64 JSON envelope).
selo receipt scitt c1f-1797583596120526000 > statement.json

# Or write raw CBOR with the registered media type.
selo receipt scitt c1f-1797583596120526000 --out statement.cose

# Verify the COSE signature, claims, and inner receipt.
selo receipt scitt-verify statement.json
selo receipt scitt-verify statement.cose --json
```

A verifier must treat the result as "signed statement valid", not "logged in
a transparency service". To claim the latter, the statement must carry a
Receipt in unprotected header label `394`, verified against the TS's VDS.

## Known limits

- No SCITT Transparency Service, VDS, or inclusion proof.
- No IANA registration for the two Selo extension labels; they are profile-local.
- No CBOR generic decoder: the implementation uses a definite-length codec
  covering only the types this profile emits. It rejects indefinite-length
  input and unknown structural layouts rather than guessing.
- The `kid` is raw key material, not a certificate chain. Relying parties must
  pin the trusted public key out of band, exactly as with `selo verify --pubkey`.
