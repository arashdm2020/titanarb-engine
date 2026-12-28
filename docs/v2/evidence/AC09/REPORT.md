# AC09 - qualification continuation

**AC09 BLOCKED; AM04 BLOCKED; M05 BLOCKED; P10 NOT STARTED.** The owner approved up to 294 read-only items conditional on verified free allowances. No blockchain RPC was sent. The configured endpoints are present in the existing untracked dotenv file, but current account association, free balance and hard zero-charge enforcement could not be established. Public documentation does not satisfy this account gate. No source or execution policy changed.

Starting HEAD `badd00d0ea49519226b9864b30ec94c525537c23`; clean worktree and expected branch verified. [RPC consumption ledger](RPC_LEDGER.json) records the preflight and zero actual items. The prior qualification matrix and offline validation remain below.

## Provider preflight

The provider sign-in pages required authentication in the available browser session. No account changes or credential entry were made. The December 27 owner dashboard observations in [P06.3-SW](../P06.3-SW/REPORT.md) are historical and do not establish current usage, endpoint association or spend controls.

| Provider | Public evidence | Account-specific result |
|---|---|---|
| SolidRPC | [Pricing](https://solidrpc.io/docs/pricing) states 1 response unit per billable method, including batch members and node errors; public Free is 10K/day. [Arbitrum capabilities](https://solidrpc.io/docs/chains/arbitrum-one) lists archive calls but limits eth_getProof to the most recent 96 blocks. | UNVERIFIED. No current authenticated plan, remaining shared quota or disabled overage/PAYG proof. No historical proof capability inferred. |
| Ankr | [Pricing](https://www.ankr.com/docs/rpc-service/pricing/) lists 200 credits per EVM HTTPS method, 600 for verifiable RPC. [Charging policy](https://www.ankr.com/docs/rpc-service/charging-policy/) describes 200M monthly Freemium credits and different Premium/Enterprise overage behavior. | UNVERIFIED. No current account plan, endpoint association, remaining free credits, rate limits or hard no-charge control established. |

Public documentation was checked on 2026-12-28. It does not prove that the configured credentials use these plans or that provider backends are independent. Previous historical provider agreement establishes matching recorded responses only. No test RPC was used to discover billing.

The approved 294-item non-observation envelope covers 10 chain/header, 12 code, 16 association, 32 core/config, 128 tick and 96 Quoter items. The prior AC09 proposed provider caps are 244/50. The older [DQ stage table](../P06.3-DQ/REPORT.md) minus observation rows sums to 245/49, a one-item split discrepancy. The total agrees. Do not silently exceed the 244 primary cap or reassign work without reconciling the exact stage allocation. No observation proofs, historical receipt acquisition, broad replay or shadow calls are included in this envelope. The older [IV](../P06.3-IV/REPORT.md) 452-item conditional envelope is not authorized.

At published standard HTTPS weights, 244 SolidRPC items would consume at most 244 response units and 50 ordinary Ankr EVM items would consume 10,000 credits. Verifiable RPC has a different published weight. These are planning estimates, not verified account limits or cost guarantees. At the published Ankr PAYG rate, 10,000 credits have a USD 0.001 equivalent, which is not authorized. Actual usage and expenditure are zero.

## Current qualification matrix

| Work | Result | New evidence and remaining dependency |
|---|---|---|
| Q01 | COMPLETE | Existing inventory reused; no gate waived |
| Q02 | BLOCKED | No new representative qualified replay or independent transaction-index witness; prior six local samples cover zero complete days |
| Q03 | BLOCKED | Public capability limits identified; no authenticated roots, deployment runtime, pinned tick or Quoter evidence acquired |
| Q04 | BLOCKED | Offline contract tests retained; deployed funding/executor identity, pinned fork and independent security review missing |
| Q05 | BLOCKED | No candidate-specific calibrated costs or qualified fresh valuations acquired |
| Q06 | BLOCKED | M05 synthetic recovery remains valid; historical signer exposure and independent receipt/finality evidence unavailable |
| Q07 | PREPARED / BLOCKED | Public provider terms and local resource observations recorded; production capacity and account-specific limits unverified |
| Q08 | PREPARED / BLOCKED | Existing no-send shadow boundary retained; live shadow and qualified evidence not authorized |

No new qualification gate closed. AP-11, AM04 and M05 require matched representative evidence; synthetic performance cannot close them. No production execution authority is enabled.

## Consolidated external prerequisite

To resume the approved tranche, supply redacted authenticated dashboard/provider evidence for each configured endpoint: account association without keys, active plan, timestamp, free balance after shared consumers, reset, method and batch billing rules including failures, rate limits, overage/PAYG disabled and a hard USD 0 stop. Confirm provider independence with operator evidence or use an independently authenticated chain checkpoint. Reconcile the one-item provider split above within the approved 294 total. Freeze the pool list and exact hash, then use zero retries and 2 items/s/provider; stop on mismatch, unsupported required method or exhausted budget.

Separately supply trusted origin/anchor and transition evidence, canonical transaction-index balances/storage, representative replay and reference baseline, deployed identities and independently reviewed executor/adapter code, qualified price/funding/cost evidence and historical signer exposure records. No private keys are requested. Additional proof, receipt, fork and representative/shadow work may require more items or infrastructure; no amount beyond 294 or any expenditure is authorized. Exact additional counts depend on the supplied scope and must be itemized before requesting approval.

## Validation

No source changes were made. The prior checkpoint's full Go build, uncached unit/race, vet and offline Foundry checks passed, with 42 Foundry passes and two fork/integration skips. They were not repeated for this documentation-only preflight. Local link and diff checks were run. Live blockchain RPC items 0/294; actual expenditure USD 0. Roll back by reverting this documentation commit without altering journals or runtime state.

## Previous qualification checkpoint

# AC09 - production qualification checkpoint

**AC09 BLOCKED. AM04 BLOCKED. M05 BLOCKED. P10 NOT STARTED.** This is an offline qualification preparation checkpoint. No production authorization, live shadow, signing, deployment or submission is enabled.

Candidate `8ad2da9ce156cf7dd5f7565abee7c3eb1211deca`, branch `feature/v2-modular-architecture`. The source is unchanged from `1982cfee1ff082ef1e4ad1e0a22688ae2faa4252`; the intervening commit records M05 evidence. The expected checkpoint and clean tree matched at entry; 078b965 is an ancestor. Tests below use this candidate with local Go 1.26.4, Windows amd64 and offline module resolution. This report does not certify deployed code or grant execution authority.

## Q01 - dependency inventory

The authoritative gates are in [Acceptance Criteria](../../../../TITANARB_V2_ACCEPTANCE_CRITERIA.md), R11-R13 in [Master Spec](../../../../TITANARB_V2_MASTER_SPEC.md), units in [Economic Model](../../../../TITANARB_V2_ECONOMIC_MODEL.md), and AP-11 in [MIAP-01](../../../../TITANARB_V2_MARKET_INDEPENDENCE_SPEC.md). The following are outstanding gate obligations; historical offline passes retain their original scope. All evidence is local or previously recorded. Each missing external witness has an unknown acquisition cost until the specific provider units and account limits are verified. No paid work is authorized.

| Requirement | Existing evidence | Missing evidence / next action | Environment and dependency | Result |
|---|---|---|---|---|
| AC00 / R01 | P00 baseline and audit register | Independently identify deployed version and effective redacted production configuration; preserve A01-A13 evidence | Owner deployment records | BLOCKED |
| AC01 / R02-03 | P01 and P03-R1 integer, fee and rounding tests | Calibrate actual calldata gas and L1 costs on pinned deployment, compare conservative caps with qualified outcomes | Authorized pinned fork and calibrated cost evidence | BLOCKED |
| AC02 / R04 | P02/P04 trace and fault tests | Representative trace reconciliation including <=5% controlled critical-path residual, matched state lag and outcome denominators | Qualified replay / later shadow | BLOCKED |
| AC03 / R05 | P03-B2.2 provisional log pilot and small pinned samples | Independent transaction-index pre-state, coverage, ordering and calibrated comparison; alternatively separately owner-approved equivalent evidence ADR. No six-month acquisition authorized | Independent canonical replay or approved equivalent | BLOCKED |
| AC04 / R06 | P04 deterministic provider faults | Provider-specific verified caps, canonical failover and measured latency on intended infrastructure | Verified account quotas and authorized bounded probes | BLOCKED |
| AC05 / R07 | P05, M05 offline journal, gap and isolation tests | Pinned independent reconciliation and >=7 days representative shadow with no unexplained divergence; bounded ticks do not prove full coverage | Authorized read-only environment and independent references | BLOCKED |
| AC06 / R08 | P06-P06.3 integer Solidity differential and sparse proof tests | Deployed runtime identity and canonical hash-pinned Quoter parity; Algebra tick, fee, observation and trusted origin/anchor evidence | Authenticated checkpoints, pinned state proofs and qualified deployments | BLOCKED |
| AC07 / R09 | P07 and M03 bounded full/incremental parity | Representative qualified market-state and policy coverage, attribution and deferral reconciliation | Qualified replay / independent enumeration | BLOCKED |
| AC08 / R10 | P08 exhaustive synthetic 300/300 and 200/200 positive recall | Representative supported recall and gap against qualified evidence, including target denominator and funding/cost calibration | Independent qualified replay, fixed policy and budgets | BLOCKED |
| AC09 / R11-12 | P09-FINAL, audit ledger, M05 scoped recovery and reporting | All above plus security, deployed/fork, funding, ordering, simulation, recovery and operational evidence below | Independent review, deployment and owner authorization | BLOCKED |
| AP-11 / AM04 | M05 synthetic stage measurements | Matched representative baseline and candidate with stage distributions, resource and coverage denominators | Same host/toolchain and qualified workload; see Q02 | BLOCKED |

AC10 shadow and AC11 live release remain separately gated. AC12 expansion is outside this assignment. Neither an AC09 preparation report nor passing offline tests changes those gates.

## Q02 - representative evidence

The existing local replay directory under `%LOCALAPPDATA%/TitanArb/replay/p03-b21b-6b8d79c` was inspected without reading credentials. The current `replay verify` accepted six one-block captures: three SolidRPC UTC openings, one mirrored Ankr opening, route-parent and retryable. Each reports zero gaps and zero complete UTC days. This verifies local checksums, header/body/receipt consistency as implemented, not independent chain finality. The first mirrored opening has identical block, canonical header, transaction bodies and hashes, receipts, receipt root, L1 gas and 24 state fields. Independent backend ownership is unproven.

`replay window` accepted the four boundary witnesses. The previously frozen window is [2024-09-04, 2024-09-07) UTC, heights 249817811 through 250846779 inclusive. Only boundaries and opening samples are retained here. The boundary, economic sample and route probe SHA-256 values match the [P03-B2.1b report](../P03-B2.1b/REPORT.md). The current `replay economics` emits one block-end record for each opening; these do not establish pre-transaction balances or storage. USDC/USDT historical feeds were stale in the prior sample, and the single captured calldata fee is not route-wide calibration. The [SonarX pilot](../P03-B2.2/REPORT.md) is provisional filtered logs, not canonical state or a complete opportunity universe.

The current verifier returned these data digests (the digest includes the plan, so provider-specific values differ):

| Capture | Verified blocks | Data SHA-256 |
|---|---:|---|
| SolidRPC opening 249817811 | 1 | `f03cb7d41cba09c0472629b44729ff9284f8547542d916d2678a6876942753d3` |
| SolidRPC opening 250161129 | 1 | `d9c0c6f647c85dd95ffe40aa6fbbe80fbbfa12cfa5fa498084e93d951d086782` |
| SolidRPC opening 250503735 | 1 | `01ef26fa497b7849dcaa60ddf100ca6ccbf1ad28a14fc772d293440ed4302596` |
| Ankr opening 249817811 | 1 | `a10ff80ae482704a417023d52fab1f8476d37d9d5e1b375cd946dd96faf7f509` |
| Route parent | 1 | `0ccd03125c3c3c457a1c0be73006bf24bfd1ecf4ca879c45fb1cb0687ec9e7dd` |
| Retryable | 1 | `7db492f478a760383b67518f71525a1b3ff46e7047b237fe1a236aa184172bfd` |

The opening comparison also matched all seven ordered transaction bodies and receipts. These are stored response comparisons, not independently authenticated state proofs.

No retained representative qualified replay or independent transaction-index witness was established. No representative AP-11 comparison was run. M05 synthetic measurements remain valid only for their declared workload. Before comparing, freeze qualified market scope, canonical and pre-state provenance, policy, seed, size budget, exclusions, input size and resource limits. Run the retained MIAP baseline and candidate under identical toolchain/hardware; record stage p50/p95/p99, active and empty cycles, complete/deferred work, allocations, working memory, RPC items, queue delay and cancellation. Use the M03 reference `698d2d2c3adb6a5af8bfa5ec6fc04edb0df8cf24` and preserve the historical P09 4.409 ms synthetic reference separately. Do not select tolerances after observing results.

Reproduction from a locally built `go/cmd/replay` binary uses `verify -dataset <capture>`, `window -boundaries <root>/boundary-headers.json` and `economics -dataset <capture>`. All are offline paths; no capture command was used. Exact retained SHA-256 values are in P03-B2.1b.

## Q03 - canonical market and protocol

**BLOCKED.** Existing Uniswap V3 and Algebra source/math parity and bounded witness tests remain valid offline. [P06.3-Q](../P06.3-Q/REPORT.md), [SW](../P06.3-SW/REPORT.md) and [IV](../P06.3-IV/REPORT.md) distinguish address/source identity, bytecode templates, authenticated storage and independently trusted roots. The latter requires authenticated origin/anchor and chain transition evidence; provider agreement alone is insufficient. Verify runtime immutables, factory/pool/router/quoter associations, token order and decimals, initialized ticks, spacing, fees, operator, directional config and observation invariants at one hash. Obtain independent pinned Quoter comparisons for both directions, boundaries, crossings and reverts. The default RPC tick reader cannot establish arbitrary full-domain or Algebra fee/tick qualification. Reject missing witnesses; no latest/numeric fallback. Reconcile gaps and reorgs against pinned references and collect the required shadow period.

## Q04 - funding and contract security

**BLOCKED.** [P09-FINAL](../P09-FINAL/REPORT.md) records runtime-template digests, not deployed bytecode. [Audit ledger](../AUDIT_REMEDIATION/LEDGER.md) records contract FIXED_UNVERIFIED. Local tests cover authenticated callbacks, actual balance deltas, repayment, allowance clearing, reentrancy, minOut and profit checks. Require independently reviewed exact deployed executor/adapter code, immutables, proxy/upgrade authority if applicable, funding reserve identity, eligibility, liquidity, premium and repayment; run adversarial pinned fork tests. Independent security review must close critical/high findings. No deploy or funding action is authorized.

## Q05 - economics and costs

**BLOCKED.** P01/P03-R1/P08 preserve expected versus conservative output, premium, slippage and costs. Block-end historical unit prices are not exact candidate transaction estimates. Require fresh independently sourced valuation, verified funding and trading fees, chain-specific L1/L2 and priority costs without double counting, calldata-specific pinned simulation, actual fee and loss valuation and owner-approved surplus and loss caps. Record expected, conservative, required and realized values separately; report errors and cap breaches for matched receipts. Unknown costs and stale prices remain unknown. Reporting currency does not affect execution economics.

Ordering evidence also remains missing. Obtain current chain-specific ordering semantics, fee caps and independently measured network samples with uncertainty before applying any inclusion model. Historical P09 ordering references are not current production observations. No probability or profitability claim follows from the pilot.

## Q06 - lifecycle and operational recovery

**BLOCKED for production.** M05 C01 proves combined synthetic process restart, pending/unknown/submitted ownership, retained reservations, stop latches, isolated synthetic receipt reconciliation and continued healthy planning. H/J are closed in the documented offline scope; I/K remain FIXED_UNVERIFIED in the audit ledger. Journal file sync/rename and Unix directory sync are implemented; Windows directory durability is weaker. Verify actual host/power-loss behavior, independent canonical receipt commitments, signed payload identity, strict status, cost valuation, finality/reorg and restart reconciliation. Test ambiguous submission without releasing or replacing the nonce. The default daemon has no qualified signer or submission authority.

The prior VPS is cancelled. Obtain historical signer inventory, transaction hashes, nonce ranges, unresolved submissions, receipts, journal backups and independent exposure reconciliation. An empty journal is not evidence that a previously active signer has no exposure. If records cannot be recovered, keep that signer disabled; a separately authorized recovery decision and verified onchain history are required. No keys are requested here.

## Q07 - infrastructure and conditional authorization

**Preparation complete; operational readiness BLOCKED.** The current local host reports Intel i3-4170, 4 logical processors, 17.1 GB physical RAM and approximately 59.1 GB free on C: at inspection. This is a development machine, not a production sizing result. M05 synthetic stage test sampled about 28.5 MB working set for its small fixture; that is not a daemon memory bound. M03/M05 paired component measurements and M05 GC/queue data are in [M05](../M05/REPORT.md). Production CPU, RAM, durable storage and network headroom require representative workload measurements and explicit limits. Size journals for maximum unresolved exposure and retention, checkpoints and backups; benchmark sustained state lag, RPC and websocket recovery, queue p99 and RSS under the intended load before selecting infrastructure. Require monitored persistent storage with tested restore, scoped supervision, secure secret references, alerting, independent providers, and a tested global/scoped stop. No VPS is provisioned or changed.

One conditional owner authorization package is needed before any live calls:

1. Supply authenticated canonical checkpoints and chain rules, qualified replay inputs or an approved equivalent evidence ADR, deployment manifests, historical exposure and independent security review. Supply redacted account-to-endpoint association, current free balance, reset, shared quota, method/batch/failure weights, rate and hard zero-charge enforcement for each provider. Prior [SW](../P06.3-SW/REPORT.md) dashboard observations are dated December 27 and do not establish current allowance or endpoint association.
2. Proposed first bounded read-only tranche targets Arbitrum One chain 42161, block 250000000, hash `0xa1cd445b4d96c115e590864242aee208ee240accd93ef147fab4a655080f5de5`. Purpose is deployment identity, core state, tick and pinned Quoter evidence. Require canonical hash selectors, historical code, calls, receipts/logs and chain/header checks. The earlier DQ non-observation envelope is 294 JSON-RPC items, including 10 chain/header, 12 code, 16 association, 32 core/config, 128 bitmap/tick and 96 Quoter items. Propose at most 244 primary and 50 secondary, 2 items/s/provider, zero retries, abort on mismatch, unsupported required method or exhausted budget. This is a conditional planning ceiling, not a claim that all evidence fits or that either provider is independent. Require a frozen pool/deployment list and verified free billing before approval. Maximum authorized spend must be USD 0; otherwise do not run.
3. Full Algebra proof qualification is excluded from that tranche. The earlier IV conditional plan adds 158 items for origin, runtimes and adaptive proofs, giving 452 total (402 primary / 50 secondary) under its assumptions. The origin hash, independently trusted root and transition evidence are not established, so this is not an executable budget. Freeze the origin and proof keys and re-approve a complete itemized plan before any such calls. Additional receipt/fork and representative replay or shadow evidence is not included in 452. Its volume and cost cannot be bounded without the chosen evidence scope. Obtain a separate explicit limit before acquisition. Count items and maximum billable weights separately; batching does not guarantee a discount. No purchases, overage or automatic retries.

The actual live budget remains 0. Estimated additional RPC cost for this offline checkpoint is USD 0. A future zero-cost run is conditional on verified hard free limits; external security review, infrastructure and representative data costs are unknown and not approved.

## Q08 - controlled shadow preparation

**Offline preparation complete; live shadow BLOCKED.** The daemon connects canonical observations, route discovery, local quotes, sizing and planning. In the default path `unavailableV2Evidence` and the empty economic frame reject qualified sizing and execution. Synthetic qualified authorities exercise planning in M05 only. The observation path never submits. Distinguish observed state, discovered routes, evaluated opportunities, qualified recommendations, execution-eligible plans and authorized transactions; missing evidence is unknown, with terminal reasons and deferred counts. No production-qualified opportunities or transaction authorizations were observed. Require separately authorized read-only/shadow operation with no signer, independent state reconciliation and all relevant counters before claiming AC10 evidence.

## RPC and cost accounting

All work performed here consumed 0 live RPC items and USD 0. Proposed counts below are JSON-RPC items, including failures, not HTTP requests or provider billing units. Unknown is not a zero-cost estimate.

| Work | Conditional external items | Cost and stopping condition |
|---|---:|---|
| Q01 inventory | 0 | USD 0, local documents |
| Q02 representative replay | Unknown | Supply independently qualified retained data first; no bulk acquisition authorized |
| Q03 deployment/state tranche | <=294 | USD 0 only with verified hard free limits; otherwise stop. The <=452 extended envelope is not approved |
| Q04 funding/security | Included only for overlapping association calls in Q03; remainder unknown | Independent review and pinned fork scope/cost unknown |
| Q05 economic calibration | Unknown | Candidate/calldata-specific simulation and fee evidence require a separate itemized limit |
| Q06 receipt/recovery | Unknown | Historical exposure and independent receipt scope depend on owner records |
| Q07 infrastructure | 0 | USD 0 for assessment; hosting and provider costs unestimated and not authorized |
| Q08 live shadow | Unknown | No live shadow authorization; requires defined duration, method weights and per-provider cap |

## Qualification summary

| Work | Evidence and tested configuration | Result | Exact next action |
|---|---|---|---|
| Q01 | Gate inventory at candidate above | COMPLETE inventory | Satisfy missing gate evidence |
| Q02 | Six local replay verifies; four boundary witnesses; no complete days | BLOCKED | Supply qualified representative replay and compare matched baseline |
| Q03 | P06 source/fixture parity, no deployed witness | BLOCKED | Authenticate deployment, state and pinned Quoter results |
| Q04 | Offline executor tests and template digests | BLOCKED | Independent review and authorized pinned fork |
| Q05 | P01/P03-R1/P08 arithmetic, provisional historical inputs | BLOCKED | Calibrate exact calldata and funding with qualified valuations |
| Q06 | M05 combined synthetic recovery, I/K residuals | BLOCKED | Reconcile historical exposure and test host durability and receipts |
| Q07 | Local resource observation and conditional plan | PREPARED / BLOCKED operationally | Supply account, infrastructure and zero-cost bounds |
| Q08 | Default no-send daemon, synthetic planning tests | PREPARED / BLOCKED live | Separately authorize no-send shadow after evidence and limits |

## Validation and rollback

On the candidate above, from `go/` with Go 1.26.4, LLVM MinGW, `GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off CGO_ENABLED=1`, and live RPC/fork environment variables unset:

| Command | Result | Elapsed |
|---|---|---:|
| `go build ./...` | PASS | 20.54 s |
| `go test -count=1 -timeout 4m ./...` | PASS | 90.21 s |
| `go test -race -count=1 -timeout 4m ./...` | PASS | 134.94 s |
| `go vet ./...` | PASS | 1.84 s |
| `forge test --offline --summary` | 42 passed, 0 failed, 2 skipped | 1.46 s |
| `git diff --check` | PASS | - |

ArbitrumForkTest and IntegrationTest setup skipped without RPC variables. The optional pinned deployed Quoter and opt-in daemon/stage tests are not production qualification; their earlier scoped results remain in P06.3 and M05. No pinned fork or deployed parity test was run. Logs remain outside Git in the local temporary directory. No source was changed after this validation. No source or runtime policy changes were made for this checkpoint. The prior M05 evidence and historical P09 outcomes remain unchanged. Live blockchain RPC requests 0; expenditure USD 0. No production keys, signing, broadcast, deployment, infrastructure changes or P10 work.

Rollback by reverting the qualification documentation commit on the feature branch. Preserve all journals, unresolved nonce reservations and independent evidence. Do not start a signer or clear a stop to bypass qualification.
