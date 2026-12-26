import { definePlugin } from "@capy/plugin-sdk";

const FORBIDDEN: RegExp[] = [
  /(^|\/)\.env(\.|$)/i,
  /\.pem$/i,
  /\.key$/i,
  /\.p12$/i,
  /(^|\/)id_(rsa|ed25519)(\.|$)/i,
];

function toolPath(input: unknown): string {
  const obj = (input ?? {}) as Record<string, unknown>;
  for (const key of ["file_path", "path", "file", "target_file"]) {
    const v = obj[key];
    if (typeof v === "string" && v.length > 0) return v;
  }
  return "";
}

export default definePlugin({
  name: "selo-guard",
  hooks: {
    beforeTool: [
      {
        id: "selo-block-forbidden-file",
        description: "Block writes to .env, key material and SSH private keys",
        match: ["write", "edit"],
        onFailure: "block",
        run(event) {
          const path = toolPath(event.input);
          if (!path) return;
          if (FORBIDDEN.some((re) => re.test(path))) {
            return { block: `Selo guard: write to forbidden file blocked (${path})` };
          }
        },
      },
      {
        id: "selo-block-force-push",
        description: "Block git push --force (use --force-with-lease instead)",
        match: ["bash"],
        onFailure: "block",
        run(event) {
          if (event.tool !== "bash") return;
          const command = String((event.input as Record<string, unknown>)?.command ?? "");
          if (/\bgit\s+push\b[^;&|\n]*\s(?:--force|-f)(?![\w=-])/.test(command)) {
            return { block: "Selo guard: use --force-with-lease instead of --force." };
          }
        },
      },
      {
        id: "selo-block-secret-read",
        description: "Block shell reads of .env and private key files",
        match: ["bash"],
        onFailure: "block",
        run(event) {
          if (event.tool !== "bash") return;
          const command = String((event.input as Record<string, unknown>)?.command ?? "");
          if (/\b(?:cat|head|tail|less|more|sed|awk|grep)\b[^\n]*?(?:\.env\b|\.pem\b|id_rsa|id_ed25519)/.test(command)) {
            return { block: "Selo guard: reading .env or private key material through the shell is blocked." };
          }
        },
      },
    ],
    afterTool: [
      {
        id: "selo-receipt-reminder",
        description: "After a write/edit, remind the agent that a Signed receipt can be produced",
        match: ["write", "edit"],
        async run(event, ctx) {
          if (event.isError) return;
          const res = await ctx.exec("git", ["diff", "--name-only", "HEAD"]);
          if (res.exitCode !== 0) return;
          const files = res.stdout.split(/\r?\n/).filter(Boolean);
          if (files.length === 0) return;
          if (files.length > 200) return;
          return {
            context: `Selo guard: ${files.length} changed file(s) — run \`selo scan\` or seal a receipt before opening a PR.`,
          };
        },
      },
    ],
  },
});
