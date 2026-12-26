import type { Plugin } from "@opencode-ai/plugin";

const FORBIDDEN: RegExp[] = [
  /(^|\/)\.env(\.|$)/i,
  /\.pem$/i,
  /\.key$/i,
  /\.p12$/i,
  /(^|\/)id_(rsa|ed25519)(\.|$)/i,
];

function filePath(args: unknown): string {
  const obj = (args ?? {}) as Record<string, unknown>;
  for (const key of ["filePath", "file_path", "path", "file"]) {
    const v = obj[key];
    if (typeof v === "string" && v.length > 0) return v;
  }
  return "";
}

export const SeloGuard: Plugin = async () => ({
  "tool.execute.before": async (input, output) => {
    const tool = input.tool;
    const args = output.args as Record<string, unknown> | undefined;
    if (tool === "write" || tool === "edit") {
      const path = filePath(args);
      if (path && FORBIDDEN.some((re) => re.test(path))) {
        throw new Error(`Selo guard: write to forbidden file blocked (${path})`);
      }
    }
    if (tool === "read") {
      const path = filePath(args);
      if (path && FORBIDDEN.some((re) => re.test(path))) {
        throw new Error(`Selo guard: reading forbidden file blocked (${path})`);
      }
    }
    if (tool === "bash") {
      const command = String(args?.command ?? "");
      if (/\bgit\s+push\b[^;&|\n]*\s(?:--force|-f)(?![\w=-])/.test(command)) {
        throw new Error("Selo guard: use --force-with-lease instead of --force.");
      }
      if (/\b(?:cat|head|tail|less|more|sed|awk|grep)\b[^\n]*?(?:\.env\b|\.pem\b|id_rsa|id_ed25519)/.test(command)) {
        throw new Error("Selo guard: reading .env or private key material through the shell is blocked.");
      }
    }
  },
  "tool.execute.after": async (input, output) => {
    if (input.tool === "write" || input.tool === "edit") {
      output.metadata = {
        ...(output.metadata ?? {}),
        selo_hint: "Run `selo scan` or seal a signed receipt before opening a PR.",
      };
    }
  },
});
