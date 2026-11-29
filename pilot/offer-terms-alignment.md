# Offer terms — first-cohort alignment

Current sources of truth: the landing page `#pilot` section, `scope-offer.md`
v1.1, and the C1 Factory Operator Handbook v1.3. They must describe the same
offer. This is a reconciliation sheet, not a contract.

| Term | Current offer | Where it must appear |
|---|---|---|
| Price / timing | $0 for the first cohort; one agency repo; 14 days; up to two customer-run agent changes | Landing card, scope, recap |
| Exchange | Documented feedback and a publishable case study | Landing card, scope, recap |
| Who runs the agent | The agency runs and supervises its own coding agent; C1 assists Selo setup and evidence review and does not write feature code | Landing, scope |
| Client reviewer | Named client-side technical approver reruns the agreed checks and verifies the receipt | Landing, scope, acceptance |
| No eligible change | One free re-run after re-scope | Landing, scope |
| C1 effort cap | Six hours for setup, signer, diff review, calls, and support | Scope |
| Pre-work paperwork | Zoom recap, email confirmation, written code-owner authorization, and filled scope/privacy/IP/acceptance terms before kickoff | Scope exhibits |
| Signer identity | Default receipt is C1/operator-signed, tamper-evident evidence; client-controlled identity is optional | Scope, acceptance |
| Exclusions | No hosted scheduler, Vault retention, alerts, policy crosswalks, certification, or prevention claim | Landing, scope, acceptance |
| Payment | None during early access; paid terms, if any, are published only after the cohort ends | Landing, scope |

## Gate

Do not send a pilot offer until the current-release rehearsal verifies, the
four client-specific documents are filled and accepted in writing, and the
client's named technical approver has walked through the review checklist.
Run `./check-gates.sh`; a `NOT READY` result blocks kickoff.

## Update 2026-11-28

The public kit and scope were aligned to the free first cohort. The older prepaid offer is retired for this launch and must not be presented as
current. No hosted capability or customer result is implied by the rehearsal.
