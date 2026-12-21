# TitanArb V2 — Implementation Roadmap

**Version:** 1.1.0 · **Date:** 2026-12-21 · **Status:** Revised development plan. Live authorization pending.
**Repository:** https://github.com/arashdm2020/titanarb-engine · **Audited source:** `eb5b64b139fe84cbb8a1cbdfbbf426cf5e10a478` (master, 2026-09-06).

## Resume here

Next task **P03-B1 only** on feature/v2-p03-replay. Last tested implementation f3ba4f11b546140039781a6f80dad0f895c56597. Fetch the branch including subsequent documentation commits. Confirm ancestry and inspect local changes before editing. [P03-A evidence](docs/v2/evidence/P03-A/REPORT.md). P03-B1 is a prerequisite check, not promotion to historical comparison.

| Implemented scope | SHA prefix | Outstanding evidence |
|---|---|---|
| P00 | 8a10965 | AC00 BLOCKED. Verify redacted effective policy and deployed versions. |
| P01 | 2453e6b | AC01 BLOCKED. Compare pinned fork calldata estimates to receipts and calibrate conservative caps. |
| P02 | 69bae16 | AC02 BLOCKED. Reconcile controlled head-to-decision paths, separate head/state lag, quantify residual and verify durable intent boundary. |
| P03-A | f3ba4f1 | AC03 BLOCKED. One Arbitrum block, 30 receipts, 82 logs, no complete UTC days. Mock portability only. |
| P03-B1 onward | — | Pending. Python calldata parity and two Anvil tests remain skipped. |

## 1. Execution policy
Follow [Master](TITANARB_V2_MASTER_SPEC.md) and [Acceptance](TITANARB_V2_ACCEPTANCE_CRITERIA.md). P00–P12 are sequential promotion gates, not a calendar estimate. P01/P02 and replay harness scaffolding can be developed on isolated branches in parallel after P00 if interfaces are fixed; P03 decision uses corrected economics and traces. The initial replay can use independently pinned remote/fork oracle quotes before local math; repeat after P06–08. Do not waive a gate because a later phase might fix it. Owner decides capital/infrastructure or phase rescope. No software changes have been made by the documentation author.
Branch naming suggestion feature/v2-pNN-<scope>; commit and push scoped milestones and verify remote SHA. No PR or merge unless requested. Tests and evidence under docs/v2/evidence/Pnn/ (large raw data external private storage, manifest/checksum only), ADRs docs/adr/. Establish branch protections/CI with owner approval; never expose keys/log credentials or large sensitive data in Git.

