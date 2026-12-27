# TitanArb V2 — Architecture

**Version:** 1.0.0 · **Date:** 2026-12-20 · **Status:** proposed normative baseline for owner review; implementation and live authorization pending.
**Repository:** https://github.com/arashdm2020/titanarb-engine · **Audited source:** `eb5b64b139fe84cbb8a1cbdfbbf426cf5e10a478` (master, 2026-09-06).

> **2026-12-27 — MIAP-01:** [MIAP-01 — Market Independence & Architectural Portability Specification](TITANARB_V2_MARKET_INDEPENDENCE_SPEC.md) adds versioned registries, isolated chain runtimes, protocol/funding capability boundaries, bounded dynamic route policy and economic orchestration. The topology below is retained as the reference implementation within each runtime; fixed 2–4-hop and lender-specific identity descriptions are reference-profile constraints to be generalized under M03, within verified execution capabilities. Preserve the modular Go monolith, deterministic math, bounded resources and all safety invariants. This amendment is not permission to activate another production chain.

## 1. Target topology
```mermaid
flowchart TD
 A[Commercial RPC ingestion A] --> S[Canonical versioned state]
 B[Nitro node B conditional] --> S
 C[Feed C tentative signals] --> S
 S --> Q[Local AMM adapters]
 S --> G[Route graph and dependency index]
 Q --> G
 G --> O[Hybrid sizing]
 O --> E[Typed economics and risk]
 E --> V[Pinned verification and simulation]
 V --> X[Ordering adapter and nonce journal]
 X --> Z[Atomic executor and receipt reconciliation]
 S --> L[Trace / decision ledger / replay]
 G --> L
 O --> L
 E --> L
 V --> L
 X --> L
```
Deploy as a Go modular monolith initially: bounded goroutines and immutable snapshots, not distributed microservices in the hot path. Separate replay/analytics processes; no analytics outage should stall state ingestion. Critical live audit records must be durable before send. PostgreSQL or embedded WAL for durable operational data; append-only compressed files/Parquet for replay, optional ClickHouse only after measured volume/query need. Prometheus, OpenTelemetry and Grafana; Telegram for authenticated operations summaries, not authoritative state. Do not introduce Kafka/Redis solely for architectural style.

## 2. Logical package boundaries (proposed, reconcile with existing tree in P00)
| Component | Input → output | Authority |
|---|---|---|
| ingestion | head/log streams + pinned fetch → ordered journal | never sign |
| state | journal + snapshot → SnapshotRef / immutable PoolState | single canonical writer |
| amm | SnapshotRef + pool direction + raw amount → QuoteResult | pure, no RPC |
| search | snapshot + universe/policy → candidates with dependency versions | no execution |
| optimizer | candidate + funding bounds + economics snapshot → evaluated sizes | no dispatch |
| economics | typed values + cost/policy → net, floor, reason | no IO in pure calculation |
| execution | validated immutable candidate → plan/simulation/outcome | separate live capability |
| submission | approved plan → durable nonce/tx state | only live sender |
| replay | recorded inputs + simulated clock → decisions/report | never access live signer |
Reuse existing packages under go/internal where practical; interface names below are behavioral contracts, not claimed existing types.

## 3. State and ingestion (R-06/07)
SnapshotRef = (chainID, number, blockHash, parentHash, observedAt, appliedAt, completeness, universeVersion). PoolKey = chainID + pool address + protocol + verified deployment/code version. Token = chainID,address,decimals. Store sqrtPriceX96, current tick, active liquidity, initialized tick bitmap, liquidity gross/net, fee parameters and protocol-specific state. Bootstrap pinned to a canonical checkpoint including all initialized ticks required for supported size bounds; metadata/code verification and state coverage manifest. Block-hash reads where supported (EIP-1898); otherwise number pin plus hash checks before/after and provider capability proof. If unsupported or inconsistent, mark snapshot incomplete, quarantine and recover; never combine unverified state across heights.
Apply ordered canonical logs by block/tx/log index; dedup by block hash + tx hash + log index. Swap logs can supply post-swap price/liquidity/tick; Mint/Burn and protocol-specific fee/config changes update tick structures. Events alone may not reconstruct every state field; each adapter defines authoritative state transitions, and unsupported transitions force re-fetch. Feed events are tentative; confirm against standard chain state; no same-block future information. WAL/journal with snapshot and checksum; commit only contiguous complete range; on parent mismatch roll back to common ancestor (including invalidation/policy dependency versions), replay canonical branch; deep/unknown reorg triggers resnapshot, no trade. Reconcile periodic pinned full samples plus rotating tick checks. Recover gaps before advancing watermarks. Distinguish observed, scanned and state-applied heads, not just cycle lag.
Dirty state keyed by pool with latest mutation generation/block/hash; acknowledge only the generation actually incorporated, retain later writes; coalesce evaluation triggers but never ingestion. Bound pending work by stable snapshot and backpressure; on overflow mark not-ready, rebuild; no silent drops. State publisher atomic, readers immutable/ref-counted; avoid mutable big.Int aliasing; canceled readers release snapshot. Staleness tracked per dependency and canonical state watermark; unchanged pool data valid if contiguous proof of no mutation.

