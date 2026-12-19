#!/usr/bin/env node
// Generates STATUS.md from landing/status.json (the single source of truth for
// the public transparency page). Run: node tools/selo-site/gen-status.mjs
//
// The Playwright suite imports renderStatusMd() and asserts STATUS.md equals
// its output, so the markdown cannot drift from the page.

import { readFileSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

export function renderStatusMd(s) {
  const lines = [];
  lines.push("# Selo status", "");
  lines.push(
    "> Generated from `landing/status.json` by `tools/selo-site/gen-status.mjs`.",
    "> Do not edit by hand: edit the JSON, then run `node tools/selo-site/gen-status.mjs`.", ""
  );
  lines.push(`Updated: ${s.updated} · Version: v${s.version} · Stage: ${s.stage}`, "");
  lines.push(s.summary, "");

  lines.push(`## ${s.demand.label}`, "");
  lines.push("| Metric | Count |", "| --- | ---: |");
  for (const m of s.demand.metrics) lines.push(`| ${m.label} | ${m.value} |`);
  lines.push("", s.demand.note, "");

  lines.push("## Shipped", "");
  for (const item of s.shipped) {
    const ev = item.evidence.map((p) => `\`${p}\``).join(", ");
    lines.push(`- **${item.title}** — ${item.detail} Evidence: ${ev}`);
  }
  lines.push("");

  lines.push("## Not built", "", "| Priority | Item | Detail |", "| --- | --- | --- |");
  for (const item of s.not_built) lines.push(`| ${item.priority} | ${item.title} | ${item.detail} |`);
  lines.push("");

  lines.push("## Security posture", "", "### Holds", "");
  for (const c of s.security.holds) {
    const ev = c.evidence.map((p) => `\`${p}\``).join(", ");
    lines.push(`- ${c.claim} Evidence: ${ev}`);
  }
  lines.push("", "### Conditional", "");
  for (const c of s.security.conditional) {
    const ev = c.evidence.map((p) => `\`${p}\``).join(", ");
    lines.push(`- ${c.claim} Evidence: ${ev}`);
  }
  lines.push("", "### Gaps", "");
  for (const g of s.security.gaps) lines.push(`- ${g.gap}`);
  lines.push("");

  lines.push(`## ${s.urgency.label}`, "", s.urgency.headline, "");
  for (const st of s.urgency.steps) lines.push(`- **${st.label}** — ${st.text}`);
  lines.push("", s.urgency.note, "");
  return lines.join("\n");
}

const here = dirname(fileURLToPath(import.meta.url));
const repoRoot = resolve(here, "../..");

export function loadStatus(root = repoRoot) {
  return JSON.parse(readFileSync(join(root, "landing/status.json"), "utf8"));
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const md = renderStatusMd(loadStatus());
  writeFileSync(join(repoRoot, "STATUS.md"), md);
  console.log(`wrote STATUS.md (${md.length} bytes)`);
}
