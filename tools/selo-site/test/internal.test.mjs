// Internal (gitignored) pages smoke tests: audit board + stakeholder deck,
// served by selo-site via --mount /internal=.internal-docs/audit-site.
// Skips gracefully when the mount is not configured.
//
// Run:  BASE_URL=http://127.0.0.1:8931 PLAYWRIGHT_PATH=… node tools/selo-site/test/internal.test.mjs

import { readFileSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  loadPlaywright, launch, openPage, httpGet, noOverflow, makeChecker, BASE_URL,
} from "./lib.mjs";

const { chromium } = loadPlaywright();
const t = makeChecker();

const probe = await httpGet("/internal/audit.html");
if (probe.status === 404) {
  console.log("SKIP: /internal is not mounted (start selo-site with --mount /internal=.internal-docs/audit-site)");
  process.exit(0);
}

const browser = await launch(chromium);

/* ------------------------------------------------------------------ */
t.section("audit board");

await t.step("render, filter, resolve, note, persist, export, reset", async () => {
  const { context, page, errors } = await openPage(browser);
  await page.goto(BASE_URL + "/internal/audit.html", { waitUntil: "networkidle" });

  const items = page.locator("#findings-list .finding-item");
  t.check("8 findings listed", (await items.count()) === 8, String(await items.count()));
  t.check("table has 8 rows", (await page.locator("#findings-tbody tr").count()) === 8);
  t.check("progress pill starts at 6 / 8 resolved", /6\s*\/\s*8/.test(await page.locator("#progress-pill").innerText()), await page.locator("#progress-pill").innerText());
  t.check("detail shows the first finding", (await page.locator("#finding-detail h2").innerText()).length > 0);

  // Category tab filter
  await page.click('#category-tablist [data-cat="conversion"]');
  const convCount = await items.count();
  t.check("conversion tab narrows the list", convCount > 0 && convCount < 8, String(convCount));
  await page.click('#category-tablist [data-cat="all"]');
  t.check("all tab restores 8 findings", (await items.count()) === 8);

  // Select an OPEN finding (f3), resolve it, add a note
  await page.click('#findings-list .finding-item[data-id="f3"]');
  const firstTitle = await page.locator("#finding-detail h2").innerText();
  await page.click("#toggle-resolve-btn");
  t.check("resolve toggles the item to RESOLVED", /RESOLVED/.test(await page.locator('#findings-list .finding-item[data-id="f3"]').innerText()));
  t.check("progress pill increments", /7\s*\/\s*8/.test(await page.locator("#progress-pill").innerText()), await page.locator("#progress-pill").innerText());

  await page.fill("#note-input", "Keep WhatsApp optional in modal");
  await page.click('#add-note-form button[type="submit"]');
  t.check("note appears in the list", /Keep WhatsApp optional in modal/.test(await page.locator("#finding-detail .notes-list").innerText()));

  // Status filter: open only shows the one remaining open finding
  await page.selectOption("#status-filter", "open");
  t.check("open-only filter hides resolved items", (await items.count()) === 1, String(await items.count()));
  await page.selectOption("#status-filter", "resolved");
  t.check("resolved-only filter shows 7 items", (await items.count()) === 7, String(await items.count()));
  await page.selectOption("#status-filter", "all");

  // Persistence across reload
  await page.reload({ waitUntil: "networkidle" });
  t.check("resolved state persists across reload", /RESOLVED/.test(await page.locator('#findings-list .finding-item[data-id="f3"]').innerText()));
  t.check("progress persists", /7\s*\/\s*8/.test(await page.locator("#progress-pill").innerText()), await page.locator("#progress-pill").innerText());
  await page.click('#findings-list .finding-item[data-id="f3"]');
  t.check("note persists across reload", /Keep WhatsApp optional in modal/.test(await page.locator("#finding-detail .notes-list").innerText()));
  t.check("detail title matches selection", (await page.locator("#finding-detail h2").innerText()) === firstTitle);

  // Table row click selects the finding
  const thirdRow = page.locator("#findings-tbody tr").nth(2);
  const thirdId = await thirdRow.getAttribute("data-id");
  await thirdRow.click();
  t.check("table row selects the finding", (await page.locator("#findings-list .finding-item[aria-selected='true']").getAttribute("data-id")) === thirdId);

  // Export JSON
  const [download] = await Promise.all([page.waitForEvent("download"), page.click("#export-btn")]);
  t.check("export filename", download.suggestedFilename() === "selo-audit-state.json", download.suggestedFilename());
  const dir = mkdtempSync(join(tmpdir(), "selo-audit-"));
  const exportPath = join(dir, "state.json");
  await download.saveAs(exportPath);
  const payload = JSON.parse(readFileSync(exportPath, "utf8"));
  t.check("export payload shape", payload.total === 8 && payload.resolvedCount === 7 && Array.isArray(payload.findings) && payload.findings.length === 8, JSON.stringify({ total: payload.total, resolvedCount: payload.resolvedCount }));
  const first = payload.findings.find((f) => f.title === firstTitle);
  t.check("export includes the note", first && first.resolved === true && first.notes.some((n) => /Keep WhatsApp optional/.test(n.text)));
  rmSync(dir, { recursive: true, force: true });

  // Reset clears local changes back to the baseline (6 / 8)
  await page.click("#reset-btn");
  t.check("reset restores baseline 6 / 8", /6\s*\/\s*8/.test(await page.locator("#progress-pill").innerText()), await page.locator("#progress-pill").innerText());
  await page.reload({ waitUntil: "networkidle" });
  t.check("reset persisted across reload", /6\s*\/\s*8/.test(await page.locator("#progress-pill").innerText()));

  t.check("no console/page errors on audit", errors.length === 0, errors.join(" | "));
  await context.close();
});

