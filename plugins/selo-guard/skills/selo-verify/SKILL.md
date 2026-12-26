---
name: selo-verify
description: "Verify agent changes with Selo before opening a PR — scan the real diff for secrets, forbidden files and weakened tests, then seal or check a signed receipt."
---

# Selo verify

Use Selo to check what actually changed before you ship.

1. Scan the working tree:
   ```bash
   selo scan
   ```
   or seal a signed receipt:
   ```bash
   selo pro push ./receipt.json --token "$SELO_PRO_TOKEN"
   ```
2. If a receipt exists, verify it offline:
   ```bash
   selo verify receipt.json --pubkey <fingerprint>
   ```
3. Report the verdict (VERIFIED / BLOCKED), the diff hash and any violations with `file:line`.
Never claim a change is safe without a passing scan or receipt.
