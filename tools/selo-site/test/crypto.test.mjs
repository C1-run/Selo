// Cross-check the Zig WebAssembly verifier against deterministic Go-generated
// vectors. This is part of the crypto review pack; it does not replace an
// external audit, but it proves the kernel agrees with Go's crypto/ed25519
// and crypto/sha256 on RFC 8032 and Selo receipt vectors.
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";
import { loadPlaywright, launch, openPage, makeChecker, cspViolations, BASE_URL } from "./lib.mjs";

const here = dirname(fileURLToPath(import.meta.url));
const vectors = JSON.parse(readFileSync(join(here, "crypto-vectors.json"), "utf8"));
const { chromium } = loadPlaywright();
const t = makeChecker();
const browser = await launch(chromium);
const { context, page, errors } = await openPage(browser);

try {
  await page.goto(BASE_URL + "/verify.html", { waitUntil: "networkidle", timeout: 30000 });

  const result = await page.evaluate(async (v) => {
    const ex = await window.SeloVerify.loadWasm();
    const put = (bytes, minLen) => {
      const len = bytes.length || minLen || 1;
      const ptr = ex.selo_alloc(len);
      if (!ptr) throw new Error("wasm alloc failed");
      if (bytes.length) new Uint8Array(ex.memory.buffer, ptr, bytes.length).set(bytes);
      return ptr;
    };
    const hexToBytes = (h) => {
      const out = new Uint8Array(h.length / 2);
      for (let i = 0; i < out.length; i++) out[i] = parseInt(h.slice(i * 2, i * 2 + 2), 16);
      return out;
    };
    const b64ToBytes = (b64) => window.SeloVerify.b64ToBytes(b64);
    const out = { vectors: [], hashes: [], engineErrors: [] };

    for (const tc of v.ed25519) {
      const msg = hexToBytes(tc.message_hex);
      const sig = hexToBytes(tc.signature_hex);
      const pub = hexToBytes(tc.public_hex);
      const mp = put(msg, 1), sp = put(sig, 64), pp = put(pub, 32);
      const ok = ex.selo_verify(mp, msg.length, sp, pp);
      const badSig = new Uint8Array(sig);
      badSig[0] ^= 0x01;
      const bp = put(badSig, 64);
      const bad = ex.selo_verify(mp, msg.length, bp, pp);
      ex.selo_free(mp, msg.length || 1);
      ex.selo_free(sp, 64);
      ex.selo_free(pp, 32);
      ex.selo_free(bp, 64);
      out.vectors.push({ name: tc.name, ok, bad });
    }

    for (const tc of v.sha256) {
      const msg = new TextEncoder().encode(tc.message);
      const mp = put(msg, 1);
      const op = ex.selo_alloc(32);
      ex.selo_sha256(mp, msg.length, op);
      const got = window.SeloVerify.toHex(new Uint8Array(ex.memory.buffer, op, 32));
      ex.selo_free(mp, msg.length || 1);
      ex.selo_free(op, 32);
      out.hashes.push({ message: tc.message, got, want: tc.digest_hex });
    }

    const canonical = JSON.parse(new TextDecoder().decode(b64ToBytes(v.selo_receipt.canonical_json_b64)));
    canonical.signature = v.selo_receipt.signature_b64;
    canonical.public_key = v.selo_receipt.public_key_b64;
    canonical.receipt_hash = v.selo_receipt.receipt_hash;
    out.receipt = await window.SeloVerify.verifyReceiptObject(canonical, "");
    out.engine = await window.SeloVerify.engine();
    return out;
  }, vectors);

  t.section("Zig WASM kernel vs Go-generated vectors");
  t.check("WASM engine is active", result.engine === "zig-wasm", result.engine);
  for (const tc of result.vectors) {
    t.check(`${tc.name}: valid signature accepted`, tc.ok === 1, String(tc.ok));
    t.check(`${tc.name}: flipped signature rejected`, tc.bad === 0, String(tc.bad));
  }
  for (const h of result.hashes) {
    t.check(`SHA-256(${JSON.stringify(h.message)}) matches Go`, h.got === h.want, `${h.got} != ${h.want}`);
  }
  t.check("Selo receipt signature verifies in WASM", result.receipt.sigOk === true, JSON.stringify(result.receipt));
  t.check("Selo receipt hash verifies in WASM", result.receipt.hashMatch === true, JSON.stringify(result.receipt));
  t.check("Selo receipt verdict is preserved", result.receipt.verdict === "SUCCESS_WITH_RECEIPT", result.receipt.verdict);

  const vp = await cspViolations(page);
  t.check("no CSP violations", vp.length === 0, vp.join("; "));
  t.check("no console/page errors", errors.length === 0, errors.join("; "));
} finally {
  await context.close();
  await browser.close();
}

process.exit(t.summary() ? 0 : 1);