await t.step("audit mobile overflow", async () => {
  const { context, page } = await openPage(browser, { viewport: { width: 390, height: 844 } });
  await page.goto(BASE_URL + "/internal/audit.html", { waitUntil: "networkidle" });
  t.check("audit no horizontal overflow at 390px", await noOverflow(page));
  await context.close();
});

/* ------------------------------------------------------------------ */
t.section("stakeholder deck");

await t.step("navigation, dots, deep link, keyboard", async () => {
  const { context, page, errors } = await openPage(browser);
  await page.goto(BASE_URL + "/internal/deck.html", { waitUntil: "networkidle" });

  const counter = page.locator("#slide-counter");
  t.check("6 slides exist", (await page.locator("#deck-stage [data-slide]").count()) === 6);
  t.check("6 dots rendered", (await page.locator("#deck-dots .deck-dot").count()) === 6);
  t.check("starts on slide 1", /SLIDE 1 \/ 6/.test(await counter.innerText()), await counter.innerText());
  t.check("only slide 1 visible", await page.locator('#deck-stage [data-slide="1"]').isVisible() && !(await page.locator('#deck-stage [data-slide="2"]').isVisible()));

  await page.click("#next-slide");
  t.check("Next → slide 2", /SLIDE 2 \/ 6/.test(await counter.innerText()) && await page.locator('#deck-stage [data-slide="2"]').isVisible());
  t.check("hash follows slide", (await page.evaluate(() => location.hash)) === "#slide-2");
  await page.click("#prev-slide");
  t.check("Prev → slide 1", /SLIDE 1 \/ 6/.test(await counter.innerText()));

  await page.keyboard.press("ArrowRight");
  t.check("ArrowRight advances", /SLIDE 2 \/ 6/.test(await counter.innerText()));
  await page.keyboard.press("End");
  t.check("End → slide 6", /SLIDE 6 \/ 6/.test(await counter.innerText()));
  await page.keyboard.press("Home");
  t.check("Home → slide 1", /SLIDE 1 \/ 6/.test(await counter.innerText()));

  await page.locator("#deck-dots .deck-dot").nth(3).click();
  t.check("dot 4 → slide 4", /SLIDE 4 \/ 6/.test(await counter.innerText()) && (await page.locator("#deck-dots .deck-dot").nth(3).getAttribute("aria-current")) === "true");

  // Deep link
  await page.goto(BASE_URL + "/internal/deck.html#slide-4", { waitUntil: "networkidle" });
  t.check("deep link #slide-4 opens slide 4", /SLIDE 4 \/ 6/.test(await counter.innerText()) && await page.locator('#deck-stage [data-slide="4"]').isVisible());

  t.check("no console/page errors on deck", errors.length === 0, errors.join(" | "));
  await context.close();
});

await t.step("deck mobile overflow", async () => {
  const { context, page } = await openPage(browser, { viewport: { width: 390, height: 844 } });
  await page.goto(BASE_URL + "/internal/deck.html", { waitUntil: "networkidle" });
  for (let i = 1; i <= 6; i++) {
    await page.goto(BASE_URL + "/internal/deck.html#slide-" + i, { waitUntil: "networkidle" });
    t.check("deck slide " + i + " no overflow at 390px", await noOverflow(page));
  }
  await context.close();
});

await browser.close();
const ok = t.summary();
process.exit(ok ? 0 : 1);
