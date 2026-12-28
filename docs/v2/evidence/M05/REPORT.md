# M05 — Architectural independence and stability verification

## Result

**M05 BLOCKED; AM04 BLOCKED.** The offline implementation and several previously missing witnesses are available. The combined durable unresolved-intent recovery witness and complete AP-11 stage comparison remain unproven. AC09 remains BLOCKED; P10 has not started. No production qualification or execution authority is granted.

Baseline 6a4bbc07be14d4b38c4ffafcd6375667387b6cf5 on feature/v2-modular-architecture. Source checkpoints 879e0dd89054db30efec4b6da1f6393312257704, fd56e75a2828c4ae87fd096d4ebf90c2cd9df7e5 and 4e85d6965a6ad842d5a80b2f7f7e9d6b939c42ec. The latter is the final tested source tree. The subsequent evidence commit does not change the executable.

## Confirmed defects and changes

* Accepted configuration updates and rollback previously lived in memory. The scoped runtime now persists validated active/previous documents and bounded audit digests; the bundle persists orchestration policy separately. Startup restores these revisions, and corrupt or conflicting journals fail closed. Only reference-bearing configuration is stored, never resolved endpoint values. RPC activation follows successful preflight and persistence.
* A policy or scoped revision change at an unchanged head could retire a publication without waking the worker. Bounded notifications now cause a fresh canonical poll and a new epoch. An old epoch cannot publish after invalidation. The same-head regression is TestPolicyChangesWakeQuietChains.
* Global and scoped stop controls were volatile across restart. The stop journal now latches both independently. Stops take effect before disk IO; resume is applied only after a successful durable write. A restarted stopped chain may initialize for recovery while its planning remains paused. Global resume does not clear a scoped stop. Startup identity checks share normal quota limits and the temporary recovery exception ends before the runtime is published.
* The earlier M04 economic integration fixture returned a nil log range, which is treated as unknown. Its verified-empty fixture now returns an empty slice. The focused integration exercises three synthetic chain identities. This corrects the fixture and does not change historical M04 results.
* Configuration preflight now has an overall two-minute deadline, including queueing. An earlier final unit run timed out in the new rollback test while waiting in RPC preflight; the test now also has a 30-second context. The precise host/timer cause was not established. The final rerun results are below.

## Persistence and failure boundaries

The revision journal stores active and previous documents plus at most 128 timestamped digests. It uses a checksum, exclusive writer lock, stale-writer comparison, a synced temporary file and rename. Unix also syncs the containing directory. Windows does not provide that directory-sync step here. Files are created in the configured chain namespace or adjacent to the bundle for global policy and stop latches. Protect these paths with host ACLs. The checksum detects corruption, not malicious modification by an actor with filesystem write access.

The initial validated revision is persisted before activation. Invalid, unauthorized, stale or failed-preflight updates do not replace the active revision. A failed stop write leaves the in-memory stop engaged and returns failure; an operator must repair storage and confirm the latch before restarting. A failed resume write does not release the stop. A directory-sync failure after rename can leave disk state uncertain; restart revalidates the stored document. Existing transaction journals and reservations are not deleted or rewritten by these operations.

TestRevisionJournalRestartRollbackAndConflict covers bootstrap, restart, rollback, competing writers and corruption. TestRuntimeConfigurationRestartAndRollback covers authorized updates, wrong credentials, invalid documents, inconsistent provider hashes and restart. TestStopLatchFailureIsFailClosed covers corrupt persistence and failed resume.

## Same binary and fault witnesses

The single offline Windows amd64 daemon SHA-256 was 223B7CDD96C4766FCDF633AE0AC6FFBFA8F9DD0ED0E59DC805164D1007F3E5D6. It was built once from the source checkpoint with go build -o <temporary daemon> ./cmd/titanarb. TestDaemonSameBinaryPortability launches that executable against loopback HTTP and WebSocket fixtures for chain IDs 42161, 1 and 8453, with overlapping addresses and heights. It checks canonical journal acquisition, primary HTTP 429 and socket failure with secondary use, same-height replacement, scoped/global controls, configuration changes, restart, persisted policy and stop latches, and rollback. Synthetic chain IDs do not qualify real deployments.

The process test uses explicit high mock-only orchestration budgets of 1,000 global and 500 per-chain RPC items/s. An earlier attempt with 20 per chain exhausted the startup budget; this was a fixture workload limitation, not evidence that the default budget supports this startup burst. Provider and global limits remain enforced. The executable observation run uses the default fail-closed authorities. The same test also runs the daemon bundle in-process with injected complete synthetic state, economics and no-send lifecycle sessions. All three chains publish qualified synthetic recommendations; a failed economic source retires its recommendation while the other two remain selected. This covers the actual planning path with empty journals, without qualifying a real deployment.

