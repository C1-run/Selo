// Public site smoke tests (landing/): pages render clean under CSP, the Zig→WASM
// verifier validates both signed fixtures, tampering/unpinned/mismatch are
// reported correctly, the policy generator round-trips through the URL and
// exports a valid ZIP, and mobile/keyboard interactions work.
//
// Run:  BASE_URL=http://127.0.0.1:8931 PLAYWRIGHT_PATH=… node tools/selo-site/test/public.test.mjs

import { existsSync, mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { execFileSync } from "node:child_process";
import net from "node:net";
import {
  loadPlaywright, launch, openPage, cspViolations, httpGet, noOverflow, makeChecker, BASE_URL,
} from "./lib.mjs";
import { renderStatusMd } from "../gen-status.mjs";

const { chromium } = loadPlaywright();
const t = makeChecker();
const browser = await launch(chromium);

/* ------------------------------------------------------------------ */
t.section("static assets, headers, 404");

await t.step("security headers + wasm + hidden files", async () => {
  const home = await httpGet("/");
  t.check("GET / → 200", home.status === 200, "status " + home.status);
  const csp = home.headers.get("content-security-policy") || "";
  t.check("CSP present with default-src 'self'", /default-src 'self'/.test(csp) && /frame-ancestors 'none'/.test(csp), csp);
  t.check("x-content-type-options nosniff", home.headers.get("x-content-type-options") === "nosniff");
  t.check("x-frame-options DENY", home.headers.get("x-frame-options") === "DENY");
  t.check("referrer-policy present", !!home.headers.get("referrer-policy"));
  t.check("permissions-policy present", !!home.headers.get("permissions-policy"));

  const wasm = await httpGet("/verify.wasm");
  t.check("GET /verify.wasm → 200", wasm.status === 200, "status " + wasm.status);
  t.check("wasm content-type application/wasm", (wasm.headers.get("content-type") || "").startsWith("application/wasm"), wasm.headers.get("content-type") || "");
  t.check("wasm magic \\0asm", wasm.bytes[0] === 0x00 && wasm.bytes[1] === 0x61 && wasm.bytes[2] === 0x73 && wasm.bytes[3] === 0x6d);

  const headers = await httpGet("/_headers");
  t.check("GET /_headers → 404", headers.status === 404, "status " + headers.status);
  const wrangler = await httpGet("/wrangler.toml");
  t.check("GET /wrangler.toml → 404", wrangler.status === 404, "status " + wrangler.status);

  const missing = await httpGet("/definitely-not-a-page");
  t.check("unknown path → 404", missing.status === 404, "status " + missing.status);
  t.check("404 body is the design-system page", /This page is not in the receipt\./.test(missing.text));

  const pass = await httpGet("/playground-receipt-pass.json");
  const passJson = JSON.parse(pass.text);
  t.check("PASS fixture served", pass.status === 200 && passJson.verdict === "SUCCESS_WITH_RECEIPT", passJson.verdict);

  const icon = await httpGet("/favicon.svg");
  t.check("GET /favicon.svg → 200 image/svg+xml", icon.status === 200 && (icon.headers.get("content-type") || "").startsWith("image/svg+xml"), icon.headers.get("content-type") || "");
  const touch = await httpGet("/apple-touch-icon.png");
  t.check("GET /apple-touch-icon.png → 200 image/png", touch.status === 200 && touch.headers.get("content-type") === "image/png", touch.headers.get("content-type") || "");

  const og = await httpGet("/social-preview.png");
  t.check("OG image 200 image/png", og.status === 200 && og.headers.get("content-type") === "image/png", og.headers.get("content-type") || "");
  t.check("OG image is 1280×640 PNG", og.bytes[0] === 0x89 && og.bytes[1] === 0x50 && og.bytes[16] === 0x00 && og.bytes[17] === 0x00 && og.bytes[18] === 0x05 && og.bytes[19] === 0x00 && og.bytes[20] === 0x00 && og.bytes[21] === 0x00 && og.bytes[22] === 0x02 && og.bytes[23] === 0x80, [...og.bytes.slice(16, 24)].join(","));
});

/* ------------------------------------------------------------------ */
t.section("connection handling");

await t.step("keep-alive connections do not starve the server", async () => {
  // Regression: responses used to stay on keep-alive, pinning one worker task
  // per idle socket. A browser's parallel connections (Chromium opens ~6 per
  // page) exhausted the workers on a 4-vCPU runner, so page loads hung until
  // Playwright timed out. Every response must close its connection.
  const port = Number(new URL(BASE_URL).port || "80");
  const sockets = [];
  const replies = await Promise.all(
    Array.from({ length: 16 }, () =>
      new Promise((resolve) => {
        const s = net.connect(port, "127.0.0.1", () => {
          s.write("GET / HTTP/1.1\r\nHost: 127.0.0.1:" + port + "\r\nConnection: keep-alive\r\n\r\n");
        });
        let buf = "";
        let settled = false;
        const finish = (closed) => {
          if (settled) return;
          settled = true;
          resolve({ ok: buf.includes("</html>"), closed });
        };
        s.on("data", (d) => { buf += d.toString(); });
        s.on("close", () => finish(true));
        s.on("error", () => finish(true));
        setTimeout(() => { s.destroy(); finish(false); }, 4000);
        sockets.push(s);
      }),
    ),
  );
  t.check("16 parallel requests all answered", replies.every((r) => r.ok), replies.filter((r) => !r.ok).length + " unanswered");
  t.check("server closes each connection after the response", replies.every((r) => r.closed), replies.filter((r) => !r.closed).length + " still open");
  const fresh = await httpGet("/verify.html", { signal: AbortSignal.timeout(3000) });
  t.check("fresh request served afterwards", fresh.status === 200, "status " + fresh.status);
  for (const s of sockets) s.destroy();
});

/* ------------------------------------------------------------------ */
t.section("consistency — icons, theme-color, unified nav + footer");

await t.step("head icons and meta on every page", async () => {
  const pages = ["/", "/verify.html", "/policy.html", "/solutions.html", "/transparency.html", "/vault.html", "/directory.html"];
  for (const path of pages) {
    const { context, page } = await openPage(browser);
    await page.goto(BASE_URL + path, { waitUntil: "networkidle" });
    const iconHref = await page.locator('link[rel="icon"]').first().getAttribute("href").catch(() => "");
    const touchHref = await page.locator('link[rel="apple-touch-icon"]').first().getAttribute("href").catch(() => "");
    const theme = await page.locator('meta[name="theme-color"]').first().getAttribute("content").catch(() => "");
    t.check(path + " links /favicon.svg", iconHref === "/favicon.svg", iconHref || "(none)");
    t.check(path + " links /apple-touch-icon.png", touchHref === "/apple-touch-icon.png", touchHref || "(none)");
    t.check(path + " sets theme-color", theme === "#0a0f13", theme || "(none)");
    await context.close();
  }
});

await t.step("subpages share one nav with aria-current and one footer link set", async () => {
  const navOrder = ["/", "/verify.html", "/policy.html", "/solutions.html", "/#quickstart"];
  const expectedFooter = ["/", "/verify.html", "/policy.html", "/solutions.html", "/transparency.html", "/vault.html", "/directory.html"];
  const pages = ["/verify.html", "/policy.html", "/solutions.html", "/transparency.html", "/vault.html", "/directory.html", "/no-such-page"];
  for (const path of pages) {
    const { context, page } = await openPage(browser, { allowConsole: [/Failed to load resource/] });
    await page.goto(BASE_URL + path, { waitUntil: "networkidle" });
    const nav = await page.evaluate(() => {
      const links = Array.from(document.querySelectorAll("nav.nav-links a"));
      return links.map((a) => ({ href: a.getAttribute("href"), current: a.getAttribute("aria-current"), text: a.textContent.trim() }));
    });
    t.check(path + " nav links unified", JSON.stringify(nav.map((n) => n.href)) === JSON.stringify(navOrder), nav.map((n) => n.href).join(","));
    const cur = nav.filter((n) => n.current === "page").map((n) => n.href);
    const inNav = ["/verify.html", "/policy.html", "/solutions.html"];
    const want = inNav.includes(path) ? [path] : [];
    t.check(path + " aria-current matches the page", JSON.stringify(cur) === JSON.stringify(want), JSON.stringify(cur));
    const footer = await page.evaluate(() => Array.from(document.querySelectorAll("footer.site-footer .links a")).map((a) => a.getAttribute("href")));
    t.check(path + " footer has the full link set", expectedFooter.every((h) => footer.includes(h)) && footer.some((h) => /privacy/.test(h)), footer.join(","));
    await context.close();
  }
});

/* ------------------------------------------------------------------ */
t.section("transparency — status.json, STATUS.md, /transparency.html");

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "../../..");
const status = JSON.parse(readFileSync(join(repoRoot, "landing/status.json"), "utf8"));
const landingIndex = readFileSync(join(repoRoot, "landing/index.html"), "utf8");

