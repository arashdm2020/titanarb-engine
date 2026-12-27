# P07.1 Route Graph & Candidate Generation

Baseline `37503061248bf9cca2c7c3b17f7ce6fb1ec250f4` on `feature/v2-p03-replay`. The report commit identifies the checkpoint. The owner authorized offline progression while AC05 and AC06 remain blocked. AC07 remains blocked pending P07.2 and P07.3 evidence. Ready for the next assigned offline work order. Deployment and execution authorization remain unchanged. Live blockchain RPC requests and additional expenditure were zero.

## Source audit and integration

The legacy `routes.BuildForStartsWithCrossVenueShare` uses symbol-keyed pair buckets, intermediate permutations, per-funding/hop allocation and optional cross-venue selection. It returns a truncated slice without a completeness marker. `appendCombinations` admits repeated pools. The older mutable `graph.Graph` excludes zero or unknown liquidity and prunes repeated assets in `CyclesFrom`. Both model directions and parallel pools, but neither directly represents a state-independent exhaustive universe. The market engine's `routeKey` combines display text, DEX labels and pool addresses. It lacks chain, deployment and policy identity. The runtime route cache, scheduler and optimizer adapters still consume those legacy shapes. P07.1 adds a separate offline path and preserves their behavior.

The new graph consumes the P05 `MarketSnapshot`, preserving its cloned pool state and verified watermark. A caller-supplied catalog resolves each pool address to exact factory, venue, protocol and code-reference metadata because `pools.Pool` currently identifies a venue family only. The caller supplies the configured Aave V3 pool, funding asset addresses and executor-token allowlist. Existing config exposes the Aave pool and execution-token universe, while the legacy engine derives funding symbols from configured amounts. There is no symbol lookup in the new graph or identity code. P07.2 owns wiring to discovery scheduling and dependency updates. P06 quote interfaces remain separate.

## Graph and identity

- Vertices are chain ID and canonical address. Each pool contributes two directed edges. An edge binds its ordered endpoints, pool, factory, venue, protocol, reference and fixed tier if applicable. Dynamic Camelot fees are state and omitted from topology. Parallel pools retain distinct identities. This implementation handles one configured EVM chain per publisher and does not create cross-chain routes.
- The immutable adjacency view stores pools in address order and edges in source, destination and pool order. Exact duplicate descriptors coalesce and are counted. Conflicting descriptors fail explicitly. Caller-held published views are immutable and caller-owned. The publisher keeps one current view and one cached topology.
- Domain-separated SHA-256 encodings use fixed-width fields and length-prefixed textual metadata. The graph ID commits to the chain and the canonical pool inventory. A route ID commits to the chain, funding/start address and ordered directed-edge digests. The candidate ID additionally binds the configured Aave V3 provider address. Direction and funding rotations stay distinct. Prices, liquidity, timestamps and generations do not enter structural route IDs. An evaluation key binds the candidate to chain, deployment, topology hash, applied block hash, snapshot generation, observation revision and policy version.
- P05 now exports its existing observation revision with the immutable snapshot. The publisher rejects stale revisions, generation/identity mismatches and same-generation topology replacements. It reuses topology for price/liquidity-only updates on canonical address-ordered snapshots. Structural scans on retained views remain deterministic. Consumers can check both publisher currency and P05 currency. A newer P05 observation invalidates the old reference before graph republishing, and a failed replacement cannot leave the previous publication current.

## Enumeration and limits

The adjacency walk starts at each configured funding address, visits each directed edge in stable order and considers closed walks of two to four hops. Executor validation requires identical funding start/end, token continuity, allowed tokens and approved adapters. P07.1 applies the configured token allowlist and supported venue model. Adapter approval, deployed runtime identity, minimum-output amounts and execution authorization remain separate. The executor does not restrict token revisits. A four-hop route using distinct pools can revisit the funding or another token, including a prefix that closes earlier. The approved architecture excludes repeated pools until route-local state simulation is available. The scan counts such closed paths separately, and for paths without repeats it separately counts those outside the configured token allowlist.

Missing price, liquidity, verified state or complete ticks, as well as quarantine and unknown protocol versions, remain visible as conditions on structurally generated routes. An unresolved deployment catalog entry fails publication with the pool address. Known venue topology can be explored with an unknown math version. Deployment qualification, economics and execution authorization remain separate flags and are never granted by P07.1. No screening, pricing, sizing, ranking, RPC, or scheduler adaptation occurs in these methods.

Cold complexity is O(P log P + E log E) for P input pools and E directed edges. Warm topology comparison is O(P), and publication adds O(P) for metadata flags. Enumeration is O(W + C) at fixed depth four with W checked edge visits and C returned candidates. Without caps, visits grow with funding count and out-degree to the fourth power. The scan uses a fixed four-edge prefix and precomputed edge digests, with batched growth of the compact candidate slice. It creates no traversal goroutines.

Graph vertex, edge and estimated byte limits are configurable. The hard edge ceiling is 65,536, the candidate ceiling is 524,288, and caller-supplied work, candidate, byte and hop limits can be smaller. The byte estimate includes structural scratch and buffer growth headroom and is an accounting bound rather than a Go heap quota. Caller-owned snapshots and retained older views remain subject to caller lifetime management. Graph capacity failure returns an explicit error. Candidate, work, bytes or context exhaustion return an incomplete scan with a reason and the funding/prefix of the first deferred branch when known. A cancellation or deadline also returns the context error. Exact-limit output is complete only if the traversal actually finishes. This checkpoint does not implement a resumable cursor or fairness policy.