## 2. Phase execution cards
| Phase | Deliverable, tasks and existing integration points | Dependencies / exit |
|---|---|---|
| P00 Baseline / full source audit | Read six docs and prior remediation; inspect current branch diff vs audited SHA, code/tests, contract deployment/codehashes/ABI, dependencies and runtime effective config redacted. Build/test Go and Foundry, record baseline (no real broadcast). Map findings A01–A13 to reproducer, owners and exact call paths. Establish ADRs, benchmark datasets, feature gates and rollback snapshot; no undocumented baseline assumptions. | None → AC00 |
| P01 Economics correctness | New shared typed units/policy/economics boundary compatible with pricing, opportunity, fees, execution, runtimeconfig, optimizer and decision packages. Regression for duplicate fee conversion, raw floors, non-executable best, invalid input and unsafe cost fallbacks. Calibrate route costs from fork fixtures, conservative unknown handling, actual calldata where available; review contract minProfit semantics and update build request math without changing deployment. Compare legacy vs fixed outputs. | P00 → AC01 |
| P02 Decision ledger / traces | Extend existing stage_tracker, metrics, scheduler, rpc, market and Telegram. Stable event schema and trace IDs; per-stage timing incl. overlaps, provider error classes/capability, snapshot age and decision reason including selected/failed/deferred. Add bounded async detailed log + durable live intent boundary, drop/overflow counters, independent shadow observation. Controlled latency/failover interventions in mock/staging, never live write. | P00 + P01 schema → AC02 |
| P03 Historical replay / decision gate | Build independent read-only harness, canonical block/log/prestate data manifest and simulated clock. Use known competitors and reference search, distinguish gross/feasible/net/latency-adjusted/contested. Legacy/fixed economic comparison, provider latency distributions and shadow quote budget separately. Walk-forward validation; evaluate addressable market, A/B/C cost scenarios. If poor/incomplete: BLOCKED, stop/rescope, no purchase. | P01/P02 → AC03 |
| P04 RPC infrastructure | Extend rpc/client existing budgets; declare shared quota grouping, capabilities, class reserve, retry/backoff/circuit and hash-consistency. Add provider head probes and queue metrics, failure injection, safe write retry contract separate (no send here). Live config unchanged. | P03 approved development → AC04 |
| P05 Local state | New journal/checkpoint/snapshot manager with adapters in pools/cache; event decoding, versioned tick state, immutable publication, hash pinning, backfill, reorg rollback, generation-aware dirty ack. Split scheduler evaluation coalescing from ingestion, no loss of subsequent event. Restore/reconcile and drift checker; isolated shadow. | P04 → AC05 |
| P06 Local AMM math | Implement common pure checked integer math and separate verified Uniswap V3/Camelot version adapters; tick/bitmap crossing, protocol fees, exact-in and error parity. Differential fork harness, local cache keys and zero screening RPC. Legacy remote quote remains read-only reference, not silent fallback. | P05 → AC06 |
| P07 Opportunity engine | Canonical route graph, two directions, same-asset allowed funding and 2–4 hops, reverse dependencies, dirty union & bounded fair backlog; marginal screen with conservative proof or ranking-only. Full scan vs incremental parity; dynamic cutoff chosen using benchmark. Promote only shadow. | P06 → AC07 |
| P08 Hybrid sizing | Proven concave class per interval, certified bounds or non-concave deterministic fallback, integer verification, eligibility objective, funding caps and actual typed economics. Test size recovery against oracle; repeat replay P03 with completed search, publish measured optimality gap and timeouts. | P07 → AC08 |
| P09 Execution & contract hardening | Review current FlashArbitrageExecutor and adapters; exact calldata/minOut, balance delta and repayment/profit, callback binding and allowances; consider direct pools only as separately reviewed change. Add pluggable regime-specific ordering strategy and fee caps; nonce/receipt journal, simulation/freshness, kill switch and reserve against losses. Verify actual network ordering from official sources and historical chain sample; no chain writes or deployed change yet. | P08 → AC09 |
| P10 Shadow / fork validation | Integrate same decision engine read-only/no signer, fork only disposable keys. Compare legacy/new against independent reference; verify no RPC for screening, drift/reorg, multi-day observation, failure drills and security review. Document economics/recall, gas error and p50/p95/p99 active stages; no threshold relaxation. | P09 → AC10 |
| CP Operations panel | Complete CP00–CP07 below after AC10. | AC10 → CP07 |
| P11 Controlled mainnet release | Explicit owner authorization after P10; deployment plan, exact audited code hash, reviewed signer & allowlists, caps and rollback tested, canary before expansion. Start disabled, owner enables after preflight; trade only warranted by gates. Stop if caps/unknowns/reorg/critical telemetry, reconcile receipts and actual PnL. | AC10 + CP07 + explicit owner approval → AC11 |
| P12 Conditional expansion | Nitro or feed only if latency/cost benefit validated, otherwise retain A; add vetted venue/funding adapter one per PR, reset affected regression/fork/observation gates. No long-tail auto-execution, cross-chain or residual inventory without separate spec/security policy. | P11 evidence + owner approval → AC12 |

## 3. Replay implementation protocol
Data manifest: chain, canonical hash range, timestamps/regime, event order and missing blocks, provider capabilities/retention, ABI/deployment/code hash, pricing/funding/gas sources, competitor transaction pre-state (tx index), latency trace distributions, dataset hash and train/validation/test ranges. At least multi-day complete windows; specify sampling and excluded data, no cherry-picking. Historical data must not be sent to a live signer. Reference solver restricted to state known at N; independently compute all eligible routes on reference universe and bounded amount domain (report unknown completeness), exact quotes and fee policy. Future state allowed only in isolated outcome evaluator for N+k re-simulation and competitor conflicts. Same-block competitor comparison uses transaction pre-state, not post-block state; emulate order and gas, validate actual receipts. Avoid converting future token prices or fee regime into previous decisions. Time-aligned walk-forward analysis with uncertainty; no guaranteed capture. Model ordering regime boundaries from official policy activation and chain observations (source documents, retrieval date, evidence); pre/post distinct. Historical logs without time/commit must not mix with pinned replay.
Report four tiers: theoretical swap/funding (before execution costs); positive conservative executable-at-N after fees; latency-adjusted executable at simulated arrival; competitive outcomes under calibrated probability model. Report absolute count, notional, net USD distributions, recall/precision, missed profit (not account revenue), reason attribution, latency, confidence interval and coverage limitation per tier. Compare reference, legacy and V2 at same snapshot, universe, config and policy; separately vary universe/size/fees to isolate effects. Validate known landed arbs before using reference as oracle. Unknown results not zeros.
 
