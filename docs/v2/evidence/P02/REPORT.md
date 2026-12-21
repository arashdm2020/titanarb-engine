# P02 decision ledger and latency evidence

Base `2453e6bbe36e22c173838d1ebba4e3fa2c32c39f` · R-04 · A06/A08/A10/A12. P00 and P01 were pushed with the local Git CLI and verified on GitHub at `8a10965fb645e2b8b2e41f179c51240936850a94` and `2453e6bbe36e22c173838d1ebba4e3fa2c32c39f` respectively. Remote master remained at `eb5b64b139fe84cbb8a1cbdfbbf426cf5e10a478`. AC00 and AC01 remain **BLOCKED**.

## Attribution and reconciliation

- The ledger links screening attempts, deferred route membership, sizing samples, optimizer results and execution checks. Stable reason codes retain the distinction between incomplete state or economics, preliminary and final loss, quote or optimizer budget, provider quota or failure, policy and cancellation. The cycle records local producer observation, newest scheduler head and applied state. An empty trace has zero evaluation attempts. Phase 2 shadow evaluation stays on its existing independent observation path.
- In the mixed fixture, all three screening decisions were terminal and attributed to missing price, a known preliminary threshold, and quote-budget deferral. Execution fixtures attributed two policy rejections and a simulated outcome, with integer USD slack of 2,536,000 microdollars for the simulated case. This gives five out of five classified rejection or deferral cases on those fixtures.
- Concurrent reconciliation recorded 64 starts and 64 terminal outcomes. Eight detail rows fit the test limit and 56 were counted as detail overflow. The scheduler fixture dispatched the newest head, attributed 63 older/coalesced submissions, and accounted for a post-shutdown submission as cancelled. The persistence fixture reconciled nine decisions with six dropped under backpressure or shutdown, and three written or accounted as a write failure in separate trials.
- Runtime traces are written through the existing operations JSONL worker. Per-trace row and span limits, the existing worker queue, and bounded recent-loss records constrain memory. Counters preserve terminal totals and trace loss even when details are discarded. The operational JSONL uses existing file retention. This phase did not qualify durable live-intent storage or crash/restart replay.

## Controlled latency and RPC measurements

| Mock intervention | Queue wall time | Request wall time | Independent call wall time |
|---|---:|---:|---:|
| Queue delay | 94.85 ms | 9.47 ms | 104.32 ms |
| Provider latency | 0.00 ms | 84.35 ms | 84.35 ms |

These are individual local mock observations on Windows. The dominant segment changed with the injected delay. The union of queue and request intervals left 0.00% unassigned in these two request traces at the observed clock precision. HTTP 429 and 503 were separately attributed, and cancelling a queued probe generated no dispatch. Nested and concurrent spans are unioned in tests. Stage totals may overlap each other and are not additive. The ≤5% result covers the isolated request interval. Representative end-to-end residual, provider head skew, and latency distributions remain unmeasured.

| Cold economics invocation | Legacy fixture | P01 path instrumented in P02 | Measured delta |
|---|---:|---:|---:|
| USDC with an explicit feed | 4 requests | 8 requests · 4 price and 4 gas | +4 |
| Canonical WETH | 4 requests | 6 requests · 2 price and 4 gas | +2 |

The loopback JSON-RPC fixture counted actual transport dispatches. The counts cover cold economics invocations with no retries, quote-cache effects or funding-premium acquisition. They exclude venue quotes, successful-quote cache reuse and final simulation. This comparison does not establish a production throughput or cost estimate. Telegram exposes current stage wall measurements, observed/applied heads, attempted/completed counts, dominant reason codes and persistence loss.

## Gate outcome

Go build, uncached unit tests, uncached race tests, and vet exited 0 from `go/`. Both test modes recorded 40 passing packages, 285 passing test/subtest events and three skips. Python reference calldata parity and two Anvil integration tests were skipped. Run output is retained locally under `.git/p02-evidence-logs/`.

**AC02 BLOCKED for promotion.** The offline fixtures verify attribution and queue/transport accounting. Pinned end-to-end trace residual and representative cross-stage benchmark evidence are outstanding. P00/P01 production snapshots, deployment evidence, pinned-fork cost calibration, Python parity and Anvil integration remain open. No chain deployment or transaction was performed.
