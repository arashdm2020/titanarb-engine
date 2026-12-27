# P07.2 Incremental & Adaptive Discovery

Baseline `adb013e91c04595eda5811e1dc6f14667fb5502d` on `feature/v2-p03-replay`. The report commit identifies the checkpoint. Offline P07.2 implementation is complete. AC05, AC06 and AC07 remain BLOCKED. P07.3 can take the next assigned offline evidence work. Live blockchain RPC requests and additional expenditure were zero.

## Source audit and integration

The legacy market cycle and route cache use symbol-based `routes.Route`, staged admission, quote workers and optimizer dispatch. The existing opportunity evaluator uses a remote quote path. The execution-side economic estimator also obtains calldata-dependent prices and fee bounds and its public constructor creates a wallet. These entry points cannot implement a zero-RPC offline evaluator. They remain unchanged.

`market.NewIncrementalDiscovery` accepts the canonical P05 state and P07.1 publisher. Its `Publish`, `Run` and `Results` methods are exercised with real P05 journal snapshots, the P07.1 graph, the incremental dependency index, P06 quoters and P01 pricing. The caller advances P05 separately, passes a frozen economic frame and obtains candidate results with both their current identity and original evaluation provenance. No production scheduler, runtime configuration, signer or broadcaster was added to this path.

The evaluator uses `pricing.FundingPremium`, `ConvertCost`, `USDMicros.Raw`, `Terms` and `ValueUSDMicros`. It chains fee-inclusive P06 exact-input quotes and requires complete input consumption. It uses the existing executor's per-hop minimum rounding, with final-hop minimum as the conservative P01 input. Expected and conservative net, required output and USD slack are distinct. Disjoint route-specific L1/L2 native costs are added once and converted with upward rounding. The frame must supply a cost bound, the matching block and its calibration identity, actual funding availability/cap and premium, current rates, and the risk/policy versions. The harness neither derives caps nor qualifies calibration. Negative net at one sample is retained with alternate-size status. Successful arithmetic is analysis-only, and bounded Algebra intervals keep their incomplete/global-readiness flags. P06 rejects any needed missing tick word. There is no remote fallback.

## Dependency completeness and reuse

| Evaluation dependency | Invalidation |
|---|---|
| Factory, venue, protocol, ordered pools/tokens, fixed fee and chain | P07.1 topology digest. Replacement rebuilds the index and discards obsolete evaluations. |
| Pool fee, liquidity, sqrt price, current tick, bitmap, initialized tick records and readiness | Pool-address postings. Compare actual content and flags. Ignore tick hash as a value only after comparing readiness and checking canonical continuity. Readiness flags require current hash evidence. |
| Dynamic fee and observations | Pool-address postings and invalidation on every publication for Algebra. The P06 witness is opaque to this index. The evaluator rebuilds its prepared quoter from the new anchored evidence. |
| Token USD bounds, decimals, timestamps and freshness | Token-address postings, including intermediate tokens conservatively. Native price is global. Freshness crossings trigger invalidation even if rate objects are unchanged. |
| Aave V3 availability, configured sample, premium and risk cap | Funding-asset postings. The Aave provider is structural in candidate identity. |
| Route L1/L2 bounds, their calibration and anchor validity | Candidate-ID lookup for route-specific bounds. Global gas version invalidates all. Comparable per-block bounds with the same contents and calibration can reuse after both anchors are valid. |
| Floor, slippage, max price age, risk and economic policy | Global invalidation if any input or version changes. |
| Block, observation revision, quarantine and reorg | Recheck P05 and graph-publisher currency before starting work, at result commit and on result read. Same-height reorgs, canonical discontinuity, skipped intermediate snapshots and readiness transitions invalidate globally. |
| Missing, unsupported or unresolved inputs | Record a reason and invalidate that candidate at the next publication. Retain the candidate for retry or P08. |

Pool state alone never proves that an old tick witness is current. P05 can retain a prior-hash tick witness for an unchanged pool. These evaluations remain incomplete until the new hash is witnessed. Provenance for reused results keeps the original block, generation, policy, P02 trace ID and attempt. The caller can retain its original bounded trace independently. Discovery maintains its own pending state and does not acknowledge the shared P05 dirty map. An evaluation cannot clear a later mutation. Updates may arrive during an evaluation. The result commit guards the current frame while serializing with both graph publication and the P05 observation/advance state.

## Queue, resources and observability

