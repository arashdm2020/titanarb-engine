# P06.1 bounded Uniswap V3 tick coverage

Baseline `674d239c4444fdff4da99e086972547e6b664a29` on `feature/v2-p03-replay`. Additional spend and live RPC use were zero.

## Coverage and ownership

`MarketSnapshot.BoundedOfflineV3Quote` admits a canonical interval for offline evaluation. The snapshot must be verified, free of quarantine, and bound to the current observed and applied hash and block number. The quoter owns its validated pool state and is scoped to the chain, deployment, generation and block. The ordinary full-snapshot factory still requires global readiness.

An interval contains consecutive, explicitly witnessed bitmap words. A present zero word proves that word is empty. A missing word causes an incomplete-state error whenever traversal needs it. Every set bit must correspond to one ordered initialized tick with valid gross and signed net liquidity. The constructor checks the price/tick boundary and walks liquidity in both directions from the verified active liquidity. Full-domain admission retains the existing global liquidity reconciliation. These checks validate witness consistency. The underlying data provenance comes from the source that attests the canonical snapshot.

Spacing 1, 10, 60 and 200 now support bounded offline quotes. The 128-word limit still prevents a whole-domain witness at spacing 1 or 10. Disjoint sparse words can save memory when storing distant observations, but exact V3 traversal must visit proven word boundaries, including empty words, to preserve step rounding. A contiguous interval provides a complete dependency set for nearby swaps while keeping the P05 representation and journal format. An input or price limit can terminate inside that interval. If a needed word is missing, the quoter returns no result. Only the protocol's global tick extrema permit a clamp beyond the usable tick domain.

## Arithmetic and resource work

Baseline CPU and allocation profiles identified inverse TickMath and repeated forward price calculations as the largest quote-side costs. Sampled inclusive allocation space attributed about 6.84 GB of 10.10 GB total to `TickAtSqrtRatio` across the aggregate profiling workload. CPU profiles attributed 10.24 of 24.46 sampled CPU seconds to that function. Inclusive frames overlap.

Each swap step supplies an exact, checked tick bracket. Inverse TickMath reuses its own scratch integers within that search. Bitmap traversal scans four 64-bit limbs with masked bit operations. Initialized crossings copy only signed net liquidity into quote-local scratch. Immutable price bounds are computed once. Cache hits permit shared read locks, and reply clones group the five integer headers while retaining independent word storage. Validation occurs at construction. The public snapshot interface keeps its defensive checks because caller-visible snapshots are mutable copies.

Limits remain 128 bitmap words, 4,096 tick records and 256 cached replies per quoter. The traversal limit is the number of loaded words plus initialized ticks plus two. No unbounded global cache or shared mutable arithmetic scratch was added.

## Differential and validation evidence

The original packaged Uniswap V3 Core `1.0.0` pool corpus passed 2,188 cases including 32 matching reverts. A second corpus reads its tick and bitmap witnesses from the same unmodified local EVM pools. The factory deployer enables the 100 fee tier in the fixture. The four fee/spacing pairs were 100/1, 500/10, 3000/60 and 10000/200. Each passed 128 cases including 22 matching reverts. Boundary cases cover both directions and word edges. Seeded cases use seed `60611 + spacing`. There were zero mismatches across 2,700 full-pool cases and 120 matching reverts. Local deterministic tests also cover both directions across a missing word, verified emptiness, malformed evidence, liquidity underflow and observed/applied hash disagreement.

The existing upstream Solidity differential suite reran with seed 60601. All 1,000,000 exact-input swap steps and 2,055 tick ratios matched. The step domain produced zero reverts. The run took 676 seconds. These are separate from the complete pool cases. Reference setup and package checksums are recorded in [P06 evidence](../P06/REPORT.md).

Go build, uncached unit and race suites, vet, deterministic integration, and `git diff --check` passed. The full Go suites each recorded 386 passes and seven skips. Three reference suites run separately with the local EVM. The other skips require the external Python parity reference, two local Anvil configurations, or an optional captured parent witness. Offline Foundry recorded 40 passes and one skip with fork tests excluded.

## Benchmark comparison

The same Windows amd64 workstation ran the unchanged P06 fixtures with `go test ./internal/quotes -run '^$' -bench '^BenchmarkLocalV3' -benchtime=200x` and allocation and CPU profiling on both revisions. Percentiles use wave-average latency over 200 waves of 512 quotes, or 1,024 for cache hits. The concurrent workload distributes those waves across benchmark workers. These are local results with zero RPC calls. The cache-miss and cache-hit workloads use 0% and 100% hit rates respectively.

| Workload | Quotes/s, base → new | p50/p95/p99 µs, base → new | B/quote, base → new | Allocs/quote, base → new | Crossings/quote |
|---|---:|---|---:|---:|---:|
| Single tick, token0 in | 26,767 → 93,299 | 34.19/63.37/101.99 → 10.59/19.63/22.21 | 15,740 → 3,449 | 285 → 82 | 0 |
| Single tick, token1 in | 33,187 → 84,254 | 28.47/49.98/60.70 → 12.15/19.64/23.42 | 16,556 → 3,001 | 281 → 66 | 0 |
| Multiple ticks, token0 in | 31,738 → 52,909 | 30.39/45.73/65.17 → 19.52/33.16/40.27 | 19,981 → 5,810 | 378 → 141 | 2 |
| Multiple ticks, token1 in | 27,789 → 63,532 | 38.03/44.46/60.18 → 17.64/21.83/28.64 | 21,118 → 6,146 | 378 → 136 | 2 |
| Cache miss | 36,414 → 113,758 | 26.94/39.21/44.57 → 8.68/19.62/22.93 | 17,677 → 3,689 | 322 → 88 | 0 |
| Cache hit | 327,075 → 2,280,984 | 3.09/7.33/8.40 → 0.50/1.00/1.52 | 1,937 → 240 | 37 → 6 | 0 |
| Concurrent cache hit | 393,444 → 2,761,842 | 9.01/17.20/22.57 → 1.15/3.56/5.50 | 1,937 → 240 | 37 → 6 | 0 |

The optimized profile attributed about 0.224 GB and 1.92 CPU seconds to bracketed tick inversion. Aggregate sampled allocation space was 2.38 GB and aggregate sampled CPU was 9.09 seconds across the profiling workloads. In three retention rounds with 32 live quoters and 256 cached replies each, post-GC heap growth was about 140,978 bytes per full quoter at baseline and 140,006 bytes after optimization. This local heap estimate includes the owned witness and cache.

## Remaining qualification

**AC00–AC06 remain BLOCKED.** Deployment-bound code and tick witnesses, pinned Quoter comparisons, the required full-swap differential coverage, seven days of shadow reconciliation for AC05, and Camelot version and dynamic fee evidence remain open. The bounded API is offline only and cannot grant snapshot execution readiness. Resume P06.2 qualification when assigned. Revert this phase commit to roll back. The witness representation and journal schema are unchanged.
