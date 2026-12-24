# TitanArb V2 — Master Specification

**Version:** 1.1.0 · **Date:** 2026-12-21 · **Status:** Revised development plan. Live authorization pending.
**Repository:** https://github.com/arashdm2020/titanarb-engine · **Audited source:** `eb5b64b139fe84cbb8a1cbdfbbf426cf5e10a478` (master, 2026-09-06).

## 1. Purpose and authority
Build a deterministic atomic arbitrage engine with Arbitrum One as the reference network. Prioritize reliable discovery, accurate and timely decisions, prevention of incorrect candidate elimination, lower end-to-end decision latency, efficient simulation and execution, controlled financial and operational risk, efficient RPC use and portability across supported EVM networks. The engine must explain misses, estimate executable net PnL and reconcile outcomes. Zero trades can be correct. Forced trades, manufactured metrics and unsupported profit guarantees are prohibited.

This document defines scope and normative requirements (MUST/SHALL); the companion [Architecture](TITANARB_V2_ARCHITECTURE.md), [Economic Model](TITANARB_V2_ECONOMIC_MODEL.md), [Technical Audit](TITANARB_V2_TECHNICAL_AUDIT.md), [Roadmap](TITANARB_V2_IMPLEMENTATION_ROADMAP.md) and [Acceptance Criteria](TITANARB_V2_ACCEPTANCE_CRITERIA.md) are integral. The economic model controls unit semantics; acceptance controls promotion; conflicts require an explicit ADR and owner approval, never silent reinterpretation. Version all policy, schemas and ADRs with the commit that implements them. The six documents establish requirements, not proof of implementation.

## 2. Scope and continuity

Portability applies to one active EVM network at a time. Arbitrum remains the reference. For compatible deployments, select a profile and adapters without editing replay, discovery, accounting or optimizer logic. Isolate gas, ordering, finality, receipts, funding, venue versions and address registries. Scope identities and caches by chain. Unknown capabilities disable the affected path. Mock parity grants no live network approval. No bridge or simultaneous multi-chain execution.

R-05 follows Roadmap §6. Use targeted causal replay and independent references for engineering validation. Exhaustive acquisition, market-wide comparison, survival research, cross-network studies and expected-value sensitivity remain optional research. P09 still requires verified active ordering evidence for the scope it qualifies. Complete the control plane in Roadmap §8 after AC10 and before P11.

Under R-05, preserve existing provisional datasets and acquire further data only under an authorized budget and canonical block, receipt, log and archive-state controls. B3 must independently verify balance and storage pre-state for each transaction-index-dependent conclusion, including any C1 comparison in that scope. Targeted results support only their declared coverage. Market-wide profitability remains unverified. Independent development may proceed with its phase-specific prerequisites. Production promotion requires the existing gates or a separately approved equivalence decision under the Acceptance Criteria. This amendment grants no such equivalence.

V1 is offline. V2 development requires no running V1, V1-versus-V2 comparison or historical V1 benchmark. Retain the audited baseline, saved fixtures and regression evidence. Approved executor or adapter reuse remains subject to deployment identity, invariant and parity checks. Compare V2 against independent references and pinned V2 regressions.

- Initial release: chain ID 42161; Aave V3 flashLoanSimple; Uniswap V3 and the deployed Camelot/Algebra version (verify code hash, ABI and math before enabling). Approved funding assets remain USDC, USDT, WETH and ARB; distinct address identities, no symbol aliases as security keys. Market assets and execution allowlist remain independent. Existing 2–4-hop, same-loan-asset closure and atomic repayment boundary remain. Review exact deployment/config, never assume mainnet addresses from docs alone.
- Preserve Go, existing executor/adapters subject to tests, simulation and risk gates, Telegram and telemetry, deployment/runbooks, route memory and pair ranking as optional prioritizers, not exclusionary correctness gates. Preserve Phase-2 read-only observer boundary while replacing economic internals; do not promote residual inventory valuation into execution. No cross-chain, inventory, novel funding or unsupported DEX in initial scope.
- Release A uses commercial RPC for state ingestion/reconciliation and local quote math. Nitro B or feed C is conditional on replay and measured latency/cost benefit, not a prerequisite. No provision/purchase authorized by this specification.
- Rebuild state, quote, search and sizing core incrementally behind compatibility interfaces/feature gates. No wholesale rewrite or simultaneous change of contract, routing and policy.