Structural enumeration uses an opaque graph/policy-bound continuation at the first unprocessed edge. Parallel paths, ordering and repeat exclusions match the full scan. Work and page caps pause the scan while retaining the continuation. A hard candidate, posting or memory limit produces explicit incomplete coverage and a capacity stop. Result reads return an incomplete-coverage error with any valid partial results while work remains. A fresh appropriately bounded session is required if the declared hard index limit is too small. State-only updates keep the existing index and cursor.

Localized invalidations form a sorted union of compact slot indexes. The queue retains one slot per candidate, with a FIFO order and a recent-change order. Redirtying preserves original FIFO age. At most the configured priority burst is served before one oldest-candidate turn. This gives a continuously pending candidate with N entries ahead service within at most (N+1) times (priority burst + 1) successful evaluation attempts while the topology stays stable, batches continue, and work completes within its deadline. No empirical competition or survival scores are assumed. The configurable full-invalidation cutoff changes work selection only. An adaptive burst batch drains excess backlog within a ceiling. Reports expose excess backlog, oldest turns and elapsed age, structural continuation, unresolved evaluations and starvation risk. Incomplete coverage cannot be interpreted as a complete empty search.

Limits cover candidate and posting counts, input maps, estimated bytes, pending items, bounded P05 snapshots and P06 caches, and one synchronous worker with per-evaluation context deadline. At most the current frame and an in-flight older frame remain live inside discovery during replacement. The byte estimate includes headroom for maps, arrays, old/new frames and proof replay. It is not a process heap limit. A timed-out, cancelled or superseded attempt leaves pending work for a current frame, or the topology replacement supersedes the old work completely.

P02 records one terminal outcome per accepted evaluation, including cancellation or supersession, unsupported/missing state, local quote failure, sample net failure and analysis-only success. Details and quote spans cap independently of outcome counts. The batch reports reused results, dirty fan-outs by category, evaluated work, exploration, unqualified/unsupported counts, RPC items, queue depth, oldest age, evaluation time and publication time. Topology replacement counts obsolete queued work separately from in-flight supersession. Trace overflow increments P02 counters, and the local path never requests RPC.

## Parity and adversarial evidence

Reference evaluation enumerates the complete P07.1 route set and directly calls P06 snapshot quoters. It separately calculates P01 settlement and compares exact expected, conservative, required and slack values, feasibility and reasons. It does not call the incremental evaluator or inspect its pending/index state when computing results. This is a scheduling and economic integration oracle using the already-verified protocol arithmetic. It is not a new Solidity parity corpus.

Seed 70702 and fixed stages covered single and multiple pool changes, dynamic fee changes with a nonzero effect on quoted economics, missing tick evidence, funding/premium/cap and price/freshness changes, route L1 and global gas updates, policy, pool additions/removals, unsupported math and same-height reorg. Across **132 candidate comparisons** there were **0 false positives, 0 false negatives, 0 lost invalidations and 0 unexplained economic mismatches**. Equivalent full work was **132 evaluations** and incremental work was **87**, a **34.1% reduction** on that corpus. Adversarial observation during evaluation produced one superseded terminal and zero stale publications. Quarantine blocked work until recovery. Cancelled work remained pending and later drained. The priority flood fixture serviced four distinct candidate IDs with four oldest-work turns and a maximum age of 15 publication/evaluation turns. A two-slot index stop retained explicit incomplete status. One-edge and one-candidate pages matched full traversal without losses or duplicates.

## Benchmarks

Windows amd64, Go 1.26.4, Intel i3-4170. The comparison uses the same P06 quote and P01 economic kernel on identical synthetic inputs. Full scans enumerate the full P07.1 graph with a fresh local quoter cache. Incremental timings include publication, dependency evaluation and queue drain. Journal/fixture preparation is outside timing. The 35-pool fixture has 20 vertices, 70 edges, two funding assets and 12 candidates. The 90-pool fixture has 10 vertices, 180 edges, two funding assets and 18,468 candidates. The 180-pool fixture has 20 vertices, 360 edges, four funding assets and 36,936 candidates. None uses live data or the retired runtime.

