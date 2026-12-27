# P07.3 Discovery Qualification

Baseline `623d196dab774f24d4bec766b55d2a914aa0d782` on `feature/v2-p03-replay`. P07 offline implementation and bounded offline qualification are complete. **AC05, AC06 and AC07 remain BLOCKED.** The measurements below are synthetic. Live blockchain RPC requests and additional expenditure were zero.

## Correctness and narrow corrections

The extended fixture compares P07.2 incremental results with independent full graph enumeration and P01 settlement over P06 local quotes. It compares exact expected and conservative net, required output, USD slack, sample feasibility, candidate identity and terminal reason. With seed `7070301`, 16 mixed multi-venue fixtures and 160 publications produced **6,784 comparisons** across temporary gas gaps, localized costs, funding and price updates, expiry, partial ticks, dynamic directional fees, policy and global gas changes, topology changes and same-height reorgs. **6,239 evaluated plus 545 reused** reconciled with the full universe. After the corrections below, the corpus showed zero unexplained economic mismatches, candidate-set discrepancies or lost invalidations. The prior P07.2 parity and cancellation tests also passed.

- A new regression test reproduced same-block economic identity aliasing. Offline result IDs now include a scheduler-local economic publication number. Structural candidate IDs stay stable and reused evidence retains its original frame and P02 provenance. The frame number identifies publications within one scheduler lifetime, with the original trace ID available for external correlation.
- Repeated input-capacity failures counted the same obsolete pending work repeatedly and again on recovery. Abandonment now clears that index after counting its queue once. The test verifies repeated rejection, blocked result reads and recovery.
- A CPU/allocation profile of the baseline 90-pool global run showed cumulative address checksum formatting at 15.1% of sampled CPU and `offlineFrame.evaluate` at 61.3%. In sampled allocated bytes, big-integer storage accounted for 32.3%, quote-result clones for 7.8% and address hex/checksum helpers contributed substantial allocation. The quote driver now passes canonical token strings already present in the P05 snapshot. Both directions use the same validated P06 API and the identical P01 arithmetic. The targeted 90-pool single-update control measured 23.19 MB and 604,162 allocs/op versus 25.33 MB and 654,134 in the prior P07.2 run. Run-to-run latency variation prevents attributing the entire elapsed difference to the change.

The approved floors, gas calibration checks, execution gates and legacy runtime path remain in place. The independent economic reference uses the pinned offline Go quoters. It does not replace deployed Quoter parity or prove size-independent economic opportunity.

## Coverage, fairness and overload

The 35-pool priority-flood test continuously re-dirties a single candidate and drives one successful attempt per turn. All 12 candidate IDs met their FIFO service bounds across 48 attempts, comprising 36 priority and 12 oldest-work attempts. Maximum pending age was 85 publication/evaluation turns. The bound assumes a stable topology, a fixed finite set already ahead in FIFO, continued scheduler service and attempts completing within their configured deadline. Capacity exhaustion, recurring deadlines or topology churn require recovery. They do not inherit that guarantee.

Separate barrier tests superseded work both by a new P05 observation and by a new economic publication during evaluation. Both returned one terminal supersession in their original trace with zero stale publications. The new economic frame ran all its pending work. Existing tests verify cancellation and recovery, hard capacity, page continuation and complete-versus-incomplete reads. Evaluated plus reused counts reconcile for every drained fixture publication, and each new terminal ledger outcome and reason matches the full reference. Capacity-blocked reads return incomplete or unavailable status, and abandoned work is counted once. Obsolete counts refer to queued candidate slots, while supersession counts refer to accepted evaluation attempts. An in-flight slot can contribute to both event categories on replacement.

## Crossover and selected cutoff

The opt-in sweep includes publication and economic-input ownership for both comparators. Direct full enumerates and evaluates every candidate with fresh local caches. It omits incremental queue and P02 accounting, so this is a comparison with an independent full driver. Incremental timings include selection, publication, queue draining and evaluation. Seed `7070302` selects fixed shuffled route-cost subsets. Full timings use the initial cost bounds and the sweep revises those bounds while holding pool states, quote requests and graph fixed. Exact same-input parity is measured separately. The 35-, 90- and 180-pool fixtures contain 12, 18,468 and 36,936 candidates respectively. Windows amd64 ran Go 1.26.4 on an Intel i3-4170. Times below are medians in milliseconds.

| Workload | 35 pools | 90 pools | 180 pools |
|---|---:|---:|---:|
| Direct full | 0.75 | 273.25 | 504.91 |
| Incremental, about 25% dirty | 1.68 | 129.10 | 250.73 |
| Incremental, about 50% / 65% dirty | 1.68 / 2.56 | 197.28 / 231.60 | — |
| Incremental, 75% dirty | 4.31 | 389.74 | 514.37 |
| Incremental, about 95% dirty | 2.57 | 294.07 | 650.59 |
| Incremental, 100% dirty | 2.75 | 308.99 | 611.79 |
| Global version invalidation | 2.55 | 321.21 | 704.84 |
| Three publications before draining, 75% total dirty | 4.74 | 366.97 | 1,028.54 |

