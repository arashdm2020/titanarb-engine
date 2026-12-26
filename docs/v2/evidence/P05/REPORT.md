# P05 local market state reconstruction

Baseline `8793656c03dfe16135f9df46a132bc2b8d69d834` on `feature/v2-p03-replay`. Code and acceptance evidence are scoped to offline fixtures, loopback RPC and a local filesystem. Live RPC consumption and additional spend were zero.

## Requirements and findings

| Reference | Result |
|---|---|
| R-07, F3 | The previous unchanged refresh preserved the last change as its age source. In the reconstructed case, core state last changed at 4997, the pool returned unchanged values at 4998, and complete canonical evidence advances verification to 5000. The pool retains its change block and exposes the separately verified block, hash and UTC time. Observing 5001 alone leaves 5000 as the applied watermark and makes the old view ineligible. Freshness limits are the existing limits. |
| R-07, F6, A07 | The pre-fix barrier test lost a newer dirty mutation when an earlier evaluation acknowledged the same address. Both the legacy engine and the canonical writer now carry generation tickets. An acknowledgement removes only the generation it saw. |
| R-07, A08 | The baseline scheduler dropped a distinct hash at the same height. Its replacement fixture now passes. A separate ingress worker resolves the full parent path even when concurrent head observations or evaluation triggers coalesce. Independent readers receive deep copies of big integers, tick words and mutable tick records. The baseline cache test reproduced mutation through both producer and reader references. |
| F10 | The historical deployment lag remains unverified. Separate queue depth, lag, head-to-apply wall time, journal publication, recovery time, and head/dirty supersession are measured locally. Provider-head skew remains in P04 snapshots. |

## Canonical ingestion and recovery

- WebSocket and HTTP polling deliver observations to the single state writer. Backfill loads ancestors by hash. Each block is chain- and hash-checked with P04, full hash-filtered logs are reconciled against committed receipts, and block/transaction/log identities must match the canonical ordering. A receipt or log gap, duplicate or reordered log, metadata/provider disagreement, or failed pinned read blocks publication. Numbered RPC reads affirm a supplied hash. State reads require EIP-1898.
- The runtime adapter uses the existing Nitro receipt verifier. The state machine takes an injected source and also runs on a second EVM fixture using standard receipts. Pool and token addresses are chain scoped. The journal identity includes deployment and static discovery configuration. Factory discovery proposes the registry, and new pools must pass pinned token/fee/core verification at their admission block.
- The journal stores a compacted base and ordered checked deltas. An entry preserves its anchor, header evidence digest, state changes, and removals. A checksum, identity and continuity check precede recovery. File contents are flushed before a same-directory replacement. Cancelled or failed writes before replacement preserve the prior checkpoint. Restart reconstitutes state and requires fresh canonical confirmation before verification. In-range reorganizations restore the common ancestor and replay the replacement chain. Divergence outside the retained range or a damaged journal requires a separately verified starting state.
- The filesystem contract assumes one writer per deployment directory. Process interruption before replacement and restart after replacement were tested. Filesystem metadata durability on power loss and orphaned temporary-file cleanup after a crash require operational validation. Roll back by reverting this phase and retaining the scoped journal as evidence.

## Snapshot readiness and limits

The immutable handoff is `market.CanonicalState.Snapshot`, which returns a chain/deployment identity, applied anchor, observed head, verification status, dirty tickets and owned `pools.Pool` values. Core state includes square-root price, liquidity and current tick. A compatible source can provide pinned bitmap words and ordered initialized ticks using `StateTickSource`. Complete coverage must also reconcile the tick liquidity with the independently read active liquidity. The complete-domain fixture is ready. Missing or partial tick coverage blocks execution and forced evaluation. The configured Uniswap and Camelot RPC path currently supplies core state only. It has no qualified full tick source for either venue.

There is one pending head and one writer, a 128-block backfill bound, 32 retained frames, up to 1,024 pools, and a 32 MiB checkpoint ceiling. The per-block RPC adapter additionally caps log and transaction counts at 65,536. Tick evidence is capped at 128 words and 4,096 ticks per pool, with 8,192 words and 8,192 ticks per snapshot. Immutable prior views held by callers are owned by those callers. The writer does not retain those copies.

## Offline validation

The fault suite covers verified unchanged state and stale state, interleaved mutation and acknowledgement, concurrent head submissions, duplicate and reordered logs, missing blocks and logs, same-height and deeper reorganizations, restart, interrupted commit, failed file publication, corruption, partial ticks, concurrent readers, provider disagreement and bounded resource exhaustion. The reference fixtures supply expected state independently from the reconstruction. The loopback RPC check used 15 items for one new Uniswap pool, including six chain checks and five pinned state reads. A subsequent unchanged block used five items and zero pool-state reads. Chain and canonical checks remain in force across provider routes.

`go build ./...`, `go test -count=1 -json ./...`, `go test -race -count=1 -json ./...`, `go vet ./...`, focused deterministic integration tests and `git diff --check` passed. The unit and race suites each recorded 380 passes including subtests and four skips. The skipped cases need the unavailable Python parity reference, two local Anvil fork configurations, and the optional captured parent-witness file.

## Controlled performance

`go test ./internal/market -run '^$' -bench '^BenchmarkP05' -benchtime=100x` on Windows amd64. Each workload used 100 measured waves. The state source was deterministic in-process fixture data. Application used one tracked pool and a real local checkpoint write. Snapshot and restart workloads used 32 pools.

| Workload | Wave p50 / p95 / p99, ms | Bytes allocated per wave | Final journal bytes | Verified blocks/s |
|---|---:|---:|---:|---:|
| Serial apply, one block per wave | 3.719 / 5.076 / 16.510 | 42,226 | 12,938 | 266 |
| Concurrent observation and eight-block catch-up | 3.997 / 5.053 / 5.242 | 64,054 | 12,965 | 2,082 |
| 64 independent immutable reads per wave | 1.000 / 2.000 / 2.001 | 719,093 | 16,725 | N/A |
| Restart, decode and reconstruct one checkpoint | 0.999 / 1.064 / 1.999 | 108,328 | 16,719 | N/A |

Head-to-applied p50/p95/p99 matched the two application wave rows at the timer precision observed. Checkpoint publication p50/p95/p99 was 3.719/4.840/16.510 ms serial and 3.997/4.999/5.097 ms for catch-up. The concurrent fault fixture reached a pending-head depth of one and reconciled every intermediate block. The benchmark generated a mutex profile. The installed Go toolchain lacks `pprof`, so lock contention was not quantified. These timings characterize local processing and storage only.

## Acceptance and handoff

**AC00–AC05 remain BLOCKED.** AC05 still requires at least seven days of continuous shadow reconciliation with zero unexplained divergence for covered pools. A qualified pinned tick source, comparison against independent deployed-pool witnesses, and provider limits in the intended environment are outstanding. The offline snapshot API is available for P06 fixture work. Start with exact integer venue adapters under R-08/AC06 using complete tick witnesses and explicit unsupported-state results.