Existing TestJournalExposureSurvivesUnavailableChain, lifecycle crash/unknown/reorg tests, quota and fairness tests cover their respective components. They do not prove a single daemon with a durable unresolved intent, qualified economic source, stalled worker and healthy peer under the full combined fault matrix. The default daemon deliberately leaves those authorities unavailable. Its RPC tick reader obtains a bounded interval, while the initial Uniswap discovery sample requires complete domain coverage; consequently ordinary bounded RPC witnesses cannot establish that qualified path. No execution gate was relaxed.

The process test changes a scoped asset execution flag, adds and toggles a compatible deployment, quarantines a pool, disables funding, changes routing and economic policy, rejects an invalid routing revision, and restores/rolls back revisions. The test also changes the global planning policy. It does not establish independent price, funding or gas calibration for real markets.

## Architectural inventory

| Area | Source and conclusion |
|---|---|
| Chain and receipts | config/chain_profile.go restricts Nitro to its reference chain and supports the generic EVM receipt profile. This is an adapter capability restriction. The legacy config loader defaults to Arbitrum; the bundle path in cmd/titanarb/main.go and runtime_bundle.go uses explicit profiles. |
| RPC and sockets | rpc/registry.go and runtimev2/context.go validate provider identity, head and pinned canonical witness before replacement. Provider names are metadata in the bundle. Legacy config/config.go retains branded environment aliases for compatibility. Separate endpoint strings do not prove independent operators. |
| Assets and venues | registry/market.go validates chain-scoped addresses, decimals, protocol versions and deployments. cmd/titanarb/v2_daemon.go composes the registry into discovery. Legacy market loading and factory fields remain in the compatibility path. Supported Uniswap/Algebra types are reviewed adapter limits. Algebra production fee/tick evidence remains unavailable. |
| Funding and routing | funding/registry.go and registry/funding.go bind sources and execution capability. routes/topology.go retains a legacy Aave constructor only when explicit sources are absent. Routing limits are policy bounded by executor capabilities; new funding semantics require an adapter. Fixture credit has no execution authority. |
| Economics and scheduling | orchestration/coordinator.go values conservative amounts with fresh rational USD evidence, checks caps and ranks deterministically. Reporting conversion is separate from settlement. Slot, memory-estimate, per-chain and quota-group budgets bound dispatch; round-robin follows bounded priority bursts. Memory reservations are estimates, not OS limits. |
| Execution and legacy | runtimev2/engine.go and execution lifecycle bind plans to evidence; no signer or submitter is installed by the default bundle. main.go retains an explicitly selected legacy observation path and legacy config defaults. Protocol-specific encoding stays in reviewed adapters. No new live authority is provided. |

This inventory covers the active bundle and its compatibility boundaries. Full behavioral proof for every configured protocol/funding combination and reporting-only USD/EUR/IRR changes remains incomplete. Synthetic chain labels never determine ranking.

## Acceptance matrix

| AM04 requirement | Evidence | Assessment |
|---|---|---|
| 1. Concurrent independent runtimes | Three-profile same-binary process test | Demonstrated for observation |
| 2. Comparable economics | Three-chain qualified synthetic daemon bundle and rational allocator tests | Offline fixture proof |
| 3. Selection responds to economics | TestComparableImmutableAndScoped; daemon economic-source failure | Offline fixture proof |
| 4. Name independence | Address/chain-scoped synthetic fixtures and typed profiles | Demonstrated for tested profiles |
| 5. Healthy chain during outage | Primary failure and secondary use while peers advance | Observation proof |
| 6. Stale/unqualified never executable | Epoch, evidence and existing fail-closed tests | Component proof; default no authority |
| 7. Global and scoped budgets | TestBudgetAndFairQueue and quota tests | Component proof |
| 8. Bounded fairness | TestPriorityBurstYieldsToRoundRobin | Bounded workload only |
| 9. Configuration changes | Process update/rollback and restart tests | Tested fields only |
| 10. Scoped failure and controls | Process pause, stop, reorg and restart | Observation proof |
| 11. Global and scoped stops | Durable latch restart and write-failure tests | Offline proof |
| 12. Recovery and lifecycle invariants | Existing lifecycle and exposure tests | Combined daemon witness missing |

AP-07 is partial because reporting-only currency changes were not exercised through the complete daemon. AP-08 is partial for qualified recovery and stalled-worker faults. AP-09/10 have offline regression coverage, not deployment qualification. AP-11 is partial as described below. AP-12 has the source inventory and synthetic profile evidence above, with compatibility paths explicitly retained.

## M05 verification matrix

| Requirement | Result | Boundary |
|---|---|---|
| Architectural independence | Partial | Same-binary chain profiles and typed adapters exercised; exhaustive reporting-currency behavior remains unverified. |
| Combined faults and recovery | Partial | Three-chain process and qualified synthetic planning witnesses pass separately within the focused test. Durable unresolved-intent recovery under the combined daemon fault matrix remains unproven. |
| Configuration durability | Verified offline | Active/previous revisions, rollback, scoped/global policy and stop latches survive restart; corrupt journals fail closed. Secret resolution stays outside persisted documents. |
| Dynamic configuration | Partial | Scoped asset, deployment, pool, funding, routing and economic changes plus global planning policy exercised; complete risk/reporting-policy fault combinations remain unverified. |
| Resource stability | Partial | Bounded mock load and matched component benchmarks measured; complete AP-11 end-to-end stage, RPC and queue comparison remains missing. |