Direct full won on the sparse fixture. The dense 90-pool crossover was between the measured 65% and 75% dirty points, with variation around the higher fractions. On the 180-pool fixture, incremental won at 25% and direct full narrowly won at 75%. This evidence does not establish a universal cutoff by fraction or universe size.

**Selected offline value for the existing `FullCutoffPercent` is 100.** This setting controls expansion of the dirty set inside the scheduler. It does not dispatch the direct full driver. Setting it to 65 at the 75% workload on 90 pools raised evaluations from 13,851 to 18,468, still took longer than the direct-full median, and discarded reusable evidence. The measured policy choice for an offline comparison is direct full on the 35-pool fixture and at global invalidation, and incremental at the supported localized points above. No automatic full-driver switch or production default was added.

## Timing and resource evidence

Nearest rank over **101 operations** on each of the 90-pool direct-full and 25% cases produced p50/p95/p99 of **273.25/345.73/390.48 ms** and **129.10/167.59/247.38 ms**, respectively. These cases averaged 283.34 and 138.00 ms. Direct publication and arithmetic averaged 7.99 and 242.65 ms, versus 56.62 and 72.41 ms for the incremental case. Residual time includes enumeration or scheduling and experiment overhead. The 35-pool samples use 12-operation timing waves because the Windows clock is coarse. Other crossover rows use 9–13 exploratory samples, except the sparse full comparator at 31 waves. Tail qualification is deliberately limited to the 101-operation cases.

| Metric | 35 pools | 90 pools | 180 pools |
|---|---:|---:|---:|
| Index construction, mean over 11 operations | 0.052 ms | 64.08 ms | 106.53 ms |
| Retained index and pending queue, post-GC delta | 11,952 B | 11,896,032 B | 23,734,512 B |
| Scheduler control with precomputed samples, mean over 11 operations | 0.042 ms | 31.64 ms | 58.65 ms |
| Actual single-pool update, mean / evaluations | 2.62 ms / 8 | 111.85 ms / 2,116 | 171.33 ms / 2,116 |
| Actual multi-pool update, mean / evaluations | 4.05 ms / 12 | 152.83 ms / 4,036 | 217.07 ms / 4,036 |

The index control excludes existing graph, quote caches and input snapshots from retained bytes. The 90-pool 25% crossover averaged 36.47 MB and 1,111,518 allocations per operation, with 140 GC cycles and 11.21 ms total reported stop-the-world pause across 101 operations. Direct full averaged 95.86 MB and 3,647,219 allocations, with 281 cycles and 83.93 ms pause. The 180-pool burst reached 27,702 pending and a 1.44 s maximum queued age at a batch boundary. These are aggregate in-process measurements, with allocation and GC interference visible. Explicit overload status still applies. The results are neither production latency guarantees nor predictions of profitability.

## Reproduction, validation and rollback

From `go/`:

~~~text
go test ./internal/market ./internal/routes -run 'TestP073|TestIncrementalDiscovery|TestTopologyPages' -count=1
# Set TITANARB_P073_CROSSOVER=1 only for this timing experiment.
go test ./internal/market -run '^TestP073Crossover$' -v -count=1 -timeout 8m
go test ./internal/market -run '^$' -bench '^BenchmarkIncrementalDiscovery$/^(35|90|180)$/^(index|scheduler|single|multi|reorg_topology)$' -benchmem -benchtime=11x -count=1
go test ./internal/market -run '^$' -bench '^BenchmarkIncrementalDiscovery$/^90$/^global$' -benchtime=9x -count=1 -o <external-test-binary> -cpuprofile <cpu-profile> -memprofile <mem-profile>
~~~

The profile command was run at the baseline before the checksum change. The local Go distribution lacked the pprof frontend. The report's profile percentages were extracted from the Go-emitted gzip/protobuf profiles using sampled flat and cumulative function totals. A complete Go distribution can display them with `go tool pprof -top` and `go tool pprof -top -alloc_space`.

Go build, uncached unit tests, uncached race tests (CGO with LLVM MinGW), vet and diff checks passed. The two new red tests reproduced the aliasing and repeated-obsolescence failures on the baseline, and passed after the fixes. Foundry 1.7.1 `forge test --offline --no-match-path '*Fork*'` reported 40 passes and one integration setup skip. Live fork and unrelated external AMM differential suites were excluded. The opt-in crossover experiment ran separately from the normal unit and race suites.

AC05 shadow reconciliation and AC06 canonical deployment and pinned Quoter verification are outstanding. AC07 still requires representative workloads, qualified state and policy evidence, and parity and fairness qualification at that scope. The roadmap stops at this checkpoint. Revert the P07.3 commit to roll back the three narrow code changes, qualification fixtures and cursor. There is no runtime configuration or persisted-data migration.
