/* Selo in-browser receipt verification core.
 *
 * Mirrors internal/receipt.CanonicalJSON + VerifyReceipt:
 *   1. rebuild the canonical JSON in ForgeReceipt field order, applying Go
 *      omitempty semantics, and excluding the fields CanonicalJSON clears
 *      (signature, public_key, receipt_hash, anchor_*, anchored_at, timestamp,
 *      transparency)
 *   2. JSON-encode with Go's HTML-safe escaping (< > & U+2028 U+2029)
 *   3. Ed25519.verify(public_key, canonical, signature)
 *   4. sha256(canonical) must equal receipt_hash
 *   5. sha256(public_key) must equal the pinned signer fingerprint (if pinned)
 *
 * Primary engine: /verify.wasm — the Zig kernel in tools/selo-site/src/verify.zig
 * (strict/cofactorless Ed25519, matching Go's crypto/ed25519.Verify; SHA-256).
 * Fallback engine: Web Crypto, used when the WASM module cannot be loaded.
 *
 * No network access happens here beyond fetching the local wasm module; callers
 * pass the parsed receipt object.
 */
(function () {
  "use strict";

  var PINNED_FP = "19544fa90c82344c9e2b53346d54f58bb928970581831ea4cbdf04f2f55ff145";
  /* Demo keys for the two public sample fixtures (each fixture was produced by a
   * real `selo run` with a throwaway playground key; these are NOT the release
   * signing key). FAILED_SAFETY fixture: examples/playground/run.sh.
   * SUCCESS_WITH_RECEIPT fixture: benign script agent, same pipeline. */
  var PASS_PINNED_FP = "10ff42fcd32ef946c164d7e5278b06267ca3c230fbaee6be110608dc9d9eb47c";
  var PASS_PINNED_PUB = "wul3CcNLTixJJ5MXHXxzGrJr+1KISqp0U/6JIo7iWqs=";
  var WASM_URL = "/verify.wasm";

  /* Field order + omitempty semantics of receipt.ForgeReceipt, minus the
   * fields CanonicalJSON clears. 0 = always present, 1 = omitempty,
   * 2 = omitempty pointer (keep explicit false). */
  var CANON_FIELDS = [
    ["receipt_id", 0], ["task_id", 0], ["verdict", 0], ["started_at", 0], ["finished_at", 0],
    ["duration_sec", 0], ["rounds_used", 0], ["exit_code", 0], ["timed_out", 0],
    ["files_changed", 0], ["patch_lines", 0], ["has_diff", 0],
    ["test_output", 1], ["diff_summary", 1], ["safety_hits", 1], ["error", 1],
    ["runner_mode", 1], ["runner_command", 1], ["runner_exit_code", 1],
    ["runner_binary_kind", 1], ["runner_binary_path", 1], ["runner_binary_version", 1],
    ["runner_binary_verified", 0],
    ["c1_runtime_requested", 1], ["c1_runtime_used", 1], ["c1_runtime_is_mock", 0],
    ["opencode_model", 1], ["opencode_agent", 1], ["worktree_path", 1], ["base_commit", 1],
    ["diff_hash", 1], ["policy_hash", 1], ["selo_version", 1], ["checks_version", 1],
    ["commands_passed", 1], ["commands_ok", 2], ["command_exit_codes", 1],
    ["scans_passed", 0], ["c1_loop_receipt_path", 1], ["forge_receipt_path", 1],
    ["pinocchio_verified", 0], ["pinocchio_result_path", 1],
    ["initial_verdict", 1], ["final_verdict", 1], ["verdict_overridden", 0], ["override_reason", 1],
    ["pinocchio_false_claims", 1], ["pinocchio_inconsistencies", 1],
    ["test_integrity_passed", 0], ["test_integrity_result_path", 1],
    ["tests_removed", 1], ["tests_modified", 1], ["test_commands_changed", 1],
    ["test_inventory_before_count", 0], ["test_inventory_after_count", 0],
    ["opencode_run_info_path", 1], ["opencode_timed_out", 0],
    ["notification_mode", 1], ["notification_success", 0], ["notification_error", 1],
    ["gatechain_action", 1], ["gatechain_stop_required", 0], ["gatechain_review_required", 0],
    ["gatechain_final_status", 1], ["gatechain_action_reason", 1],
    ["key_mode", 1], ["key_source", 1],
    ["supply_components", 1], ["supply_hits", 1], ["supply_checked_at", 2]
  ];

  function canonicalize(r) {
    var c = {};
    CANON_FIELDS.forEach(function (f) {
      var k = f[0], mode = f[1];
      if (!Object.prototype.hasOwnProperty.call(r, k)) return;
      var v = r[k];
      if (mode === 2) {
        if (v === null || v === undefined) return;
      } else if (mode === 1) {
        if (v === null || v === undefined || v === "" || v === 0 || v === false) return;
        if (Array.isArray(v) && v.length === 0) return;
      }
      c[k] = v;
    });
    return JSON.stringify(c)
      .replace(/</g, "\\u003c")
      .replace(/>/g, "\\u003e")
      .replace(/&/g, "\\u0026")
      .replace(/\u2028/g, "\\u2028")
      .replace(/\u2029/g, "\\u2029");
  }

  function b64ToBytes(b64) {
    var bin = atob(String(b64).trim());
    var out = new Uint8Array(bin.length);
    for (var i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }

  function toHex(buf) {
    return Array.prototype.map.call(new Uint8Array(buf), function (b) {
      return b.toString(16).padStart(2, "0");
    }).join("");
  }

  function shortFp(fp) { return fp.slice(0, 8) + "…" + fp.slice(-6); }

  function isHexFingerprint(s) { return /^[0-9a-fA-F]{64}$/.test(s); }

  /* ---------- Zig WASM kernel loader ---------- */
  var wasmPromise = null;

  function loadWasm() {
    if (wasmPromise) return wasmPromise;
    wasmPromise = Promise.resolve().then(function () {
      if (typeof WebAssembly === "undefined" || typeof fetch !== "function") {
        throw new Error("WebAssembly unavailable");
      }
      return fetch(WASM_URL, { cache: "force-cache" }).then(function (res) {
        if (!res.ok) throw new Error("verify.wasm fetch failed (HTTP " + res.status + ")");
        return res.arrayBuffer();
      }).then(function (bytes) {
        return WebAssembly.instantiate(bytes, {});
      }).then(function (mod) {
        var ex = mod.instance.exports;
        if (!ex || typeof ex.selo_verify !== "function" || typeof ex.selo_sha256 !== "function" || !ex.memory) {
          throw new Error("verify.wasm has unexpected exports");
        }
        return ex;
      });
    });
    wasmPromise.catch(function () { wasmPromise = null; });
    return wasmPromise;
  }

  /* Copy bytes into wasm memory; the caller frees the returned pointer. */
  function wasmPut(ex, bytes, minLen) {
    var n = bytes.length || minLen || 1;
    var ptr = ex.selo_alloc(n);
    if (!ptr) throw new Error("verify.wasm allocation failed");
    if (bytes.length) new Uint8Array(ex.memory.buffer, ptr, bytes.length).set(bytes);
    return ptr;
  }

  function wasmSha256(ex, bytes) {
    var outPtr = ex.selo_alloc(32);
    if (!outPtr) throw new Error("verify.wasm allocation failed");
    var ptr = 0;
    try {
      ptr = wasmPut(ex, bytes, 1);
      ex.selo_sha256(ptr, bytes.length, outPtr);
      return new Uint8Array(ex.memory.buffer, outPtr, 32).slice();
    } finally {
      if (ptr) ex.selo_free(ptr, bytes.length || 1);
      ex.selo_free(outPtr, 32);
    }
  }

  function wasmEd25519Verify(ex, canon, sig, pub) {
    var cPtr = wasmPut(ex, canon, 1);
    var sPtr = 0, pPtr = 0;
    try {
      sPtr = wasmPut(ex, sig, 64);
      pPtr = wasmPut(ex, pub, 32);
      return ex.selo_verify(cPtr, canon.length, sPtr, pPtr) === 1;
    } finally {
      ex.selo_free(cPtr, canon.length || 1);
      if (sPtr) ex.selo_free(sPtr, 64);
      if (pPtr) ex.selo_free(pPtr, 32);
    }
  }

  /* ---------- shared input validation ---------- */
  function parseInputs(r, pinned) {
    if (!r || typeof r !== "object") throw new Error("Receipt is not a JSON object");
    if (!r.signature || !r.public_key) throw new Error("Receipt has no signature or public key");

    var canonBytes = new TextEncoder().encode(canonicalize(r));
    var sig, pub;
    try {
      sig = b64ToBytes(r.signature);
      pub = b64ToBytes(r.public_key);
    } catch (e) {
      throw new Error("Signature or public key is not valid base64");
    }
    if (pub.length !== 32) throw new Error("Public key must be 32 bytes (got " + pub.length + ")");
    if (sig.length !== 64) throw new Error("Signature must be 64 bytes (got " + sig.length + ")");

    var pin = (pinned || "").trim();
    var pinGiven = !!pin;
    var pinIsHex = pinGiven && isHexFingerprint(pin);
    var expPub = null;
    if (pinGiven && !pinIsHex) {
      try { expPub = b64ToBytes(pin); } catch (e) {
        throw new Error("Pinned key must be a 64-char hex fingerprint or a base64 Ed25519 public key");
      }
      if (expPub.length !== 32) throw new Error("Pinned key must be a 64-char hex fingerprint or a base64 Ed25519 public key");
    }
    return {
      canonBytes: canonBytes, sig: sig, pub: pub,
      pinGiven: pinGiven, pinIsHex: pinIsHex, pin: pin, expPub: expPub
    };
  }

  function buildResult(r, inputs, sigOk, hashHex, fp, expected, engine) {
    var pinMatch = inputs.pinGiven ? (fp === expected) : null;
    return {
      engine: engine,
      sigOk: sigOk,
      hashMatch: hashHex === r.receipt_hash,
      hashHex: hashHex,
      fp: fp,
      expectedFp: expected,
      pinGiven: inputs.pinGiven,
      pinMatch: pinMatch,
      provenance: !inputs.pinGiven ? "UNPINNED" : (pinMatch ? "PINNED" : "MISMATCH"),
      verdict: r.verdict || "UNKNOWN",
      receiptId: r.receipt_id || "",
      taskId: r.task_id || "",
      diffHash: r.diff_hash || "",
      policyHash: r.policy_hash || "",
      safetyHits: Array.isArray(r.safety_hits) ? r.safety_hits : [],
      startedAt: r.started_at || "",
      seloVersion: r.selo_version || "",
      keyMode: r.key_mode || "",
      keySource: r.key_source || ""
    };
  }

  /* ---------- engine 1: Zig WASM kernel ---------- */
  function verifyWithWasm(ex, r, pinned) {
    return Promise.resolve().then(function () {
      var inp = parseInputs(r, pinned);
      var expected = !inp.pinGiven ? null : (inp.pinIsHex ? inp.pin.toLowerCase() : toHex(wasmSha256(ex, inp.expPub)));
      var sigOk = wasmEd25519Verify(ex, inp.canonBytes, inp.sig, inp.pub);
      var hashHex = toHex(wasmSha256(ex, inp.canonBytes));
      var fp = toHex(wasmSha256(ex, inp.pub));
      return buildResult(r, inp, sigOk, hashHex, fp, expected, "zig-wasm");
    });
  }

  /* ---------- engine 2: Web Crypto fallback ---------- */
  function verifyWithWebCrypto(r, pinned) {
    return Promise.resolve().then(function () {
      var subtle = window.crypto && window.crypto.subtle;
      if (!subtle) throw new Error("Verification engine unavailable: verify.wasm could not be loaded and Web Crypto is unavailable here (open the page over HTTPS or localhost)");
      var inp = parseInputs(r, pinned);
      var expectedFp;
      if (!inp.pinGiven) expectedFp = Promise.resolve(null);
      else if (inp.pinIsHex) expectedFp = Promise.resolve(inp.pin.toLowerCase());
      else expectedFp = subtle.digest("SHA-256", inp.expPub).then(toHex);

      return Promise.all([
        subtle.importKey("raw", inp.pub, { name: "Ed25519" }, false, ["verify"]).then(function (key) {
          return subtle.verify({ name: "Ed25519" }, key, inp.sig, inp.canonBytes);
        }),
        subtle.digest("SHA-256", inp.canonBytes),
        subtle.digest("SHA-256", inp.pub),
        expectedFp
      ]).then(function (res) {
        return buildResult(r, inp, res[0], toHex(res[1]), toHex(res[2]), res[3], "webcrypto");
      });
    });
  }

  /* Verify a parsed receipt object. `pinned` may be a 64-char hex fingerprint,
   * a base64 Ed25519 public key, or empty/null for no pin.
   * Resolves to a plain result object; rejects on invalid input. */
  function verifyReceiptObject(r, pinned) {
    return loadWasm().then(function (ex) {
      return verifyWithWasm(ex, r, pinned);
    }, function () {
      return verifyWithWebCrypto(r, pinned);
    });
  }

  /* Resolves to "zig-wasm" or "webcrypto" once the preferred engine is known. */
  function engine() {
    return loadWasm().then(function () { return "zig-wasm"; }, function () { return "webcrypto"; });
  }

  window.SeloVerify = {
    PINNED_FP: PINNED_FP,
    PASS_PINNED_FP: PASS_PINNED_FP,
    PASS_PINNED_PUB: PASS_PINNED_PUB,
    WASM_URL: WASM_URL,
    canonicalize: canonicalize,
    b64ToBytes: b64ToBytes,
    toHex: toHex,
    shortFp: shortFp,
    isHexFingerprint: isHexFingerprint,
    loadWasm: loadWasm,
    engine: engine,
    verifyReceiptObject: verifyReceiptObject
  };
})();