## Reference and regression evidence

The independent oracle enumerates Cartesian products of the entire oriented edge list, then checks closure, continuity, allowlist and repeated-pool restrictions. Its comparison key is an explicit ordered tuple of funding, pool and endpoint addresses. It shares neither adjacency traversal nor route hashing with production code.

Seven deterministic oracle fixtures and 128 randomized fixtures (seed 70701) compared **462 routes**, with **0 false positives, 0 false negatives, 0 duplicate candidates and 0 unexplained mismatches**. Fixed cases cover 2/3/4 hops, both directions, parallel pools, distinct factory deployments, duplicate input, repeated tokens and pools, multiple funding assets, disconnected inputs and excluded tokens. Additional identity, publication and limit tests cover identical symbols at distinct addresses, identical addresses across chains, invalid descriptors, unsupported protocol versions, missing catalog entries, incomplete and quarantined state, exact policy binding, concurrent readers, same-height reorgs, cancellation, deadlines and memory/work/candidate limits. No production completeness result is inferred from this bounded corpus.

## Performance and resources

Windows amd64, Go 1.26.4, Intel i3-4170. Each benchmark had 101 timed operations and 101 separate percentile samples. Because the Windows duration clock was coarse at these scales, the fast-path percentiles describe **wave averages**, with widths shown below. Dense enumeration sampled individual scans. Latencies are µs throughout. The 35-pool scale is synthetic and uses no retired runtime comparison.

| Fixture | Pools / vertices / edges / funding / candidates | Graph retained | Candidates retained |
|---|---|---:|---:|
| Sparse | 35 / 20 / 70 / 2 / 12 | 16,659 B | 1,788 B |
| Dense | 90 / 10 / 180 / 2 / 18,468 | 44,239 B | 3,408,081 B |

Retained bytes are post-GC heap deltas over 24 live copies. They exclude caller-owned P05 pools and readiness overlays. Go allocator and GC noise apply.

| Fixture and path | Mean µs | p50 / p95 / p99 µs | Ops/wave | Bytes / allocs per op |
|---|---:|---:|---:|---:|
| Sparse cold | 175 | 203 / 318 / 406 | 64 | 72,048 / 758 |
| Sparse duplicate input | 206 | 246 / 331 / 366 | 64 | 78,192 / 758 |
| Sparse topology reuse | 1.41 | 0.98 / 3.69 / 4.92 | 2048 | 0 / 0 |
| Sparse warm enumeration | 38.0 | 29.6 / 51.0 / 55.3 | 512 | 2,584 / 5 |
| Sparse in-progress cancellation | 2.09 | 1.46 / 4.94 / 5.74 | 2048 | 816 / 5 |
| Dense cold | 376 | 371 / 477 / 490 | 64 | 184,088 / 1,914 |
| Dense duplicate input | 419 | 424 / 553 / 622 | 64 | 200,473 / 1,914 |
| Dense topology reuse | 2.98 | 1.95 / 4.98 / 6.41 | 2048 | 0 / 0 |
| Dense warm enumeration | 29,095 | 30,311 / 38,039 / 41,531 | 1 | 6,819,897 / 16 |
| Dense in-progress cancellation | 1.30 | 0.98 / 4.90 / 4.99 | 2048 | 464 / 5 |

Warm generation throughput was **316,037** sparse and **634,755** dense candidates/s. Duplicate-input tests doubled raw pool descriptors while retaining the same graph. Reuse measures only the topology comparison. Cancellation benchmarks inject cancellation during walking. A deterministic cap test stopped after exactly one edge attempt under a one-visit limit and after one retained candidate under candidate and estimated-memory limits. Dense growth and returned-slice retention remain operational risks for scheduling.

## Commands, handoff and rollback

From `go/`:

~~~text
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go test ./internal/routes ./internal/market -run 'TestTopology|TestRouteDiscovery|TestRouteTopologyRetention' -count=1 -v
go test ./internal/routes -run '^$' -bench '^BenchmarkRouteTopology$' -benchmem -benchtime=101x -count=1
~~~

Go build, uncached unit tests, uncached race tests (CGO with LLVM MinGW), vet and `git diff --check` passed. Foundry 1.7.1 `forge test --offline --no-match-path '*Fork*'` reported 40 passes and one integration setup skip. The initial gofmt invocation used shell wildcards that Windows did not expand. The explicit-path rerun succeeded. Oracle tests and synthetic benchmarks ran locally. No live fork or unrelated AMM oracle corpus was run.

P07.2 should consume the immutable graph and explicit incomplete status, establish dependency-complete invalidation and bounded fair scheduling, and retain P05 state and policy checks before evaluation. P07.3 still requires eligible-route and economics parity, starvation and workload qualification. AC05 shadow reconciliation and AC06 deployment and reference evidence remain outstanding. Roll back by reverting the P07.1 commit. The graph has no persisted state or configuration migration, and the legacy runtime route path remains available.