await t.step("status.json matches the release and every claim has real evidence", async () => {
  const m = landingIndex.match(/"softwareVersion":"([^"]+)"/);
  t.check("version matches landing softwareVersion", m !== null && status.version === m[1], `status=${status.version} landing=${m && m[1]}`);
  const missingShipped = status.shipped
    .flatMap((it) => (it.evidence.length ? it.evidence : ["(no evidence) " + it.id]))
    .filter((p) => !existsSync(join(repoRoot, p)));
  t.check("every shipped item has evidence and every path exists", status.shipped.length >= 6 && missingShipped.length === 0, missingShipped.join(","));
  const badPrio = status.not_built.filter((it) => !["P0", "P1", "P2", "P3"].includes(it.priority)).map((it) => it.id);
  t.check("every not-built item carries P0-P3", status.not_built.length >= 5 && badPrio.length === 0, badPrio.join(","));
  t.check("the remaining P0 gap is signer isolation", status.not_built.filter((it) => it.priority === "P0").length === 1 && status.not_built.some((it) => it.priority === "P0" && it.id === "signer-isolation-default"), "");
  const secPaths = [...status.security.holds, ...status.security.conditional].flatMap((c) => c.evidence);
  const missingSec = secPaths.filter((p) => !existsSync(join(repoRoot, p)));
  t.check("security claims point at existing files", secPaths.length >= 4 && missingSec.length === 0, missingSec.join(","));
  t.check("security gaps are listed", status.security.gaps.length >= 3, `${status.security.gaps.length} gaps`);
  const cond = status.security.conditional.map((c) => c.claim).join(" ");
  t.check("non-repudiation is stated as conditional", /command backend/i.test(cond) && /--require-keysource=command/.test(cond) && /not enforceable/i.test(cond), cond);
  const ids = status.demand.metrics.map((mm) => mm.id);
  t.check("demand tracks outreach, calls, installs, pilots", ["outreach_sent", "calls", "real_repo_installs", "paid_pilots"].every((id) => ids.includes(id)), ids.join(","));
});