| Workload | 35 pools mean ms / evaluations | 90 pools mean ms / evaluations | 180 pools mean ms / evaluations |
|---|---:|---:|---:|
| Full | 0.745 / 12 | 385.4 / 18,468 | 683.1 / 36,936 |
| Index construction | 0.045 / 0 | 50.7 / 0 | 98.7 / 0 |
| Scheduler control with precomputed samples | 0.037 / 12 | 24.4 / 18,468 | 50.1 / 36,936 |
| Single-pool update | 2.27 / 8 | 118.1 / 2,116 | 165.3 / 2,116 |
| Multi-pool update | 2.21 / 12 | 156.0 / 4,036 | 286.3 / 4,036 |
| Global economics | 2.60 / 12 | 440.8 / 18,468 | 930.4 / 36,936 |
| Three snapshots coalesced before publication | 2.55 / 12 | 444.4 / 18,468 | 922.8 / 36,936 |
| Reorg plus topology replacement | 2.18 / 11.2 | 389.3 / 15,006 | 823.9 / 29,780 |

| Workload | 35 pools p50 / p95 / p99 ms | 90 pools p50 / p95 / p99 ms | 180 pools p50 / p95 / p99 ms |
|---|---:|---:|---:|
| Full | 0.525 / 1.056 / 1.056 | 373.1 / 453.3 / 453.3 | 672.7 / 708.7 / 708.7 |
| Single-pool update | 2.00 / 3.92 / 3.92 | 115.0 / 128.4 / 128.4 | 162.7 / 171.4 / 171.4 |
| Global economics | 2.30 / 3.00 / 3.00 | 434.0 / 481.2 / 481.2 | 913.5 / 986.9 / 986.9 |
| Reorg plus topology replacement | 2.08 / 3.06 / 3.06 | 440.2 / 463.4 / 463.4 | 872.3 / 1269.3 / 1269.3 |

Five sequential runs per workload. Percentiles use nearest rank. At this sample count p95 and p99 both select the maximum. Sub-clock sparse scheduler and index percentiles are unresolved, so only their timed means are shown. The full arithmetic throughput was 16,113, 47,924 and 54,067 evaluations/s by scale. Under a single-pool update it was 3,529, 17,921 and 12,799 evaluations/s including publication. The 90-pool update avoided 88.5% of the evaluations and the 180-pool update avoided 94.3%. The 35-pool update reduced arithmetic work by 33.3% but took longer end to end. Global invalidation saved no evaluations and cost more than the direct full comparator.

| Metric | 35 pools | 90 pools | 180 pools |
|---|---:|---:|---:|
| Index and pending queue retained, post-GC delta | 11,936 B | 11,822,304 B | 23,578,864 B |
| Index allocation per build | 23,793 B / 84 allocs | 50,038,288 B / 1,626 allocs | 103,793,267 B / 3,195 allocs |
| Scheduler control per evaluation | 857 B / 10.3 allocs | 705 B / 9.0 allocs | 705 B / 9.0 allocs |
| Single update per actual evaluation, including publication | 36,294 B / 632 allocs | 11,968 B / 309 allocs | 16,060 B / 363 allocs |
| Longest reported pending age at a batch boundary | Below timer resolution | 417 ms / 18,432 turns | 850 ms / 36,864 turns |

Retained index measurements include indexed candidates and queue links. They exclude the input graph, snapshots, cached economic inputs and eventual completed sample strings. Go heap deltas include GC noise. Index setup observed 0, 6 and 6 GC runs over the five timed constructions. The scheduler control keeps the generation checks, queue and bounded P02 ledger but retrieves precomputed samples. The dynamic case measures reorg recovery after the canonical snapshot was applied. Cancelled and superseded attempts were additionally verified with deterministic barriers, with no stale result committed.

## Validation and handoff

Run from `go/`:

~~~text
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
go test ./internal/market ./internal/routes -run 'TestIncrementalDiscovery|TestTopologyPages' -count=1 -v
go test ./internal/market -run '^$' -bench '^BenchmarkIncrementalDiscovery$' -benchmem -benchtime=5x -count=1
~~~

Go build, uncached unit tests, uncached race tests (CGO with LLVM MinGW), vet and diff checks passed. Targeted parity, continuation and adversarial tests also passed. Foundry 1.7.1 `forge test --offline --no-match-path '*Fork*'` reported 40 passes and one integration setup skip. Live fork and optional external AMM differential tests were excluded. An initial targeted compile found an unused variable in the new reference fixture, which was removed before validation.

P07.3 owns production-representative full/incremental parity, calibrated cutoff selection, workload and starvation qualification. AC05 shadow reconciliation and AC06 deployment evidence are separate outstanding prerequisites. Cross-block reuse is conservative when hash-bound tick or gas evidence is unavailable. The fixed single worker and exact integer allocation cost are visible constraints at larger scales. The current scheduler uses no competition evidence and performs no optimization or signing. Revert the P07.2 commit as a unit to roll back. The legacy route cache and execution settings require no migration.
