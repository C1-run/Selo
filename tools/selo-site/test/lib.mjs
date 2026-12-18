// Shared helpers for the Selo site Playwright smoke tests.
//
// Requirements:
//   - Playwright installed (set PLAYWRIGHT_PATH to the package directory if it
//     is not resolvable from this repo, e.g. a global install).
//   - A running `selo-site` server (see tools/selo-site/src/main.zig):
//       selo-site --port 8931 --mount /internal=.internal-docs/audit-site
//   - BASE_URL env var (default http://127.0.0.1:8931).
//   - CHROME_PATH optional; falls back to the local Chrome app or bundled Chromium.

import { createRequire } from "node:module";
import { existsSync } from "node:fs";

const require = createRequire(import.meta.url);

export const BASE_URL = (process.env.BASE_URL || "http://127.0.0.1:8931").replace(/\/+$/, "");

export function loadPlaywright() {
  const candidates = [process.env.PLAYWRIGHT_PATH, "playwright"].filter(Boolean);
  for (const c of candidates) {
    try {
      return require(c);
    } catch {
      /* try next */
    }
  }
  console.error(
    "playwright not found — install it (npm i -D playwright) or set PLAYWRIGHT_PATH to the package directory",
  );
  process.exit(2);
}

export function chromePath() {
  if (process.env.CHROME_PATH) return process.env.CHROME_PATH;
  const mac = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome";
  return existsSync(mac) ? mac : undefined;
}

export function makeChecker() {
  const state = { pass: 0, fail: 0, failures: [] };
  return {
    section(name) {
      console.log("\n# " + name);
    },
    check(name, cond, detail) {
      if (cond) {
        state.pass++;
        console.log("  ok   " + name);
      } else {
        state.fail++;
        state.failures.push(name + (detail ? " — " + detail : ""));
        console.log("  FAIL " + name + (detail ? " — " + detail : ""));
      }
    },
    async step(name, fn) {
      try {
        await fn();
      } catch (err) {
        state.fail++;
        const msg = err && err.message ? err.message.split("\n")[0] : String(err);
        state.failures.push(name + " — " + msg);
        console.log("  FAIL " + name + " — " + msg);
      }
    },
    summary() {
      console.log("\n" + state.pass + " passed, " + state.fail + " failed");
      if (state.fail) {
        console.log("Failures:");
        for (const f of state.failures) console.log("  - " + f);
      }
      return state.fail === 0;
    },
  };
}

export async function launch(browserType) {
  const executablePath = chromePath();
  return browserType.launch({ headless: true, ...(executablePath ? { executablePath } : {}) });
}

/**
 * Open a page that records console errors, page errors, and CSP violations.
 * Options:
 *   viewport   — { width, height }
 *   routes     — async (context) => {} to add route handlers before navigation
 *   allowConsole — array of RegExp; matching console errors are ignored
 *   permissions — granted to the context (default clipboard read/write)
 */
export async function openPage(browser, opts = {}) {
  const context = await browser.newContext({
    viewport: opts.viewport || { width: 1280, height: 900 },
    permissions: opts.permissions || ["clipboard-read", "clipboard-write"],
  });
  if (opts.routes) await opts.routes(context);
  const page = await context.newPage();
  const errors = [];
  const allow = opts.allowConsole || [];
  const allowed = (text) => allow.some((re) => re.test(text));
  page.on("console", (m) => {
    if (m.type() === "error" && !allowed(m.text())) errors.push("console: " + m.text());
  });
  page.on("pageerror", (e) => errors.push("pageerror: " + e.message));
  await page.addInitScript(() => {
    window.__csp = [];
    const onViolation = (e) => {
      window.__csp.push((e.violatedDirective || "") + " " + (e.blockedURI || ""));
    };
    window.addEventListener("securitypolicyviolation", onViolation);
    document.addEventListener("securitypolicyviolation", onViolation);
  });
  return { context, page, errors };
}

export async function cspViolations(page) {
  return page.evaluate(() => window.__csp || []);
}

/** Fetch helper returning { status, headers, text, bytes }. */
export async function httpGet(path, opts = {}) {
  const res = await fetch(BASE_URL + path, { redirect: "manual", ...opts });
  const bytes = new Uint8Array(await res.arrayBuffer());
  const text = new TextDecoder().decode(bytes);
  return { status: res.status, headers: res.headers, text, bytes };
}

export async function noOverflow(page) {
  return page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1);
}