await t.step("STATUS.md is generated from status.json", async () => {
  const md = readFileSync(join(repoRoot, "STATUS.md"), "utf8");
  t.check("STATUS.md equals renderStatusMd(status.json)", md === renderStatusMd(status), `STATUS.md ${md.length} chars`);
  t.check("STATUS.md names the version and the sandbox gap", md.includes(`v${status.version}`) && /No OS sandbox/i.test(md), "");
});

await t.step("/transparency.html renders the board from status.json", async () => {
  const { context, page, errors } = await openPage(browser);
  await page.goto(BASE_URL + "/transparency.html", { waitUntil: "networkidle" });
  await page.waitForSelector("#shipped-grid .uc-card");
  const r = await page.evaluate(() => ({
    h1: document.querySelector("h1") ? document.querySelector("h1").textContent.trim() : "",
    shipped: document.querySelectorAll("#shipped-grid .uc-card").length,
    notbuilt: document.querySelectorAll("#notbuilt-grid .uc-card").length,
    holds: document.querySelectorAll("#security-grid .status-list.ok li").length,
    gaps: document.querySelectorAll("#security-grid .status-list.bad li").length,
    p0: Array.from(document.querySelectorAll("#notbuilt-grid .badge")).filter((b) => b.textContent.trim() === "P0").length,
    stats: Array.from(document.querySelectorAll("#demand-grid .stat b")).map((b) => b.textContent.trim()),
    steps: document.querySelectorAll("#urgency-grid .uc-card").length,
    meta: document.getElementById("status-meta").textContent,
    body: document.body.innerText,
  }));
  t.check("h1 present", r.h1.length > 10, r.h1);
  t.check("shipped cards match status.json", r.shipped === status.shipped.length, `${r.shipped}/${status.shipped.length}`);
  t.check("not-built cards match status.json", r.notbuilt === status.not_built.length, `${r.notbuilt}/${status.not_built.length}`);
  t.check("holds and gaps lists render", r.holds === status.security.holds.length && r.gaps === status.security.gaps.length, `${r.holds}/${status.security.holds.length} holds, ${r.gaps}/${status.security.gaps.length} gaps`);
  t.check("P0 badges visible", r.p0 === status.not_built.filter((it) => it.priority === "P0").length, String(r.p0));
  t.check("demand metrics render as numbers", r.stats.length === status.demand.metrics.length && r.stats.every((v) => /^\d+$/.test(v)), r.stats.join(","));
  t.check("urgency steps render", r.steps === status.urgency.steps.length, `${r.steps}/${status.urgency.steps.length}`);
  t.check("meta shows version and date", r.meta.includes(status.version) && r.meta.includes(status.updated), r.meta);
  t.check("page states the conditional and the sandbox gap", /not enforceable/i.test(r.body) && /attributable/i.test(r.body) && /No OS sandbox/i.test(r.body), "");
  t.check("no console errors", errors.length === 0, errors.join(" | "));
  await context.close();
});

await t.step("/transparency.html stays inside 390px and 320px viewports", async () => {
  for (const width of [390, 320]) {
    const { context, page } = await openPage(browser, { viewport: { width, height: 800 } });
    await page.goto(BASE_URL + "/transparency.html", { waitUntil: "networkidle" });
    await page.waitForSelector("#shipped-grid .uc-card");
    t.check(`no horizontal overflow at ${width}px`, await noOverflow(page));
    await context.close();
  }
});

/* ------------------------------------------------------------------ */
t.section("landing page — hero verification (Zig→WASM)");

