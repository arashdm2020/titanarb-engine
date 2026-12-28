# M04 — Multi-chain economic orchestration

## Checkpoint

Baseline 698d2d2c3adb6a5af8bfa5ec6fc04edb0df8cf24; branch feature/v2-modular-architecture. Implementation commit efa56fa88da451de1258684f243c2aa8f11efa2c. This report and the roadmap update follow that commit. AM04 is **BLOCKED** for full acceptance. The offline implementation is available for further qualification. AC09 remains **BLOCKED**. No execution authority is granted.

## Implementation and boundaries

- The daemon bundle supervises independent scoped workers and accepts the legacy list or a versioned bundle with orchestration policy and a separate global control token reference. Scoped controls retain their existing authorization. Global suspend/remove joins the worker; restart opens the same chain namespace. Stop and pause invalidate publications and cancel planning. Recovery is independently scheduled when a qualified recovery session is installed, including while observation is paused. Unknown journal exposure is charged conservatively. Journal files are not removed.
- The coordinator holds bounded immutable opportunity records, bound to chain, route, funding, configuration, block and economic evidence. It copies numeric inputs, uses P01 rational USD valuation of already net conservative surplus, checks freshness and required surplus, and orders ties by identity. Costs are recorded without a second deduction. Recommendations and resource holds confer no signing or execution authority. Reporting conversion is separate from settlement and policy.
- Bounded planning slots, per-chain slots, estimated memory reservations, round-robin scheduling with a bounded priority burst, global/per-chain RPC dispatch limits and shared quota groups are applied to the daemon path. Actual HTTP dispatches, including retries, are counted. The configured memory reservation is a planning estimate, not an OS memory limit. Fairness assumes workers release slots and capacity is sufficient; overload returns capacity errors.
- Authorized policy update and rollback invalidate affected publications and cancel work. Scoped economic policy may tighten the existing qualified floor and freshness; it cannot supply a price or grant execution. Runtime policy revisions and audit records are retained in memory. A complete daemon restart reloads the configured startup files and loses in-memory revision history; durable policy persistence is not implemented. Existing durable transaction journals are separate and must be retained.
- The default daemon still lacks independently qualified economic and recovery authorities. It reports unknown rather than inventing prices, costs or funding. Offline services exercise the read-only planning boundary. No live execution, cross-chain settlement or new contract capability was added.

## Evidence and acceptance

| MIAP proof | Evidence and scope |
|---|---|
| AM04 / AP-07 | TestEconomicPolicyValidation, TestEvidenceAndRevisionFailClosed and TestComparableImmutableAndScoped cover tightening, stale revision, rollback, reporting conversion and value changes. Reporting conversion uses synthetic rates. |
| AM04 / AP-08 | TestBundleStartsIndependentDaemonWorkers starts two workers with overlapping fixture heights, one invalid profile, scoped pause/stop, global suspend/restart and global stop/resume. TestDaemonEconomicOrchestrationIntegration exercises real canonical ingestion, discovery, sizing, planning and cross-chain publication using separate synthetic sources. These are complementary tests, not a fully qualified live daemon run. |
| AM04 / AP-08 | TestJournalExposureSurvivesUnavailableChain, TestBudgetAndFairQueue and TestPriorityBurstYieldsToRoundRobin cover unknown exposure, shared quotas, cancellation and bounded priority. Reorg and stale publications are rejected in TestEvidenceAndRevisionFailClosed. |
| AP-09 / AP-10 | Existing safety and audit regressions passed in the full Go suite. No signer or submission path was enabled. |
| AP-11 / AP-12 | Controlled component benchmarks and scoped source inspection are available below. Complete stage-distribution, retained-memory and representative workload qualification, and a comprehensive static portability inventory remain outstanding. No production performance claim is made. |

The daemon worker and economic-path tests use different fixture boundaries. A single end-to-end daemon test with qualified economic and durable recovery authorities, together with the complete outage/reorg/restart matrix and AP-11/AP-12 evidence, is still needed for full AM04 closure. Production authority and Algebra tick/fee qualification remain independently blocked.

## Validation

Windows amd64, local Go 1.26.4 and local C compiler, offline module resolution. From go/: go build ./..., go test -count=1 ./..., go test -race -count=1 ./..., go vet ./... passed. The added daemon economic integration test also passed in the focused package run. Root forge test --offline --summary passed 42, skipped 2 fork/integration tests. git diff --check passed. No live RPC or expenditure.

Same host, three 200 ms benchmark runs, median ns/op. Baseline was an isolated Git archive of the baseline commit. Commands used go test -run '^$' -bench 'Benchmark(P09IntegratedPlanning|SizingLocalWarm)$' -benchtime=200ms -count=3 ./internal/runtimev2 ./internal/market; candidate also ran BenchmarkAllocate in ./internal/orchestration.

| Fixture | Baseline | Candidate |
|---|---:|---:|
| Integrated planning | 5.257 ms; ~301 KB/op; 6,128 allocs/op | 4.906 ms; ~299 KB/op; 6,126 allocs/op |
| Warm sizing | 148.4 us; ~34.5 KB/op; 1,052 allocs/op | 147.5 us; ~34.5 KB/op; 1,052 allocs/op |
| Allocate 100 synthetic records | unavailable | 199.3 us; ~140 KB/op; 1,454–1,475 allocs/op |

These component measurements do not measure end-to-end multi-chain overhead. Differences are within a short, noisy experiment. Integrated planning's existing benchmark reports per-operation latency percentiles; the allocator benchmark reports mean time only. No production throughput or qualification is inferred.

## Remaining work and rollback

Complete the combined daemon fault/recovery witness, stage and memory measurements and static portability inventory before claiming AM04 PASS. Verify qualified economic, deployment and recovery sources and the external Algebra evidence under separately authorized P09 qualification. AC09 remains BLOCKED; P10 has not started.

Revert the M04 implementation and its documentation commits on the feature branch if required. Stop only the affected daemon first, retain all chain journals, unresolved intents and exposure, and revalidate the prior startup configuration. Do not delete or reinterpret transaction recovery state.

## Subsequent verification

[M05](../M05/REPORT.md) adds durable configuration and stop revisions and a same-binary offline process witness. AM04 remains BLOCKED for the combined qualified-daemon recovery and full stage-performance evidence. The historical measurements and test outcomes above remain unchanged.

**M05 final closure:** [C01-C03 evidence](../M05/REPORT.md) adds combined durable recovery, reporting integration and synthetic stage measurements. AM04 remains BLOCKED for the representative AP-11 comparison; historical results above are unchanged.