## 4. RPC plane (R-06)
Preserve existing managed budgets and WSS/HTTP separation; extend per-provider capability registry (archive, block-hash reads, simulation, limits), per-account shared CU/RPS + method weights, per-endpoint and global budgets, bounded queues, deadlines and cancellation. Prioritize gap repair and imminent simulation over discovery/replay; avoid starving synchronization; reserve budgets. Dedup identical idempotent reads by chain, block hash, method and normalized params; no naive dedup latest or writes. Retry only transient idempotent reads within deadline/token budget, jitter, Retry-After, scoped circuit breaker closed/open/half-open with bounded probes; no retry storm or repeated endpoint flapping. Failover accepts same canonical block only; log reason, attempts, provider lag, HTTP/WSS transport and queue delay. Shared account affinity must be operator-declared; validate rather than assume endpoint names imply different quota. Submission transport is separate: on uncertain outcome query tx hash/nonce and reconcile before retry, never rotate nonce blindly.
A commercial RPC is first release; B dedicated Nitro reduces external dependency, adds disk/sync/upgrades/on-call; C standard feed or paid Fast Feed plus independently validated state processing adds complexity and cost. Fast Feed is an early ordered/executed signal, not authoritative state, private mempool access, guaranteed inclusion or replay (official docs linked below). Justify B/C with measured improvement and cost model, not theoretical latency alone.

## 5. Quote and discovery (R-08/09/10)
Exact-in adapter returns raw output, actual fee, tick crossings, terminal simulated pool state, coverage flag and error. Port V3 TickMath, SqrtPriceMath, FullMath, SwapMath, bitmap traversal, signed tick division, liquidity deltas, fee and rounding semantics including EVM overflow/revert behavior; verify Camelot implementation/fee/plugin version, separate adapter when semantics differ. No fallback to approximate spot price for execution. Repeated pool requires mutated route-local state, not independent pre-state quote; initial release excludes repeated pools until independently supported. Unsupported fee-on-transfer, rebase or malicious token classes fail closed. Local screening no RPC; remote Quoter sampled for differential validation and final shortlisted verification (not per candidate). Cache by snapshot + route/pool direction + amount + math version; invalidate on state/policy changes.
Canonical route key hash includes chain, ordered token addresses, ordered pool addresses, DEX versions, fee/direction and funding provider; dedupe aliases, distinguish reversed directions. Enumerate constrained closed cycles 2–4 hops, funding feasibility; do not equate available graph cycles with executable routes. Reverse index pool→routes and token/risk/funding/gas dependencies. Update O(sum of degrees of dirty dependencies); global gas/price/policy changes may invalidate all affected routes. Marginal log screen may rank, but rejection requires exact rational or conservative interval certificate for applicable classes; no floating-point false-negative at boundary. Bounded queue with starvation age, exploration and fairness per asset; mark budget-deferred candidates. Full scan primary for small sets if benchmark fits deadline, incremental otherwise, periodic independent full scan compares sets and PnL on exact snapshot. Full scan is oracle only within enumerated universe/sizing and data completeness. Scale through constrained enumeration and reusable prefixes, not unbounded memory. Optimizer per Economic Model.
 
## 6. Execution and operations (R-11/12/13)
Build immutable plan binding snapshot, route, amounts, deadlines, minOut, funding terms, policy hash, exact calldata and cost cap. Fail early for stale state, unsupported token/adapter, risk cap; simulate same transaction sender/value/calldata at pinned fresh state and verify output/balance deltas where possible; refresh/re-simulate on dependency change; check canonical freshness immediately before sign and send. Use actual route gas components and conservative bounds; simulation success is not inclusion guarantee. Single nonce writer per account/chain, persist intent and signed tx hash before send, lifecycle PREPARED → SIGNED → SUBMITTED/UNKNOWN → INCLUDED/REVERTED → CONFIRMED or REORGED; bound replacement policy, fee caps, reconcile receipt and balance; do not log signed payload or credentials. Signing capability inaccessible to shadow/replay. Monitor fee burn including reverts, enforce atomic reservation of daily loss allowance before signing; recover unresolved reservation on restart. Kill switch and safe rollback to read-only; never revert to buggy live economics.
Ordering adapter: verify chain regime and version, effective tip and gas accounting, direct/authorized submission endpoint, win/loss model and actual receipt; no fixed-fraction bidding without calibrated data. No claim that PGA guarantees a win. Official docs verified 2026-12-20: [PGA](https://developer.arbitrum.io/how-arbitrum-works/priority-gas-auction/pga), [Fast Feed](https://developer.arbitrum.io/how-arbitrum-works/priority-gas-auction/fast-feed), [gas estimation](https://docs.arbitrum.io/arbitrum-essentials/how-to-estimate-gas). Replay regime activation boundary still must be recorded from primary governance/network evidence; no live probe authorized here.

## 7. Observability and ADR decisions (R-04/05/14)
Trace block hash/decision ID, monotonic durations and UTC timestamps. Track each provider first head, enqueue/dispatch/first/last byte, state apply, quote, optimizer, sim and send; critical path overlaps not additive naive sums. Ledger records canonical route/size, stage/reason, dependency versions, raw typed and normalized slack, latency, confidence and outcome; record counts of deferrals/drop and batch membership, no secret or high-cardinality metric labels. Persist detailed traces with retention policy; aggregate metrics by bounded dimensions. Report empty vs active cycle latency separately; attempted vs completed economics vs valid quote, route count and unique coverage. ADR-001 economics first; ADR-002 pluggable A/B/C; ADR-003 local math + pinned state; ADR-004 hybrid optimizer; ADR-005 hybrid route invalidation; ADR-006 causal replay gates; ADR-007 ordering adapter; ADR-008 preserve atomic execution boundary. Capture rejected alternatives, rationale, risks, measured evidence and status in individual docs/adr files in P00. No ADR changes economic semantics or safety without owner approval.
