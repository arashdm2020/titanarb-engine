# P11 controlled release

**Offline implementation delivered. AC11 remains BLOCKED.** The owner authorized sequencing P11 ahead of AC09, AC10, AM04 and M05. This decision grants no live release authority. Baseline `3593055faab5277feceec03f7a0026039fb53b82` on `feature/v2-modular-architecture`.

## Scope and implementation

R-13 and Roadmap §7 assign controlled release to P11. AC11 requires separate owner approval, signed policy and caps, the exact reviewed deployment, dry-run preflight, capped live canary, verified receipts and PnL including reverts, demonstrated stop, and independent promotion review. AC10, CP07 and applicable earlier gates must pass before live release.

The new `go/internal/release` package verifies separate domain-separated owner signatures for the policy and time-bounded approval, binding both to the exact build and policy identity. It checks chain, executor, signer, deployment, routing, risk and gas identities, allowed assets, adapters and funding, fee and loss limits, conservative USD profitability, freshness, confirmations, emergency state and required qualification evidence. The policy includes pool liquidity limits and adapter code identities. The independent verifier must authenticate those against the actual route and reviewed deployment manifest.

Read-only preflight makes no reservation. Execution reserves conservative exposure before signing, persists canary, daily, inflight and submission accounting, and rechecks authority at existing lifecycle boundaries. Pending exposure carries across UTC days. Unknown settlement cannot release a reservation. Verified terminal outcomes update loss accounting and signed-value USD PnL, including reverted transactions. A revert cannot report positive PnL, and a negative result must fit the conservative loss bound. Changed receipts, exceeded reservations and loss of required execution evidence latch the stop. Bounded receipt review and a read-only budget snapshot support monitoring. The journal is exclusively locked, checksummed and atomically persisted. Reopening never creates a missing journal.

`go/internal/runtimev2/execution_session.go` requires release authority alongside the existing engine authority and lifecycle. Recovery includes release reservations, rechecks settled receipts and stops both journals. The daemon closes both journals. The default daemon still installs no signer, submitter or enabled release session. The execution algorithms, economic model and market registries are unchanged.

## Trust and limitations

No production verifier, owner keys, signed policy, approval, signer, submitter or deployment manifest is installed. The verifier interface is a trusted integration boundary, not evidence by itself. A future qualified implementation must authenticate every gate and the exact code hashes, canonical ancestry, scope and pool limits, signer and nonce readiness, ordering, receipt finality, emergency state and conservative loss valuations. A terminal no-send proof must establish that sending is impossible. The local journal requires protected host storage and an operational anti-rollback and recovery procedure. Its checksum detects corruption, not malicious modification or restoration of an older file.

Offline fixtures exercise signature and identity rejection, read-only preflight, concurrent reservations, caps, restart and stop persistence, unknown settlement, loss breach, receipt changes, stale evidence, rebroadcast permission and journal corruption. Fixture signatures cover policy messages only. They are synthetic and provide no production qualification. No live canary, actual deployment hash verification, production receipt/PnL sample, independent security review or operational kill/rollback drill was performed.

## Validation

Windows amd64, existing Go 1.26.4 and LLVM MinGW. `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`, `CGO_ENABLED=1`. The tested Go Git subtree is `af73bc01023548acf2fa83030e8aaaaa83fc3a25`. Focused release race tests and runtime fail-closed tests passed. The completed full suite took 257.39 seconds across the four commands. Earlier incomplete attempts were stopped before completion to incorporate safety and PnL checks.

| Command from `go/` | Result | Wall time |
| --- | --- | --- |
| `go build ./...` | PASS | 14.23 s |
| `go test -count=1 -timeout 4m -skip $skip ./...` | PASS | 95.72 s |
| `go test -race -count=1 -timeout 4m -skip $skip ./...` | PASS | 144.76 s |
| `go vet ./...` | PASS | 2.68 s |

`$skip` is the anchored alternation of `TestLifecycleUnknownRestartAndReorg`, `TestLifecycleFreshnessAndRisk`, `TestLifecycleExplicitSameHashRebroadcast`, `TestAuditHAmbiguousSubmissionRetainsNonce`, `TestAuditIInterruptedPendingIsUnknown`, `TestAuditJStopDuringValidation`, `TestAuditReceiptFailureRetainsReservation`, `TestAuditJournalCorruptionRejected`, `TestAuditAmbiguousOutcomesNeverRecycle`, `TestP09OfflineLifecycle`, `TestM05SyntheticRecoveryFixtures`, `TestM05RecoveryDaemonChild`, `TestAnvilRealPoolConditioningWithoutEstimate` and `TestAnvilImpersonatedERC20Funding`. These can exercise transaction signing or fork sends. External fixtures and endpoints were unset. No Solidity source changed, and deployment, signing and fork execution were prohibited. Validation logs are outside Git in the local `titanarb-p11-validation` temporary directory.

The suite also retains existing conditional skips. Public capture and witness tests require supplied local evidence. P06 and Algebra reference tests require independently prepared runtimes or fixtures. Pinned Quoter and Anvil tests require qualified fixtures or endpoints. Python parity requires its reference environment. M05 process portability, stage measurements, orchestration stability and P073 crossover require opt-in configuration. Host metrics may be skipped when unavailable. The RPC benchmark was not run. These qualification workloads and the Solidity and fork suites remain unverified in this assignment.

## Qualification and resources

AC11 BLOCKED. AC09, AC10, AM04 and M05 remain BLOCKED. Q01–Q08, AP11 representative evidence, Algebra, independent Nitro replay, complete witnesses, Brotli and Stylus host support, Ethereum finality, deployment, security, economic calibration and operational recovery requirements remain outstanding. CP07 and applicable preceding control-plane qualification remain outstanding. No acceptance criteria changed. P12 is NOT STARTED and requires separate owner authorization.

Additional blockchain RPC items 0. Cumulative 236 of 294, with 58 remaining. Additional expenditure USD 0. No VPS, Nitro acquisition or build, contract deployment, transaction signing, broadcasting, live swaps, flash loans or production execution occurred.

## Rollback and next task

Revert this commit to remove the offline release integration. Preserve existing journals and evidence; never recreate a budget journal to reset exposure. No production service was enabled. The next eligible work requires owner authorization for the deferred qualification and release evidence. No automatic promotion is permitted.

## Final qualification update

[AC11 remains BLOCKED](../FINAL-QUALIFICATION.md). Receipt verification now
checks the full block transaction commitment. Release controls remain disabled
for production and no live canary or release authorization was obtained.

## BlockReq and Willow qualification update

The [parent proof](../AC09/WILLOW_BLOCKREQ_MANIFEST.json) provides bounded
state evidence only. Release authorization, CP07, qualified deployment and
canary evidence remain outstanding. [AC11 remains BLOCKED](../FINAL-QUALIFICATION.md).
