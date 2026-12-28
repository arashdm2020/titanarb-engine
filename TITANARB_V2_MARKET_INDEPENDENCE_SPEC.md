# TitanArb V2 — Market Independence & Architectural Portability Specification

**Amendment:** MIAP-01 · **Version:** 1.0.0 · **Date:** 2026-12-27 (Asia/Tehran)  
**Status:** Owner-directed architectural amendment; implementation pending separate phase assignment; no live authority.  
**Repository:** `arashdm2020/titanarb-engine`  
**Engineering baseline:** `1a864c1d2779d200014883b64993d7f0c394ae3d` on `feature/v2-p03-replay`  
**Amendment branch:** `feature/v2-modular-architecture`  
**Owner:** Arash Dolati Mehr

## 1. Decision record and document authority

On 2026-12-27, after the P09 offline implementation, audit remediation and daemon integration checkpoint, the owner directed that TitanArb become a market-independent, data-driven, policy-driven arbitrage engine before production qualification. The reason is operational and strategic portability: loss of a blockchain, venue, RPC, asset or lender must not render the entire engine unusable. The current Arbitrum reference implementation is valuable and must be retained; its historical assumptions must not become permanent core constraints.

This is a controlled **architecture amendment**, not a rewrite or a restart of P05–P09. Retain their algorithms, typed integer economics, immutable state, dependency-aware discovery, bounded optimizer, execution safeguards and all existing regression baselines. Refactor only interfaces, integration, data representations and qualified adapters that prevent portability. Do not equate package modularity with independently demonstrated market portability.

Read with the following authoritative documents:

- [Master Specification](TITANARB_V2_MASTER_SPEC.md)
- [Architecture](TITANARB_V2_ARCHITECTURE.md)
- [Economic Model](TITANARB_V2_ECONOMIC_MODEL.md)
- [Implementation Roadmap](TITANARB_V2_IMPLEMENTATION_ROADMAP.md)
- [Acceptance Criteria](TITANARB_V2_ACCEPTANCE_CRITERIA.md)
- [P09 offline report](docs/v2/evidence/P09/REPORT.md)
- [Audit remediation ledger](docs/v2/evidence/AUDIT_REMEDIATION/LEDGER.md) and [validation](docs/v2/evidence/AUDIT_REMEDIATION/VALIDATION.md)
- [P09 final integration report](docs/v2/evidence/P09-FINAL/REPORT.md)

### 1.1 Explicitly amended scope

| Prior requirement / assumption | Amendment and reason |
|---|---|
| Master §2: one active EVM network; no simultaneous multi-chain execution | Support multiple isolated EVM runtimes and selection among them. Concurrent read-only observation is required; concurrent live execution is only a future separately qualified capability, never authorized by this amendment. No cross-chain atomicity, bridges or inventory transfers are implied. |
| Initial Arbitrum / Aave / Uniswap / Camelot / USDC-WETH-ARB-USDT reference scope | Preserve as a regression/reference profile, not a global whitelist or permanent dependency. Support additional qualified instances of existing mechanics through data; new mechanics require reviewed adapters and evidence. |
| Architecture route enumeration fixed at 2–4 hops, funding provider embedded in route identity | Keep the reference profile unchanged; introduce independently identified, policy-bounded routes and funding alternatives. Physical route discovery is separated from funding choice. Changes to execution capabilities require versioned ABI, contract review and qualification. |
| Economic Model USD policy numeraire and configured floor | Keep typed raw amounts, conservative conversions, correct integer rounding, and old approved policy as regression/compatibility profile. Make valuation and economic decision policies explicit, currency-independent and data-driven; no hardcoded USD profit minimum or compulsory operator-entered minimum dollar profit in the target model. A derived threshold must remain conservative, auditable and fail closed. No legacy safety threshold may be silently weakened. |
| Roadmap P09 -> qualification -> P10 | Insert M01–M04 before remaining AC09 production qualification and P10. Existing AC00–AC12 obligations and AC03 evidence rules are not waived. |
| Roadmap §8 CP00–CP07 / UI after AC10 | Keep UI/panel work after AC10. M01–M04 may implement headless configuration, authenticated control interfaces, policy validation and operator safety primitives necessary for the engine itself; do not build a UI or move CP acceptance forward. |
| R-14 future funding/venue additions | Design extension contracts and prove portability now; production activation of any additional market, strategy, venue or funding model remains evidence- and owner-gated. |