## 4. Benchmark plan
Record Go version, hardware CPU/memory, OS, commit, test flags, worker caps, provider tier/limits, chain head/state and workload. Use go test -bench -benchmem, pprof (CPU/alloc/mutex), trace, fixed RNG seeds, warm/cold runs, repeated trials and p50/p95/p99. Separate compute from IO. Benchmark 35 pools/256 routes baseline, 10x/100x synthetic graph stress with clearly labeled synthetic inputs and real historical distributions; worst-case ticks, bursts, reorg, stalled provider and overload. Throughput counts completed quotes/decisions, not attempted/cached head updates; record allocations and GC. Define deadline budget from measured block/round cadence and safety buffer, report miss/drop rates and backlog age. Experiment A/B without production sends: network mock latency, provider pinning, omit quotes, concurrency sweeps, injected failure/rate limit; controlled same-input replay isolates lag causes. Report critical-path spans, not sum concurrent spans; classify residual.

## 5. Codex handoff template
For each phase, provide Codex:
- Exact approved base commit and phase ID, R/AC/A IDs, permitted files/modules, prohibitions, feature flags, acceptance command/data and baseline evidence.
- Require inspect before edit, write reproducible failing tests, minimal implementation, complete unit/fork/race tests as appropriate and analyze diff for safety regressions. Use no secret prints; no real funds/transactions.
- Return branch and SHA, changed-file manifest, test commands/output, benchmarks raw numbers with provenance, evidence links, deviations, unresolved risks, rollback and status PASS/FAIL/BLOCKED. Request review; no automatic phase promotion.
- If command/tool unavailable, report what failed; do not mark PASS or substitute synthetic output as production evidence.
Use the resume section above and the latest verified phase report. Stop at each assigned boundary. Update the resume pointer and open blockers in the same milestone. A later model must be able to reproduce evidence without chat history.

## 6. P03 work orders · R-05 / AC03

Each row is a separate assignment. Use docs/v2/evidence/<work-order>/REPORT.md and a small checksum manifest. Preserve raw evidence outside Git in durable storage. Recheck availability of the temporary P03-A dataset before reuse. No paid resources without approval.

| Order | Work and required output | Stop condition |
|---|---|---|
| P03-A | Existing go/cmd/replay and go/internal/replay implement capture, checksums, resume, causal clock and bounded reference fixtures. Retain tests for two chain configurations. | Preserve tested baseline. No repeat audit. |
| P03-B1 | Probe configured read-only endpoints within explicit call/time budgets. Verify chain, block 250000000 and manifest hash. Compare WETH decimals at recent and historical heights using number, hash and EIP-1898 requireCanonical. Check a changing pool value against an independent pinned reference or proof. Test receipts, logs, retention for the intended window and transaction pre-state capability. Record redacted capability matrix, exact errors, quota and storage estimates. | Distinguish pruned state, unsupported parameters and transient limits. Numeric reads are diagnostic only. Require verified canonical reads and a feasible pre-state method before B2. If unavailable, report the exact missing capability and stop. |
| P03-B2 | Predeclare UTC window, universe, competitor sampling, splits, exclusions and request limits. Capture contiguous canonical data with verified economic inputs and versioned manifests. Test interrupted resume, missing blocks, reorg and checksum corruption. | Verify ≥3 complete UTC days (T), gaps, coverage, cost and reproducible offline checksums. No synthetic gap filling. |
| P03-B3 | Reconstruct sampled landed swaps at transaction index from verified parent state plus preceding transitions or an equivalent verified trace. Include chain-specific system effects. Compare exact balances, fees and receipt deltas. | Document supported sample denominator and exclusions. Fail unexplained mismatches. Block-end snapshots cannot replace pre-state. |
| P03-C1 | Freeze matching, deduplication and amount rules. Run independent bounded reference, legacy and corrected economics on identical inputs. Enforce causal isolation. Apply sections 3–4 and AC metric contract. | Report walk-forward coverage, precision, recall, missed net and unknowns by tier. Verify no future access. |
| P03-C2 | Measure opportunity survival by block and observed event time. Link P02 latency distributions, ordering regimes and competitor concentration to arrival scenarios. Separate landed activity from unobservable failed attempts. | Report censoring, uncertainty, sample counts and timing resolution. No millisecond inference from block-only data. Label two regimes only where evidenced. |
| P03-D | Compare Arbitrum to Base first when equivalent data exists. Screen BSC, Optimism and Polygon only as supported. Normalize USD costs, window, size, coverage, ordering and competition. Reuse the same core with separate adapters. | Produce a comparable network table or explicit unavailable rows. No forced ranking, network activation or additional mandatory chain for AC03. |
| P03-E | Evaluate A/B/C cost scenarios. Use disjoint success, paid failure, no-fill and unresolved outcomes. Weight net outcome values by calibrated probabilities, subtract incremental overhead once. Show uncertainty bounds, break-even, sensitivity and held-out results. | Unknown probabilities require scenarios, never invented point estimates. Record owner GO, NO-GO or BLOCKED in decision ADR. No P04 without GO and sequential gate evidence. |