await t.step("failed fixture + PASS tab", async () => {
  const { context, page, errors } = await openPage(browser);
  await page.goto(BASE_URL + "/", { waitUntil: "networkidle" });
  const engine = await page.evaluate(() => window.SeloVerify.engine());
  t.check("verifier engine is zig-wasm", engine === "zig-wasm", String(engine));

  await page.click("#verify-browser-btn");
  await page.waitForFunction(() => {
    const el = document.getElementById("verify-main");
    const out = document.getElementById("verify-output");
    return el && out && !out.hidden && /Result:/.test(el.textContent);
  }, null, { timeout: 15000 });
  const mainFailed = await page.locator("#verify-main").innerText();
  const subFailed = await page.locator("#verify-sub").innerText();
  const clsFailed = await page.locator("#verify-output").getAttribute("class");
  t.check("FAILED_SAFETY receipt verifies as PINNED", /Result: VALID/.test(mainFailed) && /Signer PINNED/.test(mainFailed) && /Verdict: FAILED_SAFETY/.test(mainFailed), mainFailed);
  t.check("verified by the Zig→WASM kernel", /Zig→WASM kernel/.test(subFailed), subFailed);
  t.check("output state is ok", /\bok\b/.test(clsFailed || ""), clsFailed || "");
  t.check("download link points at the failed fixture", ((await page.locator("#verify-download").getAttribute("href")) || "").endsWith("/playground-receipt.json"));

  await page.click("#tab-passed");
  t.check("PASS tab selected", (await page.locator("#tab-passed").getAttribute("aria-selected")) === "true");
  t.check("PASS panel visible, FAILED panel hidden", await page.locator("#panel-passed").isVisible() && !(await page.locator("#panel-failed").isVisible()));
  t.check("download link switches to PASS fixture", ((await page.locator("#verify-download").getAttribute("href")) || "").endsWith("/playground-receipt-pass.json"));
  t.check("previous result hidden on tab switch", !(await page.locator("#verify-output").isVisible()));

  await page.click("#verify-browser-btn");
  await page.waitForFunction(() => {
    const el = document.getElementById("verify-main");
    const out = document.getElementById("verify-output");
    return el && out && !out.hidden && /SUCCESS_WITH_RECEIPT/.test(el.textContent);
  }, null, { timeout: 15000 });
  const mainPass = await page.locator("#verify-main").innerText();
  t.check("PASS receipt verifies as PINNED", /Result: VALID/.test(mainPass) && /Signer PINNED \(10ff42fc/.test(mainPass) && /Verdict: SUCCESS_WITH_RECEIPT/.test(mainPass), mainPass);
  t.check("PASS signer fingerprint shown", /10ff42fc/.test(mainPass), mainPass);

  // Keyboard: ArrowLeft on the PASS tab returns to FAILED
  await page.focus("#tab-passed");
  await page.keyboard.press("ArrowLeft");
  t.check("ArrowLeft selects FAILED tab", (await page.locator("#tab-failed").getAttribute("aria-selected")) === "true");
  t.check("focus follows selection", await page.evaluate(() => document.activeElement && document.activeElement.id === "tab-failed"));

  // Lead form marks invalid input and clears the mark once the email is valid
  await page.fill("#hero-email", "not-an-email");
  await page.locator('#hero-email').press("Enter");
  t.check("invalid email sets aria-invalid", (await page.locator("#hero-email").getAttribute("aria-invalid")) === "true");
  await page.fill("#hero-email", "reviewer@example.com");
  t.check("valid email clears aria-invalid", (await page.locator("#hero-email").getAttribute("aria-invalid")) === null);

  t.check("no console/page errors on landing", errors.length === 0, errors.join(" | "));
  t.check("no CSP violations on landing", (await cspViolations(page)).length === 0, (await cspViolations(page)).join(" | "));
  await context.close();
});

/* ------------------------------------------------------------------ */
t.section("landing page — mobile nav (390px)");

await t.step("toggle, escape, no overflow", async () => {
  const { context, page, errors } = await openPage(browser, { viewport: { width: 390, height: 844 } });
  await page.goto(BASE_URL + "/", { waitUntil: "networkidle" });
  const toggle = page.locator(".nav-toggle");
  t.check("nav toggle visible at 390px", await toggle.isVisible());
  t.check("nav links hidden by default", !(await page.locator("#primary-nav").isVisible()));
  // Brand must never be clipped or overlapped by the toggle at 390px.
  const brandBox = await page.evaluate(() => {
    const brand = document.querySelector(".brand");
    const togg = document.querySelector(".nav-toggle");
    const b = brand.getBoundingClientRect();
    const g = togg.getBoundingClientRect();
    return { clipped: brand.scrollWidth > brand.clientWidth + 1, overlap: b.right > g.left + 0.5, brandRight: b.right, toggleLeft: g.left };
  });
  t.check("brand is not clipped at 390px", !brandBox.clipped, JSON.stringify(brandBox));
  t.check("toggle does not overlap the brand", !brandBox.overlap, JSON.stringify(brandBox));
  t.check("only the primary CTA stays in the mobile header", (await page.locator(".nav-actions .btn:visible").count()) === 1);
  t.check("toggle meets a 40px tap target", (await toggle.boundingBox()).width >= 40 && (await toggle.boundingBox()).height >= 40);

  await toggle.click();
  t.check("toggle opens nav", await page.locator(".site-header.nav-open").count() === 1 && (await toggle.getAttribute("aria-expanded")) === "true");
  t.check("nav links visible when open", await page.locator("#primary-nav").isVisible());
  await page.waitForTimeout(220);
  const barsBg = await page.evaluate(() => getComputedStyle(document.querySelector(".nav-toggle-bars")).backgroundColor);
  t.check("toggle bars turn into an X when open", /rgba\(0, 0, 0, 0\)|transparent/.test(barsBg), barsBg);
  await page.mouse.click(200, 700);
  t.check("outside click closes nav", await page.locator(".site-header.nav-open").count() === 0 && (await toggle.getAttribute("aria-expanded")) === "false");
  await toggle.click();
  await page.keyboard.press("Escape");
  t.check("Escape closes nav", await page.locator(".site-header.nav-open").count() === 0 && (await toggle.getAttribute("aria-expanded")) === "false");
  t.check("no horizontal overflow at 390px", await noOverflow(page));

  // Sticky header gains elevation once scrolled
  await page.evaluate(() => window.scrollTo(0, 400));
  await page.waitForTimeout(350);
  t.check("header marks itself scrolled", (await page.locator(".site-header.is-scrolled").count()) === 1);
  t.check("no console/page errors at 390px", errors.length === 0, errors.join(" | "));
  await context.close();

  // 320px is the narrowest supported phone width
  const narrow = await openPage(browser, { viewport: { width: 320, height: 720 } });
  await narrow.page.goto(BASE_URL + "/", { waitUntil: "networkidle" });
  t.check("no horizontal overflow at 320px", await noOverflow(narrow.page));
  const narrowBrand = await narrow.page.evaluate(() => {
    const brand = document.querySelector(".brand");
    const togg = document.querySelector(".nav-toggle");
    return { clipped: brand.scrollWidth > brand.clientWidth + 1, overlap: brand.getBoundingClientRect().right > togg.getBoundingClientRect().left + 0.5 };
  });
  t.check("brand intact at 320px", !narrowBrand.clipped && !narrowBrand.overlap, JSON.stringify(narrowBrand));
  await narrow.context.close();
});

/* ------------------------------------------------------------------ */
t.section("verify page — samples, tamper, pins, copy, drop, fallback");

await t.step("samples", async () => {
  const { context, page, errors } = await openPage(browser);
  await page.goto(BASE_URL + "/verify.html", { waitUntil: "networkidle" });
  t.check("verify page loaded", (await page.title()).length > 0);

  // FAILED fixture sample
  await page.click("#load-fixture");
  await page.waitForFunction(() => /VALID/.test((document.getElementById("result-summary") || {}).textContent || ""), null, { timeout: 15000 });
  const badges1 = await page.locator("#result-badges").innerText();
  const summary1 = await page.locator("#result-summary").innerText();
  t.check("fixture sample → VALID pinned", /VALID —/.test(summary1) && /pinned key \(19544fa9/.test(summary1), summary1);
  t.check("badges show signature/verdict/provenance/hash", /SIGNATURE VALID/.test(badges1) && /VERDICT · FAILED_SAFETY/.test(badges1) && /PROVENANCE · PINNED/.test(badges1) && /RECEIPT HASH MATCHES/.test(badges1), badges1);
  const kv1 = await page.locator("#result-kv").innerText();
  t.check("engine row names the Zig WASM kernel", /Zig Ed25519 kernel \(WebAssembly, in-browser\)/.test(kv1), kv1.slice(0, 200));
  t.check("kv copy buttons rendered", (await page.locator("#result-kv .kv-copy").count()) >= 5);
  t.check("pinned fingerprint in sample input", (await page.inputValue("#pin-key")).startsWith("19544fa9"));

  // PASS fixture sample
  await page.click("#load-pass");
  await page.waitForFunction(() => /SUCCESS_WITH_RECEIPT/.test((document.getElementById("result-badges") || {}).textContent || ""), null, { timeout: 15000 });
  const badges2 = await page.locator("#result-badges").innerText();
  const summary2 = await page.locator("#result-summary").innerText();
  const kv2 = await page.locator("#result-kv").innerText();
  t.check("PASS sample → VALID pinned", /VALID —/.test(summary2) && /pinned key \(10ff42fc/.test(summary2), summary2);
  t.check("PASS sample verdict badge", /VERDICT · SUCCESS_WITH_RECEIPT/.test(badges2) && /PROVENANCE · PINNED/.test(badges2), badges2);
  t.check("PASS sample receipt id", /c1f-1797583596120526000/.test(kv2));
  t.check("PASS sample signer fingerprint", /10ff42fcd32ef946c164d7e5278b06267ca3c230fbaee6be110608dc9d9eb47c/.test(kv2));
  t.check("pin input switched to PASS key", (await page.inputValue("#pin-key")).startsWith("10ff42fc"));

  // Copy button
  const copyBtn = page.locator("#result-kv .kv-copy").first();
  await copyBtn.click();
  await page.waitForFunction(() => {
    const b = document.querySelector("#result-kv .kv-copy");
    return b && /COPIED|FAILED/.test(b.textContent);
  }, null, { timeout: 5000 });
  const copyText = await page.locator("#result-kv .kv-copy").first().innerText();
  t.check("copy button confirms", /COPIED/.test(copyText), copyText);

  // Tampered sample
  await page.click("#load-tampered");
  await page.waitForFunction(() => /INVALID/.test((document.getElementById("result-summary") || {}).textContent || ""), null, { timeout: 15000 });
  const badges3 = await page.locator("#result-badges").innerText();
  t.check("tampered receipt → INVALID", /INVALID —/.test(await page.locator("#result-summary").innerText()) && /SIGNATURE INVALID/.test(badges3), badges3);

  // Clear sample
  await page.click("#load-clear");
  t.check("clear resets to empty state", await page.locator("#result-empty").isVisible() && !(await page.locator("#result-body").isVisible()));

  // Drag-over visual feedback
  await page.evaluate(() => {
    const ta = document.getElementById("receipt-json");
    ta.dispatchEvent(new DragEvent("dragover", { bubbles: true, cancelable: true, dataTransfer: new DataTransfer() }));
  });
  t.check("dragover highlights drop target", (await page.locator("#receipt-json").getAttribute("class") || "").includes("drop-target"));
  await page.evaluate(() => {
    const ta = document.getElementById("receipt-json");
    ta.dispatchEvent(new DragEvent("dragleave", { bubbles: true, cancelable: true, dataTransfer: new DataTransfer() }));
  });
  t.check("dragleave clears highlight", !((await page.locator("#receipt-json").getAttribute("class") || "").includes("drop-target")));

  t.check("no console/page errors on verify", errors.length === 0, errors.join(" | "));
  t.check("no CSP violations on verify", (await cspViolations(page)).length === 0, (await cspViolations(page)).join(" | "));
  await context.close();
});

await t.step("keyboard shortcut + wrapped JSON textarea", async () => {
  const fixture = JSON.parse((await httpGet("/playground-receipt-pass.json")).text);
  const { context, page, errors } = await openPage(browser);
  await page.goto(BASE_URL + "/verify.html", { waitUntil: "networkidle" });
  const wrap = await page.evaluate(() => getComputedStyle(document.getElementById("receipt-json")).whiteSpace);
  t.check("receipt textarea wraps long lines", wrap === "pre-wrap", wrap);
  t.check("shortcut hint visible", await page.locator(".kbd-hint").isVisible());
  t.check("verify button exposes aria-keyshortcuts", /Meta\+Enter/.test((await page.locator("#verify-btn").getAttribute("aria-keyshortcuts")) || ""));
  await page.fill("#receipt-json", JSON.stringify(fixture, null, 2));
  await page.fill("#pin-key", await page.evaluate(() => window.SeloVerify.PASS_PINNED_FP));
  await page.focus("#receipt-json");
  await page.keyboard.press("Control+Enter");
  await page.waitForFunction(() => /SUCCESS_WITH_RECEIPT/.test((document.getElementById("result-badges") || {}).textContent || ""), null, { timeout: 15000 });
  const summary = await page.locator("#result-summary").innerText();
  t.check("Ctrl+Enter verifies the pasted receipt", /VALID —/.test(summary) && /10ff42fc/.test(summary), summary);
  t.check("no console/page errors with shortcut", errors.length === 0, errors.join(" | "));
  await context.close();
});

await t.step("unpinned + key mismatch", async () => {
  const { context, page, errors } = await openPage(browser);
  await page.goto(BASE_URL + "/verify.html", { waitUntil: "networkidle" });

  await page.click("#load-fixture");
  await page.waitForFunction(() => /VALID/.test((document.getElementById("result-summary") || {}).textContent || ""), null, { timeout: 15000 });

  // Unpinned
  await page.fill("#pin-key", "");
  await page.click("#verify-btn");
  await page.waitForFunction(() => /UNPINNED/.test((document.getElementById("result-summary") || {}).textContent || ""), null, { timeout: 15000 });
  const sumU = await page.locator("#result-summary").innerText();
  t.check("empty pin → UNPINNED warning", /Internally consistent, but UNPINNED/.test(sumU), sumU);
  t.check("badge PROVENANCE · UNPINNED", /PROVENANCE · UNPINNED/.test(await page.locator("#result-badges").innerText()));

  // Key mismatch: pin the PASS key while verifying the FAILED receipt
  const passFp = await page.evaluate(() => window.SeloVerify.PASS_PINNED_FP);
  await page.fill("#pin-key", passFp);
  await page.click("#verify-btn");
  await page.waitForFunction(() => /KEY MISMATCH/.test((document.getElementById("result-summary") || {}).textContent || ""), null, { timeout: 15000 });
  const sumM = await page.locator("#result-summary").innerText();
  t.check("wrong pin → KEY MISMATCH", /KEY MISMATCH/.test(sumM) && /10ff42fc/.test(sumM), sumM);
  t.check("badge PROVENANCE · MISMATCH", /PROVENANCE · MISMATCH/.test(await page.locator("#result-badges").innerText()));

  // Garbage JSON is reported, not crashed
  await page.fill("#receipt-json", "{not json");
  await page.click("#verify-btn");
  await page.waitForFunction(() => /not valid JSON/.test((document.getElementById("verify-status") || {}).textContent || ""), null, { timeout: 5000 });
  t.check("malformed JSON reported", /not valid JSON/.test(await page.locator("#verify-status").innerText()));

  t.check("no console/page errors in pin tests", errors.length === 0, errors.join(" | "));
  await context.close();
});

await t.step("Web Crypto fallback when wasm is blocked", async () => {
  const { context, page, errors } = await openPage(browser, {
    routes: async (ctx) => { await ctx.route("**/verify.wasm", (r) => r.abort()); },
    allowConsole: [/Failed to load resource/],
  });
  await page.goto(BASE_URL + "/verify.html", { waitUntil: "networkidle" });
  await page.click("#load-fixture");
  await page.waitForFunction(() => /VALID/.test((document.getElementById("result-summary") || {}).textContent || ""), null, { timeout: 15000 });
  const sum = await page.locator("#result-summary").innerText();
  const kv = await page.locator("#result-kv").innerText();
  t.check("fallback still validates receipt", /VALID —/.test(sum), sum);
  t.check("engine row says Web Crypto fallback", /Web Crypto \(browser fallback\)/.test(kv), kv.slice(0, 200));
  t.check("only the blocked wasm error was logged", errors.length === 0, errors.join(" | "));
  await context.close();
});

await t.step("verify page mobile overflow", async () => {
  const { context, page } = await openPage(browser, { viewport: { width: 390, height: 844 } });
  await page.goto(BASE_URL + "/verify.html", { waitUntil: "networkidle" });
  t.check("verify.html no horizontal overflow at 390px", await noOverflow(page));
  await context.close();
});

/* ------------------------------------------------------------------ */
t.section("policy generator — URL state, tabs, ZIP");

await t.step("state round-trip + zip export", async () => {
  const { context, page, errors } = await openPage(browser);
  await page.goto(BASE_URL + "/policy.html", { waitUntil: "networkidle" });

  await page.click('#stack-row button[data-stack="python"]');
  await page.click('#agent-row button[data-agent="mock"]');
  await page.uncheck("#g-claims");
  await page.waitForFunction(() => {
    const p = new URLSearchParams(location.search);
    return p.get("stack") === "python" && p.get("agent") === "mock" && p.has("guardrails");
  }, null, { timeout: 5000 });
  const url1 = new URL(page.url());
  const out1 = await page.locator("#out-pre").innerText();
  t.check("URL carries stack=python", url1.searchParams.get("stack") === "python");
  t.check("URL carries agent=mock", url1.searchParams.get("agent") === "mock");
  t.check("URL guardrails omit claims", !url1.searchParams.get("guardrails").split(",").includes("claims"), url1.searchParams.get("guardrails"));
  t.check("config reflects Python stack", /Stack: Python/.test(out1), out1.slice(0, 120));
  t.check("config reflects mock agent", /mode: "mock"/.test(out1));
  t.check("config omits forbidden_claims when unchecked", !/forbidden_claims/.test(out1));

  // Reload with the URL and confirm the same state is restored
  await page.reload({ waitUntil: "networkidle" });
  t.check("reload restores stack chip", (await page.locator('#stack-row button[data-stack="python"]').getAttribute("aria-pressed")) === "true");
  t.check("reload restores agent chip", (await page.locator('#agent-row button[data-agent="mock"]').getAttribute("aria-pressed")) === "true");
  t.check("reload restores claims checkbox", (await page.isChecked("#g-claims")) === false);
  t.check("reload restores output", (await page.locator("#out-pre").innerText()) === out1);

  // Tablist keyboard navigation
  await page.focus("#tab-config");
  await page.keyboard.press("ArrowRight");
  t.check("ArrowRight selects task tab", (await page.locator("#tab-task").getAttribute("aria-selected")) === "true" && await page.evaluate(() => document.activeElement && document.activeElement.id === "tab-task"));
  t.check("task output uses the Python test command", /- "pytest -q"/.test(await page.locator("#out-pre").innerText()) && /goal: Fix the login redirect bug/.test(await page.locator("#out-pre").innerText()));
  await page.keyboard.press("End");
  t.check("End selects last tab", (await page.locator("#tab-ci").getAttribute("aria-selected")) === "true");
  t.check("CI output shown", /name:|on:|runs-on:/.test(await page.locator("#out-pre").innerText()));

  // ZIP download
  const dir = mkdtempSync(join(tmpdir(), "selo-zip-"));
  const [download] = await Promise.all([page.waitForEvent("download"), page.click("#download-zip")]);
  const zipPath = join(dir, download.suggestedFilename());
  await download.saveAs(zipPath);
  t.check("zip filename is selo-starter.zip", download.suggestedFilename() === "selo-starter.zip", download.suggestedFilename());
  let listing = "";
  let testOut = "";
  try {
    listing = execFileSync("unzip", ["-l", zipPath], { encoding: "utf8" });
    testOut = execFileSync("unzip", ["-t", zipPath], { encoding: "utf8" });
  } catch (e) {
    listing = "unzip failed: " + e.message;
  }
  t.check("zip contains all three starter files", /config\/selo\.yaml/.test(listing) && /tasks\/example\.md/.test(listing) && /\.github\/workflows\/selo\.yml/.test(listing), listing);
  t.check("zip passes CRC test", /No errors detected/.test(testOut), testOut.trim());
  rmSync(dir, { recursive: true, force: true });

  await page.setViewportSize({ width: 390, height: 844 });
  t.check("policy no horizontal overflow at 390px", await noOverflow(page));
  t.check("no console/page errors on policy", errors.length === 0, errors.join(" | "));
  t.check("no CSP violations on policy", (await cspViolations(page)).length === 0, (await cspViolations(page)).join(" | "));
  await context.close();
});

/* ------------------------------------------------------------------ */
t.section("other pages — clean load, tabs, 404, concept labels");

await t.step("solutions tablist keyboard", async () => {
  const { context, page, errors } = await openPage(browser);
  await page.goto(BASE_URL + "/solutions.html", { waitUntil: "networkidle" });
  await page.focus('#uc-tabs [role="tab"][data-cat="all"]');
  await page.keyboard.press("ArrowRight");
  t.check("ArrowRight selects Compliance tab", (await page.locator('#uc-tabs [role="tab"][data-cat="compliance"]').getAttribute("aria-selected")) === "true");
  t.check("focus follows on solutions", await page.evaluate(() => document.activeElement && document.activeElement.getAttribute("data-cat") === "compliance"));
  await page.keyboard.press("Home");
  t.check("Home returns to All", (await page.locator('#uc-tabs [role="tab"][data-cat="all"]').getAttribute("aria-selected")) === "true");
  await page.setViewportSize({ width: 320, height: 720 });
  t.check("solutions no horizontal overflow at 320px", await noOverflow(page));
  t.check("no console/page errors on solutions", errors.length === 0, errors.join(" | "));
  t.check("no CSP violations on solutions", (await cspViolations(page)).length === 0, (await cspViolations(page)).join(" | "));
  await context.close();
});

await t.step("vault + directory concept labels", async () => {
  for (const path of ["/vault.html", "/directory.html"]) {
    const { context, page, errors } = await openPage(browser);
    await page.goto(BASE_URL + path, { waitUntil: "networkidle" });
    const html = await page.content();
    const robots = await page.locator('meta[name="robots"]').getAttribute("content").catch(() => "");
    t.check(path + " labelled concept preview", /CONCEPT PREVIEW/i.test(html));
    t.check(path + " noindex", /noindex/i.test(robots || ""), robots || "(no robots meta)");
    t.check(path + " no console/page errors", errors.length === 0, errors.join(" | "));
    t.check(path + " no horizontal overflow at 390px", await (async () => {
      await page.setViewportSize({ width: 390, height: 844 });
      return noOverflow(page);
    })());
    await context.close();
  }
});

await t.step("404 page", async () => {
  const { context, page, errors } = await openPage(browser, { allowConsole: [/Failed to load resource/] });
  const res = await page.goto(BASE_URL + "/no-such-page", { waitUntil: "networkidle" });
  t.check("404 status code", res && res.status() === 404, String(res && res.status()));
  t.check("404 page renders", /This page is not in the receipt\./.test(await page.content()));
  t.check("404 links home/verify/policy", (await page.locator('a[href="/"]').count()) >= 1 && (await page.locator('a[href="/verify.html"]').count()) >= 1 && (await page.locator('a[href="/policy.html"]').count()) >= 1);
  t.check("404 no page errors", errors.length === 0, errors.join(" | "));
  t.check("404 no overflow at 390px", await (async () => { await page.setViewportSize({ width: 390, height: 844 }); return noOverflow(page); })());
  await context.close();
});

await t.step("desktop hides the mobile nav toggle", async () => {
  const { context, page } = await openPage(browser);
  await page.goto(BASE_URL + "/", { waitUntil: "networkidle" });
  t.check(".nav-toggle hidden at 1280px", !(await page.locator(".nav-toggle").isVisible()));
  await context.close();
});

await browser.close();
const ok = t.summary();
process.exit(ok ? 0 : 1);