For the specific scope contradictions listed here, this dated amendment controls the new architecture direction. The original documents continue to control all unamended requirements, accounting invariants and acceptance criteria. Any additional contradiction or material departure requires a recorded ADR and owner decision; never silently reinterpret a safety gate.

### 1.2 Baseline and evidence boundary

P09 offline and daemon observation/planning wiring are implemented. At the reported audit checkpoint, 10 of 12 A–L findings were CLOSED within offline scope; I and K and independent contract review remain FIXED_UNVERIFIED. P09-FINAL reported Go build/unit/race/vet PASS, Foundry 42 PASS, 2 skipped (missing network fork prerequisites), and zero live RPC/expenditure. Default V2 lacks qualified economics, deployment, signer, submission and recovery authorities. AC09 and other unresolved gates remain BLOCKED; P10 is NOT STARTED. These are inherited evidence claims, not a new test run or proof of profitability.

## 2. Source-grounded architecture gap register

All paths and line references refer to the engineering baseline. Reconfirm them at phase entry.

| ID | Confirmed gap | Source | Phase |
|---|---|---|---|
| MI-G01 | Exact chain ID validation rejects non-Arbitrum configuration and startup; Nitro receipt format chosen directly in daemon | [config.go:421–438](go/internal/config/config.go#L421-L438), [main.go:116–125](go/cmd/titanarb/main.go#L116-L125), [v2_daemon.go:69–116](go/cmd/titanarb/v2_daemon.go#L69-L116) | M01 |
| MI-G02 | Managed RPC/WSS failover exists, but environment schema has fixed provider-name slots and startup composition; no arbitrary hot-reload demonstrated | [config.go:294–359](go/internal/config/config.go#L294-L359), [main.go:1294–1350](go/cmd/titanarb/main.go#L1294-L1350), [websocket/client.go](go/internal/websocket/client.go) | M01 |
| MI-G03 | Asset lists already configurable; market schema binds named Aave/Uniswap/Camelot fields and base-asset compatibility fallback; loader does not populate independent MarketAssetNames | [config.go:62–212](go/internal/config/config.go#L62-L212), [arbitrum.json](config/arbitrum.json) | M02 |
| MI-G04 | Venue handling closed around two DEX labels in discovery, topology, state, planning and encoding; one address per named adapter | [pools.go](go/internal/pools/pools.go), [topology.go:138–139](go/internal/routes/topology.go#L138-L139), [v2_daemon.go:185–221](go/cmd/titanarb/v2_daemon.go#L185-L221), [runtimev2/engine.go:303–320](go/internal/runtimev2/engine.go#L303-L320) | M02/M03 |
| MI-G05 | Algebra math exists, but RPC tick acquisition excludes non-Uniswap V3, default Camelot deployment is unqualified and sizing has V3-specific requirements. Do not claim active Camelot parity or infer math from brand | [canonical_source.go:128–145](go/internal/market/canonical_source.go#L128-L145), [incremental_economics.go:104–124](go/internal/market/incremental_economics.go#L104-L124), [sizing.go:274–298](go/internal/market/sizing.go#L274-L298), [quotes/algebra.go](go/internal/quotes/algebra.go) | M02/M03 |
| MI-G06 | Real graph-based discovery exists; fixed four-edge storage, policy bounds and Aave-specific candidate ID remain structural | [topology.go:224–236](go/internal/routes/topology.go#L224-L236), [topology.go:279–284](go/internal/routes/topology.go#L279-L284), [topology.go:425–447](go/internal/routes/topology.go#L425-L447) | M03 |
| MI-G07 | Funding evidence and plan explicitly Aave-specific; contract holds immutable AAVE_POOL and MIN/MAX_HOPS constants despite generic swap adapter interface | [sizing.go:199–210](go/internal/market/sizing.go#L199-L210), [lifecycle.go](go/internal/execution/lifecycle.go), [FlashArbitrageExecutor.sol:43–70](contracts/FlashArbitrageExecutor.sol#L43-L70) | M03 |
| MI-G08 | One daemon context, static budgets/refresh settings, no default qualified economic source or recovery session; no global market allocator | [v2_daemon.go:199–221](go/cmd/titanarb/v2_daemon.go#L199-L221), [v2_daemon.go:248–298](go/cmd/titanarb/v2_daemon.go#L248-L298), [P09-FINAL](docs/v2/evidence/P09-FINAL/REPORT.md) | M01/M04 |

Hardcoding is only one part of the problem. Distinguish legitimate protocol math, cryptographic constants and physical safety bounds from configurable deployment metadata, market membership, budgets and policy. Do not indiscriminately externalize invariants or turn executable code into arbitrary user configuration.

## 3. Target architecture and normative requirements

Use the existing Go modular monolith, dependency injection, bounded goroutines, immutable snapshots and local integer arithmetic. No forced language/framework migration, Kafka/Redis introduction or generalized microservice split. A supervisor owns isolated RuntimeContext instances; registries are versioned data; typed adapter capabilities define mechanics; the shared core evaluates supported opportunities; a policy allocator chooses eligible work. UI is not an authority and must not be needed for startup, observation or safety.

```mermaid
flowchart TD
 R[Versioned registry and policy store] --> S[Multi-chain supervisor]
 S --> A[Runtime: reference Arbitrum]
 S --> B[Runtime: another supported EVM chain]
 A --> C[Canonical state + local math + routing + sizing]
 B --> D[Canonical state + local math + routing + sizing]
 C --> E[Comparable economic evidence and opportunity allocator]
 D --> E
 E --> F[Qualified chain-scoped execution and recovery]
 R --> G[Headless operator access and audit]
 G --> S
```

| ID | SHALL requirement | Owner |
|---|---|---|
| MI-01 | Use explicit verified chain profiles; isolate chain, genesis/identity, head, finality, receipt encoding, gas/ordering models, providers, caches, routes, policies, journals and metrics. No globally mutable chain ID. | M01 |
| MI-02 | Arbitrary bounded RPC/WSS provider lists per chain, capability and quota groups; provider add/remove/disable and validated reload without global restart for supported changes; health, latency, block lag, cost and canonical identity checked. | M01 |
| MI-03 | Strict schema-versioned configuration with immutable effective revisions, validated references, staged activation, atomic swap, diff/audit, restart classification and rollback. Unknown types/fields or unverified data must not silently activate. | M01/M04 |
| MI-04 | Asset identity is chain ID plus address (distinct native representation); symbol/decimals are metadata. Separate observe, route, funding, settlement and execution eligibility; verified behavior, decimals, liquidity and valuation. | M02 |
| MI-05 | Register protocol model/version separately from DEX brand and deployment ID. Adapter contracts cover discovery, state schema, event decoding, exact quote, evidence/capabilities and calldata construction. No arbitrary unreviewed code loading. | M02/M03 |
| MI-06 | Pool identities and eligibility are versioned; support pinned discovery, explicit gaps, stale/unavailable state, bounded intake, event-driven/incremental refresh, and reference full-scan parity. | M02 |
| MI-07 | Search graph-based same-chain opportunities using configured strategies, bounds and resource policies; support multiple hop depths within verified execution capabilities, not a fixed triangle; preserve complete vs deferred semantics. | M03 |
| MI-08 | Model funding independently: enumerate approved models/sources, asset-specific availability, fee rounding, caps and expiry; compare alternatives on identical state. Identify route independently of funding and bind candidate/plan to exact source, model and evidence. | M03 |
| MI-09 | Execution capabilities and contract deployments are explicit, versioned and verified per chain. No arbitrary destination/calldata, untrusted adapters, unsupported hop depth or lender callback. Keep exact simulation and final validation. | M03 |
| MI-10 | Autonomous typed economic evaluation with canonical inputs, conservative costs, uncertainty and risk-adjusted opportunity value. Policy determines required surplus; denomination and presentation cannot determine eligibility merely by currency name. | M03/M04 |
| MI-11 | Configurable economic/risk/fee/scheduling parameters within tested safety envelopes; every revision affects only permitted scope, invalidates dependent stale plans and is audit logged. No operator- or UI-supplied arbitrary profit command. | M04 |
| MI-12 | Concurrent isolated observation workers and global budget/opportunity allocator. Fault of one chain/venue/provider must not terminate other healthy runtimes. No forced trade and no unqualified fallback. | M04 |
| MI-13 | Least-privilege operator access, separated responsibilities, secret references and independent authorization; emergency stop works without dashboard or market data. | M01/M04 |
| MI-14 | Every exclusion/defer/missing capability, budget drop, policy change, adapter decision and actual outcome explainable by versioned trace; no secrets or signed bytes in reports. | All |
| MI-15 | Prove extensibility through same-binary configuration-only changes and independent regression/negative controls; do not use new interfaces alone as completion evidence. | All |

## 4. Registry and configuration contract

Names below are logical concepts, not mandatory new packages. Reuse existing packages and migrate the reference profile rather than maintaining two conflicting configurations.

| Registry | Required data |
|---|---|
| Chains | Chain ID, verified identity, native asset/decimals, state/event/receipt/finality model, gas data fee/ordering model capability, enabled modes, deadlines, local state/journal namespace |
| RPC / feeds | Secret references, HTTP/WSS endpoints, capability flags (archive, pinned call, logs/receipts), quota/account group, request/item/burst caps, cost class, priority, lag limits, retry/timeout, health status |
| Assets | Chain/address, symbol/decimals, verified token behavior, price sources/age/uncertainty, roles, allowed modes, risk profile/caps |
| Protocol models / deployments | Model ID/version and reference hash, deployment and factory/router/quoter/executor adapter addresses with identity evidence, ABI compatibility, fee/curve semantics, enabled capabilities |
| Pools / universe | Chain, deployment, pool address, token identities, immutable characteristics, liquidity/state readiness, eligibility, admission provenance, observation vs execution scope |
| Funding | Chain/asset, provider/model ID, reserve/flash mechanism, fees and rounding, liquidity/borrow cap and proof, expiry, callback/repayment and executor constraints |
| Strategies / routes | Strategy ID, permitted domains/edges, direction, policy-bounded min/max hop length, candidate/work/memory budgets, search/refresh limits, supported execution capability |
| Economics | Versioned cost and valuation model, source/age/uncertainty, inclusion/revert cost, funding fees, gas/native valuation, quote/size constraints, conservative profitability policy |
| Risk | Per-chain/asset/funding/venue and aggregate exposure, max borrow/loss/gas, slippage/impact, unresolved-intent ceilings, failures, cooldown, reorg/freshness policy, hard-envelope bounds |
| Execution / recovery | Chain-specific executor identity/version, allowlists, simulation/ordering constraints, signer reference (never key material), authorization state, deadline, confirmations, receipt and reconciliation policies |
| Scheduling / safety | Worker concurrency, search/quote/time/RPC/compute/memory budgets, priority/fairness, backoff, quarantine, circuit breakers, global and scoped stop, manual review and recovery policy |

Actual values must be sourced, validated, bounded and approved where required. No default mainnet addresses invented; no auto-enablement on learning a new token/pool; no UI dependence. Chain profiles should permit different supported network instances of the same adapter model without recompiling the core. New executable mechanics require real code and review.

### 4.1 Configuration change lifecycle

`PROPOSED -> VALIDATED -> STAGED -> ACTIVE -> SUPERSEDED` or `REJECTED`. Record actor, timestamp, reason, revision hash, schema, scope, diff, evidence and previous revision. Parse strictly; validate cross-references, address/chain identity, units, conflicts and resource limits. Classify changes as hot-safe, scoped worker restart, or migration/qualification required. For a hot-safe change, publish one immutable effective revision atomically, never mutate an in-flight proof. Reject invalid edits and retain last valid safe state. Changes to deployment, token, quote/funding, gas, route, policy or authorization dependencies invalidate incompatible plans and evaluation identities before signing/submission. Provider replacement must verify identity and pinning before use; preserve in-flight recovery and reservations. Scope changes drain/quarantine affected runtimes without stopping unrelated workers. Journal migration must be explicit, crash-safe and reversible; never drop unresolved nonces or exposure. Rollback restores a known safe revision, not stale execution authority.

### 4.2 Access and control

Implement a minimal headless control boundary (local authenticated CLI or service interface, matched to existing code) during M01–M04. The existing CP/UI work remains after AC10. Do not expose an unauthenticated remote admin API, browser signer or route secrets through Telegram/UI. Default local, read-only and disabled execution; enable remote control only after separate security approval.

| Role | Allowed | Explicitly forbidden |
|---|---|---|
| Viewer / auditor | Redacted registry, effective policy, health, traces, qualification and evidence | Writes, secret retrieval, signing |
| Operator | Pause/stop, scoped observation controls, recovery review and supported safe configuration actions under policy | Unlimited risk changes, execution bypass, direct key access |
| Configuration maintainer | Propose schema-validated revisions, stage and review diffs | Self-grant execution authority, unapproved deployment/secret changes |
| Risk / release approver (owner or authorized delegate) | Approve bounded risk revisions, qualified scope and separately authorized release/rollback | Override cryptographic or accounting invariants |
| Execution service | Least-privilege qualified execution capability only for the effective authorized scope | Administrative policy changes; arbitrary transaction signing |
| Recovery service | Read/reconcile exact persisted identities, preserve reservations, report unknown outcomes | Invent receipts, release unresolved reservations, automatic new trades |

Use explicit authn/authz, deny by default, scoped action and chain permissions, tamper-evident durable audit trail, protected local permissions, secret-manager references and redaction. A stop must immediately block new execution and survive restart; observation and reconciliation remain available where safe. Resume is explicit, independently validated and auditable. No secret literals in Git, logs, evidence, effective config exports or UI. No change to deployment permissions or live signer/Broadcast is authorized here.

## 5. Economic autonomy and safety

The product goal is finding economically valid opportunities, not meeting an arbitrary USD target, forcing a trade or predicting a market rise. During both upward and downward regimes, compare opportunities only if observable, executable, risk-qualified and based on consistent evidence. No assets or networks chosen by name, nominal price, volume alone or an assumed peg. The owner sets approved risk envelopes and authorization; the engine independently computes route, size, lender, expected/conservative profitability, required surplus and decision. Zero trades is valid when evidence or advantage is insufficient.

Preserve raw-unit integer math and conservative rounding. For same-chain atomic route with principal X, exact sequential output Y, funding obligation F and all distinct external costs C expressed conservatively in the funding asset, net lower bound is `Y_lower - X - F_upper - C_upper`. Swap fees/price impact already reflected in quotes are not charged twice; funding model may require a model-specific repayment vector, proved by its adapter. Cost model includes gas, data fees, ordering/inclusion, bounded failure/revert exposure and other explicit costs. Expected values and probability estimates require causal evidence and must not override conservative safety. Derive required net surplus from a validated, versioned policy using applicable risk/uncertainty, cost and opportunity constraints; no compulsory manual USD minimum. Do not implement the policy as simply "profit > 0" when unmodelled costs or risks exist. A missing/expired/unqualified model produces UNKNOWN/DEFERRED, never a profitable or executable candidate.

Compare chains in a common verified numeraire or normalized return with consistent risk/cost units; use raw asset units for settlement. Quote/report currencies are adapters and metadata (e.g. USD, EUR, future IRR); any IRR display uses a clearly identified rate source, timestamp and units and may be unavailable without stopping execution in an otherwise qualified scope. Display denomination must not change decisions, on-chain settlement or allowlists. Do not mix units or assume stablecoins equal fiat. Preserve existing USD-micro fixtures and approved legacy threshold behavior as compatibility tests; replacing the policy requires an explicit reviewed ADR with differential outcomes and source-backed calibration. Until approved, the existing safety policy remains effective and unqualified economic paths remain no-send. Never claim profitability from synthetic tests or volume.

### 5.1 Immutable safety invariants

Configuration is allowed to select safe behavior, never to remove these conditions:

- Chain/deployment identity and canonical snapshot/freshness, quote/funding/price proof and policy version are verified.
- Unsupported model/asset/venue/funding/route is fail-closed; no fake witnesses, stale or latest fallback for pinned state, unknown data treated as zero, or silent partial-as-complete discovery.
- Exact request simulation, positive per-hop minimums, true balance-delta accounting, callback authentication, authorized adapter/token and repayment, bounded positive surplus, allowance cleanup, reentrancy protection and deadline.
- Nonce reservation, signed identity durability, ambiguous outcome retention, bounded same-hash rebroadcast, strict receipt/reorg reconciliation; no cross-chain journal/nonce reuse.
- Bounded resource use, independent risk/exposure/cost ceilings, fail-closed on corruption or unknown reconciliation, global and scoped emergency stop.
- No automatic transfer of capital, bridging, cross-chain atomic loan or replay of an intent on another chain. Cross-chain selection is not cross-chain arbitrage. Recovery remains attached to original chain even when another chain is preferred.
- All effective actions require the appropriate separate authorization and evidence; data/configuration/adapter presence cannot grant live authority.

## 6. Four implementation phases

All four are offline engineering milestones. Each has a specific assignment, code/evidence commit, scope-limited gate (AM01–AM04) and rollback path. Keep existing P/AC identifiers and reports. No full re-audit or wholesale rewrite. Only add focused regressions for new behavior or uncovered defects; rerun relevant existing validation. No code is changed by this document itself.

### M01 — Chain, RPC and configuration independence (AM01)

**Implement:** inventory active V2 dependencies (not only legacy paths); replace network-specific validation and constructors with typed chain profiles and capability-bound composition. Extract existing Nitro-specific state/receipt/gas/ordering behavior into chain-specific components. Generalize startup provider configuration, shared quota groups, WSS/RPC failover and atomic reload; preserve P04 protections. Establish isolated runtime identity/path namespace, versioned schema, validation, secret references, scoped stop and headless control access skeleton. Migrate the existing Arbitrum profile losslessly. Distinguish observation-only profile from execution-qualified configuration; do not require fabricated deploy addresses or keys for observation.

**Proof / exit:** same binary starts independently configured synthetic EVM chains, differing receipt/fee capabilities and same block heights without state collision; same-chain provider swap succeeds only with verified identity; wrong-chain/stale/invalid endpoint and invalid update are denied; quota/retry bounds retained; no restart for tested hot-safe RPC updates; config rollback and old-reference parity. Unsupported models are explicit. Show no active Core/startup hardcoded chain ID or provider brand requirement. Record environment budget, timings and evidence. Do not add live endpoints or claim a second production chain is qualified.

### M02 — Assets, protocols and liquidity universe independence (AM02)

**Implement:** generalize asset, protocol/deployment and pool registries; preserve separate observation/route/funding/execution roles. Register multiple compatible instances of verified models; remove brand-name switches from generic graph/state orchestration, keeping protocol branches inside adapters. Implement reusable discovery/state/quote and encoding capability boundaries; sparse/pinned acquisition with explicit limits, event-based refresh and complete/bounded witness semantics. Reuse V3 and Algebra math. Close the known Algebra wiring gap for supported test fixtures, or explicitly retain unsupported readiness until evidence exists; never assert deployed parity based solely on local math. Use one synthetic additional deployment of an existing supported model; implement wholly new AMM types only if assigned and independently modeled.

**Proof / exit:** same binary, registry-only new standard asset and compatible deployment; correct chain/address deduplication, multiple pools/fee tiers, no special asset symbols; configured market membership honored; missing/depeg/malformed/incompatible token, protocol or pool evidence cannot become execution-ready; pinned-state and local quote parity on qualified fixture; full/incremental discovery consistency and worst-case bounded acquisition. No RPC per ready-state local screening. Preserve audit A–F offline evidence where affected.

### M03 — Routing, funding and execution portability (AM03)

**Implement:** decouple physical route identity from financing and execution identity; version hashes and compatibility/migration; move 2–4 reference hop bounds into policy and enforce independently verified capability maxima. Replace fixed representation only as needed with bounded allocation (not unbounded graph search); preserve reverse indexes, deterministic ordering, fairness, budget accounting and repeat-pool safety. Enable policy-selectable same-chain cycle search (two, three, four and additional supported lengths); a new strategy requires a typed adapter and independent evaluation. Generalize exact funding quotes/fees, source-specific capacity, restrictions/obligations and expiration; retain Aave V3 adapter and prove selection across at least two independent synthetic funding capabilities, with actual additional funding mechanics implemented only in reviewed, offline-testable scope. Flash / flash swap or other funding cannot be masqueraded as Aave. Design versioned execution adapters/ABI and contract capability manifests rather than a generic arbitrary-call executor. Keep old executor reference profile and preserve all P09 security guarantees. For a new execution or funding contract, use isolated tests and explicitly require independent security and deployment qualification; do not deploy.

**Proof / exit:** same route evaluated under different funding choices using identical pinned state, correctly ranked by conservative net after funding and costs; zero/expired/insufficient or mismatched reserve rejected; 2–4 reference route parity plus independent bounded variable-hop structural/quote tests, and longer paths rejected if contract capability is insufficient; prove route/candidate/plan identity separation and stale invalidation; no fixed Aave dependency outside its implementation/compatibility adapter; calldata, repayment, callback, minOut, balance delta, profit and nonce regression tests. Demonstrate configuration-only routing policy changes within supported capabilities. No unqualified strategy or loan reaches execution.

### M04 — Multi-market orchestration, economic policy and proof of portability (AM04)

**Implement:** connect registry/policy revisions to V2 daemon; create independently supervised chain workers with bounded concurrency, shared/global/per-chain/account quotas, scheduling fairness, resource allocation and health quarantine. Complete qualified economic-source interfaces and read-only/no-send decision path using deterministic fixtures; version price/fee/funding/risk evidence. Rank only eligible opportunities in comparable units; if no sufficient calibrated evidence, report unknown rather than rank based on price, volume or chain label. Support policy-derived required surplus, configurable bounds, reporting currencies and audited access; keep existing safety policy until successor approved. Wire scoped/global stops, telemetry, recovery session per chain, alerting and restart behavior; preserve recovery even when chain observation is disabled, retaining unknown exposure if chain unavailable. Run consolidated portability acceptance and qualify scope accurately.

**Proof / exit:** same unchanged build runs at least two independent mock/replay chain profiles concurrently with overlapping address/height values; inject provider outage, chain halt, reorg, quote/funding outage, stalled worker, excessive quota, config/risk changes and restart. Healthy scoped work remains live in mock while affected chain is isolated; no stale authority, cross-chain contamination or lost recovery; aggregate caps and scheduling no starvation within declared workload. Compare reference baseline and new profile outputs, same inputs/safety decisions/trace reconciliation. Demonstrate reporting-only USD/EUR/IRR changes (using synthetic verified rates or explicit unavailable state) do not alter raw settlement or eligibility. No UI implementation. Produce acceptance matrix, remaining blockers and an exact candidate for renewed P09 Qualification.

## 7. Acceptance, preservation and performance evidence

AM gates supplement—not replace—AC gates. PASS requires reproducible evidence at the exact candidate SHA, configuration revision, tested scope and recorded test commands; FAIL means violated invariant; BLOCKED means unavailable evidence or authorization. No false claims from mock evidence. N/A requires written justification and owner decision; safety invariants cannot be N/A.

| Proof ID | Required witness | Gate |
|---|---|---|
| AP-01 | Reuse identical binary/config schema across two compatible fixture networks; wrong-chain provider rejected; no shared state/cache/nonce pollution | AM01 |
| AP-02 | Arbitrary provider registry and scoped reload/rollback under concurrent IO, rate limits and WSS reconnect; identity validated before activation | AM01 |
| AP-03 | New asset and compatible venue/pool instance via config alone, with verified input and independent fixture parity; invalid/unknown types rejected | AM02 |
| AP-04 | Dynamic bounded route policy; independent graph enumeration and full/incremental parity with unresolved/deferred explicitly counted | AM03 |
| AP-05 | Same physical route with separate funding identities; independent source-specific repayment/cost/feasibility; contract capability mismatches rejected | AM03 |
| AP-06 | Real source gap closure (including Algebra scope) or exact fail-closed capability exclusion; no fabricated deployment readiness | AM02/03 |
| AP-07 | Versioned economic/risk policy reload, decision and stale-plan invalidation; reporting currency independent of settlement and authorization | AM04 |
| AP-08 | Chain A halt/reorg and restart while chain B fixture remains operational; isolated journals and budget/telemetry; global and scoped stop proven | AM04 |
| AP-09 | Reject permissions bypass, invalid revision, corrupt journals, unsupported capability, unqualified signer and legacy path; audit trace records reasons | All |
| AP-10 | Baseline regression matrix for P05–P09 and closed A–L findings in affected scope; no regression in integer correctness, bounded search, nonce, freshness or recovery | All |
| AP-11 | Performance same-hardware, same-workload comparison: stage p50/p95/p99, throughput/denominator, allocations, working memory, RPC items, queue delay, full/incremental coverage, cancellation/deferrals; compare representative and synthetic scopes separately | All, final AM04 |
| AP-12 | Static source inventory plus behavioral proof: each chain/provider/asset/venue/funding/strategy dependency in an appropriate typed adapter/profile, not a common core assumption; configuration-only proof with same binary hash | AM04 |

Before changing benchmarks, reproduce baseline using retained fixtures/workloads and pin toolchain, seed, input size and resource limits. Preserve the reported 4.409 ms/op P09 synthetic integrated planning reference as a historical result (20 iterations, not market latency). Establish any new numeric tolerance **before** candidate measurement with owner approval; never rebaseline after failing. Report absolute and relative deltas and justified trade-offs. Do not trade correctness for speed. Do not claim millions of executable opportunities from operation counts.

Each phase must record targeted differential/regression tests and, for code changes, from `go/` run `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, `go vet ./...`. From root run applicable `forge test --offline`, existing independent witness fixtures, and `git diff --check`. List exact failed/skipped tests and prerequisites; do not silently suppress them. Use deterministic mock/replay and process-restart evidence as appropriate. Real crash durability, deployment, receipt, pinned fork and independent security review remain separately qualified. No live RPC, paid acquisition, production keys, signing, submission or deployment without a subsequent explicit scope and owner authorization.

## 8. Change management, implementation sequence and handoff

1. Keep original P09 branch/checkpoint unchanged. Use the amendment branch based on pinned baseline. Read **Resume here**, this specification, the assigned phase, required acceptance/evidence and AGENTS.md. Preserve local changes, verify branch ancestry/HEAD before editing.
2. Assign M01, M02, M03, M04 **one at a time** in that order. Avoid repeating all earlier work. A phase may proceed offline while unrelated live evidence is BLOCKED; a failed safety prerequisite for the assigned scope stops advancement. Do not silently declare gates met or expand an assignment.
3. For each milestone create `docs/v2/evidence/M01/REPORT.md` (equivalently M02–M04) with baseline/candidate SHA, changed files, scope and architecture decisions, runs/toolchain, exact results/limits, AM/AP checklist, unresolved items, rollback and next action. Update Roadmap Resume here and change ledger; link this specification from Master/Roadmap/Architecture/Economics/Acceptance. Record date, reason and scope for any further amendment. Preserve original historical records.
4. Commit only scoped phase changes and push feature branch only under assigned authorization; verify remote SHA and working tree. No force push, merge, release, production changes, external costs or live RPC by default. Revert scoped commits for code rollback, preserve durable journals and pending exposure; no unsafe migration.
5. After AM01–AM04 evidence is reviewed, determine changed AC obligations and perform the remaining **P09 production qualification** per original gates using separately approved evidence/infrastructure. Independently review changed contract/adapters, verify deployment identity, qualified economics, pinned fork/Quoter parity and recovery—including I/K residuals. P10 remains not started until original prerequisites are satisfied or owner explicitly approves a documented equivalent route where permitted. AC09 stays BLOCKED until actually qualified.

### Change record

| Date | Revision | Decision / reason | Status |
|---|---|---|---|
| 2026-12-21 | Original V2 1.1.0 | Reference-network incremental rebuild and acceptance plan | Historical normative baseline |
| 2026-12-27 | MIAP-01 1.0.0 | Remove hardcoded market coupling and single-network failure dependency; preserve validated P05–P09 while adding proven portable runtime, configurable registries, autonomous economic selection and isolated operation | Specification created; M01–M04 pending assignment |
| 2026-12-28 | M03 implementation checkpoint | Separate funding and route identity, constrain configurable routing to installed executor capabilities, and compare source-specific conservative economics | Offline AM03 evidence in [M03](docs/v2/evidence/M03/REPORT.md); production gates unchanged |
| 2026-12-28 | M04 implementation checkpoint | Bounded multi-chain orchestration and exact valuation; full AM04 evidence remains incomplete | [M04](docs/v2/evidence/M04/REPORT.md), BLOCKED; AC09 unchanged |

**M01 offline closure:** AM01 synthetic compatibility evidence is recorded in [M01](docs/v2/evidence/M01/REPORT.md). M02 is next only when separately assigned. Production qualification and live authorization remain separate.

**M02 offline closure:** AM02 synthetic registry evidence and the Algebra capability exclusion are recorded in [M02](docs/v2/evidence/M02/REPORT.md). M03 requires a separate assignment. Production qualification and live authorization remain separate.

**M03 offline closure — AM03 PASS:** [M03](docs/v2/evidence/M03/REPORT.md) records the route/funding identity split, bounded policy and offline funding comparison. M04 requires a separate assignment. No production qualification or execution authority is granted.