## 7. Integration sequence after economic review

Apply these work orders together with section 2 and the corresponding AC row. Exit requires reproducible evidence at the tested SHA. A local milestone never overrides an unmet gate.

- P04 (R-06) Measure cold and warm P01 request amplification against P02 fixtures. Scope coalescing by chain, canonical hash and identical call semantics. Enforce shared quotas and run the complete AC04 fault matrix.
- P05 (R-07) Partition journals and dirty generations by chain and deployment. Verify restart recovery, immutable snapshot publication, quarantine and continuous reference comparison per AC05.
- P06 (R-08) Pin each protocol version and differential oracle. Test ticks, dynamic fees and exact revert parity under AC06. Repeat P03 reference comparison and prove zero remote calls for ready local screening.
- P07 (R-09) Rank work by measured opportunity frequency, competition, survival and compute cost. Reserve exploration capacity, bound starvation and compare eligible sets against full scan. Ranking cannot silently prune.
- P08 (R-10) Compare feasible net and expected-value sizing against independent integer references. Retain hard profit and safety floors. Keep uncalibrated EV in analysis only. Rerun P03 including recall and sizing gaps.
- P09 (R-11/12) Revalidate ordering findings before execution design. Test exact call simulation, nonce durability, unknown sends, loss reservations, adversarial fork cases and independent review. No live signing.
- P10 (R-13) Run independent shadow with signer absent. Measure throughput, CPU, allocations, GC, queue tails, cost per completed evaluation and failure recovery. Complete AC10 before UI.
- P11 (R-13) Revalidate integrated panel and engine after CP07. Repeat affected gates. Only separately authorized capped canary with exact versions and rollback. Reconcile all outcomes before expansion.
- P12 (R-14) Evaluate one change at a time against the baseline. Require independent chain qualification, affected gate reruns and separate approval for spending or activation.

## 8. Control plane after AC10 only

Keep the engine independent of panel availability. No UI work during P03–P10. No signer or private key in the panel. Validate each stage before the next.

| ID | Scope | Required proof |
|---|---|---|
| CP00 | Inventory existing controls, define API schemas, permissions, threat model and failure behavior. | Versioned contract tests and ownership matrix. |
| CP01 | Authenticated Go API, least privilege, MFA for sensitive operations, audit and atomic config versions. | Reject unauthorized, invalid, stale and partial changes. Verify rollback. |
| CP02 | Read-only telemetry, decision ledger, receipts and health. | Reconcile displayed totals with P02, show stale and dropped data. |
| CP03 | Chain, RPC, DEX and deployment registry. | Reject mismatched identity and unsupported adapters. Verify isolated shadow switch. |
| CP04 | Strategy, funding, risk caps and emergency stop. | Enforce engine-side limits, durable stop across restart and audited recovery. No implicit live enablement. |
| CP05 | Replay job management and comparable reports. | Reproduce dataset hashes, cancel jobs safely and isolate resource budgets. |
| CP06 | Independent security checks on permissions, sessions, MFA, secret redaction and audit integrity. | Negative permission tests, incident drills and remediation evidence. |
| CP07 | Integrated shadow acceptance, panel outage, rollback and operational handoff. | Demonstrate engine independence, fail-closed writes and zero broadcasts. Record review before P11. |
