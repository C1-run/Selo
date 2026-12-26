# Selo Guard for OpenCode

A native OpenCode plugin that applies Selo's policy to tool calls.

## Install

Copy `selo-guard.ts` into your project's `.opencode/plugin/` directory (or into
`~/.config/opencode/plugin/` for every project) and restart OpenCode. The default
export `SeloGuard` is picked up automatically.

## What it blocks

- writes/edits to `.env`, `*.pem`, `*.key`, `*.p12`, `id_rsa`, `id_ed25519`
- reads of those same files (including via `cat`/`grep`/`sed` in the shell)
- `git push --force` / `-f` (suggests `--force-with-lease`)

After a write/edit it leaves a `selo_hint` in the tool metadata reminding the agent
to run `selo scan` or seal a receipt before opening a PR.
