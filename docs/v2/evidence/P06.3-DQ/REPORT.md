# P06.3-DQ — Deployment qualification preparation

Baseline `2947f9c6abe00070dd069e92ec407912058eb50d`. Preparation only. No live RPC requests, account dashboard access, expenditure, deployment or workload changes. AC05 and AC06 remain BLOCKED; no P07 authorization. See [P06.3-Q](../P06.3-Q/REPORT.md) and [P06.3-S](../P06.3-S/REPORT.md) for existing evidence.

## Allowance and cost gate

| Account | Provisioning evidence | Free balance, billing units and overage | Verified spend ceiling |
|---|---|---|---|
| SolidRPC | Endpoint configuration previously verified without recording values | Unknown for this account | None |
| Ankr | Endpoint configuration previously verified without recording values | Unknown for this account | None |

Public pricing and rate-limit documentation cannot establish the plan attached to these credentials. Obtain owner-supplied, redacted authenticated dashboard or provider confirmation for **each** account showing plan and endpoint association (without keys), remaining free credits and reset/expiry, per-method and batch billing units including failed calls, shared quota scope, rate limits, overage/automatic top-up and billing settings, and a hard zero-charge enforcement mechanism. Record timestamp and provider terms. Confirm sufficient remaining allowance after other consumers and reserve the maximum chargeable units for the approved run. Never include credentials in evidence. If billing can exceed USD 0 or the applicable units cannot be bounded, do not call.

## Proposed bounded acquisition

The following is a planning ceiling, not an executable authorization. Select four configured pools only after freezing their deployment identities, fee tiers, one canonical block hash, sample amounts and directions. SolidRPC is primary, Ankr is the secondary witness. Counts are JSON-RPC items, including failures, not HTTP exchanges or billing credits. Batch transport does not reduce assumed billing. No automatic retries. Maximum 2 items/s per provider, sequential dependency stages, abort on mismatch, unsupported required method or exhausted budget.

| Stage and method | SolidRPC | Ankr | Requirement and dependency |
|---|---:|---:|---|
| Chain ID and block/header reads | 5 | 5 | Mandatory; compare identity, hash, parent and header at selected height |
| Hash-pinned `eth_getCode` | 12 | 0 | Mandatory runtime for configured contracts; compare to independently reproduced verified artifacts |
| Pinned factory/pool association calls | 12 | 4 | Mandatory; factory mappings and pool identities, secondary corroboration |
| Pinned core/configuration calls | 24 | 8 | Mandatory; token order, immutables, fee, spacing, operator, price, tick and liquidity |
| Pinned bitmap and tick reads | 96 | 32 | Mandatory for traversed intervals; secondary checks; missing words remain unknown |
| Pinned observation/configuration reads | 152 | 8 | Mandatory for applicable Algebra paths; ceiling may be insufficient for complete witnesses |
| Pinned Quoter calls | 96 | 0 | Mandatory stratified parity after state qualification; both directions, sizes, crossings and reverts |
| **Maximum items** | **397** | **57** | **454 combined** |

Use `requireCanonical` block-hash selectors for state reads. Check chain identity and canonical hash again at completion within the header budget. Record raw requests, results, errors and provenance outside Git with checksums. Code must match runtime artifacts with verified immutable substitutions and any proxy or library resolution. Verify factory/deployer associations, router and quoter selectors and configured addresses against pinned source and runtime; creation-code identity alone is insufficient. Verify protocol-specific fee and incentive configuration and tick coverage. Compare exact local quote outputs and applicable reverts to the deployed Quoter at the same hash. A block-end snapshot does not establish transaction-index prestate. Provider agreement does not prove independent backends.

The table allocates ceilings, not demonstrated sufficient counts. Required association, bytecode, state or parity evidence may exceed a stage or lack an available pinned method. Stop and seek a revised itemized approval; do not silently omit evidence or substitute latest state. Optional diagnostics (extra blocks, traces or extra pools) are excluded and require a separate budget. Maximum monetary cost must be USD 0; actual units and account-specific prices are unverified. For each provider compute the sum of attempted items times the maximum applicable method weight, including any batch, failure and shared-quota rules. No numeric credit or dollar estimate is defensible until those rules are verified.

## Observation boundary

Current implementation requires a fully witnessed ring and does not implement sparse witness validation. Full cold acquisition can require 65,536 getters or 131,072 storage reads per pool, outside the ceiling. A possible future single-write sparse proof needs latest/previous slots, initialization of the next slot, oldest slot, independently checked ordered lookup brackets for the 86,400-second window and virtual-write endpoints, both directional fee configurations and preceding in-block volume. The prior estimate of roughly 64 search slot getters plus fixed dependencies assumes verified ring ordering and overlapping reads; it is not measured or a supported acquisition path. Reject absent dependencies. A hash-pinned block-end read alone cannot establish preceding in-block volume or transaction-index state. Until an independently validated sparse path or separately approved sufficient full-ring budget exists, the proposed 454-item plan cannot qualify Algebra observations. Same-hash immutable caching can save repeated reads; cross-block reuse requires verified transitions and reorg invalidation.

## Decision and next action

Qualification remains **BLOCKED**. Obtain the two redacted account records above and evidence of the precise canonical sample, supported pinned methods, runtime artifacts and observation path. Then request explicit owner approval for the frozen sample, item and per-method credit ceilings, 2 items/s/provider, zero retries, zero-charge hard cap and stop conditions. No live acquisition is authorized by this report. If the necessary evidence cannot fit the verified free allowance, retain the blocker. Rollback is removal of this preparation report; no runtime or external resources changed.