These are verification results, not production qualification. The missing combined recovery witness must establish reservation preservation across an actual process restart without granting signing or submission authority.

## Performance and resource observations

Windows amd64, local Go 1.26.4, same host, four Go benchmark workers. The pre-change comparison was an isolated archive of M03 commit 698d2d2c3adb6a5af8bfa5ec6fc04edb0df8cf24. Both trees ran the existing P09IntegratedPlanning and RouteTopology benchmarks three times with 200 ms benchtime. Values below are medians of the three run means.

| Fixture | M03 baseline | M05 candidate | Delta |
|---|---:|---:|---:|
| Integrated planning | 6.108855 ms, 301,578 B, 6,128 allocs/op | 6.649965 ms, 300,590 B, 6,128 allocs/op | +8.86% time |
| Dense 90-pool enumeration | 48.529440 ms, 8,135,690 B, 37 allocs/op | 33.117743 ms, 8,135,816 B, 38 allocs/op | −31.76% time |

Integrated planning run-level p50/p95/p99 in ms were 6.206/11.654/11.857, 5.997/9.093/9.606, 5.871/9.096/9.280 at baseline and 6.996/10.957/11.067, 6.584/9.724/10.162, 5.997/7.996/8.792 at candidate. Short runs are noisy, especially the dense result, whose candidate run means ranged from 32.87 to 64.47 ms. An earlier paired run on the same host measured +0.99% planning and +0.95% dense time. These observations do not establish a stable speedup or a material regression. The previously reported M03 4.850 ms and 19% dense allocation increase remain historical observations.

The opt-in TestOrchestrationStabilityMeasurement used 200 cycles and 300 synthetic records per chain per cycle. One chain published 60,000 records in 312.74 ms, about 191,851/s; three published 180,000 in 1.756 s, about 102,504/s. Publish-batch p50/p95/p99 were 0/2.06/10.14 ms and 0/10.07/11.29 ms. Allocation times were 0/2.00/10.08 ms and 2.07/10.13/20.19 ms respectively. Acquire timings rounded to zero on this host and do not establish queue latency. These are batch observations, not end-to-end route throughput.

One/three-chain runs allocated 199.8/637.0 MB and 4.80/15.01 million objects, with 64/279 GC cycles and 5.99/17.50 ms total pauses. Sampled heap peaks were 2.81/3.56 MB; post-GC heaps 202,960/214,688 bytes; goroutines 3 to 3 in each run. OS sampling of the test process observed a 50.9 MB peak working set and approximately 3 CPU seconds over 2.08 wall seconds, including both subtests. Sampling and Windows timer resolution limit precision.

The component benchmarks exclude full daemon orchestration. The mock publication experiment does not measure representative RPC dispatch throughput, full/incremental economic coverage, cancellation and queue-delay distributions, or all stage latencies on identical end-to-end workloads. No production capacity or performance PASS is inferred. Configuration IO is outside the quote hot path.

## Validation and rollback

Final source 4e85d6965a6ad842d5a80b2f7f7e9d6b939c42ec. From go/, Go 1.26.4 with local toolchain and network package fetching disabled: go build ./... passed (26.69 s), go test -count=1 -timeout 4m ./... passed (105.53 s), go test -race -count=1 -timeout 4m ./... passed (159.93 s), and go vet ./... passed (2.46 s). The process witness is opt-in in the normal suite and passed separately with the single prebuilt executable (78.14 s). Offline forge test --offline --summary passed 42 tests; two fork/integration tests were skipped. Matched benchmark runs used go test -run '^$' -bench 'Benchmark(P09IntegratedPlanning|RouteTopology)$' -benchtime=200ms -count=3 ./internal/runtimev2 ./internal/routes. Git diff --check passed.

Live blockchain RPC requests 0; expenditure USD 0. No signing, broadcasting, deployment or infrastructure changes were authorized or performed by the runtime.

Rollback by stopping only TitanArb, retaining all configuration, stop and transaction journals, and reverting the M05 source commits on the feature branch without rewriting history. Older binaries do not enforce the new stop journal. Keep the affected runtime stopped until the prior version's stop and recovery state have been explicitly reconciled. Never delete or reinterpret unresolved intents.

Next work is the combined offline daemon witness with independently supplied qualified fixture economics and a durable unresolved intent, followed by matched stage/queue/RPC measurements and reporting-currency integration checks. Keep AM04 and M05 blocked until those are demonstrated. P09 production qualification requires separate authorization and canonical deployment, Algebra tick/fee, calibrated economic, fork/receipt and recovery evidence.
