# Selo Guard — Capy plugin

Native Capy agent hooks + skill + Selo MCP server.

- `hooks.ts` blocks writes/reads of `.env`, `*.pem`, `*.key`, SSH keys, and `git push --force`.
- `skills/selo-verify` teaches the agent to run `selo scan` and `selo verify` before opening a PR.
- To connect the Selo MCP server too, add a custom MCP server in Capy Settings → MCP & plugins with command `selo` and args `mcp serve`.

## Install

Save the plugin folder from a Capy thread (`plugin.save`) or add it from GitHub in Settings → MCP & plugins → Add your own.

Requires the `selo` binary (Apache-2.0): https://github.com/C1-run/selo