## 3. Normative requirement register
| ID | SHALL requirement | Owner phase |
|---|---|---|
| R-01 | Capture baseline SHA, redacted effective configuration, deployment identity, test inventory and evidence provenance; distinguish source facts from hypotheses. | P00 |
| R-02 | Typed integer raw amounts keyed by chain/token; checked cross-token conversions, conservative rounding and one normalized numeraire for PnL/thresholds. No floats in financial decision arithmetic. | P01 |
| R-03 | Use one versioned economic model at detector, optimizer, simulation and receipt reconciliation; explicit costs/unknowns; never double count swap fees or L1 fee. | P01 |
| R-04 | Every attempted/deferred evaluation has stage/reason and trace; account for skipped route sets, unavailable data, drops and superseded work without inventing results. | P02 |
| R-05 | Causal replay and independent bounded reference search for covered engineering decisions. Measure covered recall, missed net, execution feasibility and uncertainty. Record an owner investment decision for any research-dependent expenditure or expansion. | P03 |
| R-06 | Provider health, shared quotas, priority scheduling, bounded retries, pinning and fail-closed behavior on inconsistent chain identity. | P04 |
| R-07 | Versioned immutable local snapshots by block hash; complete ordered state, gap recovery, reorg rollback, generation-aware dirty acknowledgement. | P05 |
| R-08 | Bit-exact integer quote adapters and explicit unsupported-state errors; zero remote calls for ready-state local screening, never approximate a missing tick as empty. | P06 |
| R-09 | Canonical route identities, reverse indexes, dependency-complete invalidation, bounded fairness, full-scan audit and dynamic search policy. | P07 |
| R-10 | Hybrid sizing with provable relaxed solver where applicable, bounded fallback, exact candidate validation and documented optimality gap. | P08 |
| R-11 | Atomic same-asset executor, authenticated callbacks, access controls, no unreviewed token/adapter, profit/repayment checks, measured gas. | P09 |
| R-12 | Replaceable ordering adapter; verify active regime, pin and simulate actual request, fresh recheck, bounded cost/nonce management and receipt reconciliation. | P09 |
| R-13 | Default no-sign/no-send; prove parity and safety in fork and shadow, require explicit separate release authorization and caps for live. | P10/P11 |
| R-14 | Conditional scaling, funding/venue additions only after measured case, separate validation and policy approval. | P12 |

## 4. Operational modes and hard invariants
READ_ONLY: ingestion/replay; cannot invoke signer or send interface. SHADOW: independent decisions and unsigned transaction simulation; no broadcast capability even on config error. FORK: isolated chain and disposable keys, no production endpoints/signers. LIVE: feature switch plus explicit owner approval, versioned allowlist, limits and healthy state; no implicit promotion/restart enablement. All modes preserve audit trail. Keep secrets in runtime secret store; redact URLs with credentials, auth tokens, wallet keys and raw signed payloads. Runtime settings require authenticated authorization, bounded validated values, atomic versioning and actor audit; changes invalidate dependent decisions.
Invariants: one canonical snapshot per candidate, full token/route identity, verified funding cap and premium, nonnegative conservative net above policy, final token = loan token, exact repayment and required asset surplus, minOut on each hop, reviewed contract code, bounded freshness and deadline, no send on unknown price/gas/state/policy, duplicate or unresolved nonce. Fail closed on partial reconciliation, clock drift beyond policy, loss cap, ledger persistence failure affecting live decisions or ambiguous receipt. No weakening of safety thresholds to meet trade counts.

## 5. Release decision
Acceptance evidence must include versioned datasets, configuration/hash, commands, results, hardware/provider context, distributions (not averages alone), deviations and rollback drill. Targets in companion acceptance are proposed gates; any changed target requires ADR and approval before test execution. Owner must set USD loss budget, per-transaction fee cap, loan/exposure cap, daily gas cap, freshness budget, permitted contract addresses and release window; unspecified live values disable live. Net profitability and addressable market remain unverified. If replay economics or capture estimate is poor, stop or rescope rather than spend on infrastructure. A positive replay does not grant live approval.

## 6. Codex governance
Resume from the Roadmap cursor and verify HEAD and worktree before changes. Use scoped phase branches, commit and push without PR or merge unless requested. Reference R/AC IDs and evidence. No force pushes, unrelated cleanup, secret disclosure, live configuration mutation, contract deployment or real trade by default. Write failing regression tests before fixes; retain baseline comparisons; run Go unit/race/vet and Foundry suites as applicable, report actual output and any skipped tests. Each phase ends in PASS/FAIL/BLOCKED with exact evidence paths and SHA; never auto-advance through an unmet gate. Documentation changes do not warrant a phase PASS.
