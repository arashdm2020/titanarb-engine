# P10 offline shadow and fork validation

**Implementation delivered within the authorized offline scope. AC10 remains BLOCKED.** The owner authorized sequencing P10 ahead of AC09 qualification. AC09, AM04 and M05 remain BLOCKED. P11 and the control panel remain NOT STARTED. The baseline is `2818273804e674bbdd4cd9dfe927ab6bb5c92c54` on `feature/v2-modular-architecture`.

## Implementation and evidence

The V2 daemon now publishes a read-only cycle summary with its existing observation logs. The default has no independent reference or execution authority. No signer, submitter, deployment or network client was added to the shadow package.

`go/internal/shadow` runs bounded planning against a dedicated V2 engine and accepts independently supplied `replay.ReferenceResult` evidence. The caller must establish the reference's provenance, route-to-asset mapping and coverage. Comparisons bind chain, block, policy, risk and gas versions, and a digest of the complete economic input frame. Route matches, missing and extra decisions, size and expected-net differences, and unknowns are reported separately. An incomplete reference, unfinished discovery, trace loss or observed screening RPC prevents a complete comparison. The reference domain is the only basis for classifying extra routes. No result grants execution authority.

Pinned regression comparisons accept a separately captured revision and same-frame decisions. They reject duplicate identities and mismatched scope. Stage samples report counts and nearest-rank p50/p95/p99, with bounded sample retention and explicit loss accounting. Continuity tracking records duplicate heads, gaps, reorgs, incomplete observations and drift. Cost and gas error helpers require matched canonical, confirmed settlement evidence and check receipt identity and native cost. All inputs are supplied locally. The helpers do not authenticate an untrusted source on the caller's behalf.

Focused tests cover matched, changed, missing, incomplete, duplicate, cancelled and wrong-frame results; trace/RPC loss; head replacement and time gaps; matched versus orphaned receipt costs and gas; and a persisted stop across a local journal restart with unavailable execution services. A real V2 engine is exercised with a local incomplete state source to verify fail-closed behavior. Synthetic reference and receipt fixtures test the comparison code only. Existing V2 funding, unqualified planning and same-height replacement tests were also exercised without signing.

## Qualification and restrictions

No representative seven-day shadow interval, independently qualified reference and pinned V2 capture, deployed fork parity, independent receipt sample, security sign-off or complete operational drill evidence was obtained in this assignment. The new comparison and continuity helpers cannot establish these facts themselves. The default daemon reports counters only. Observed timings are offline measurements and carry no production performance claim. The previous pinned-fork evidence remains limited to its original scope. No new fork was connected.

AC10 requires the existing prior gates and the approved AC03 evidence route. AC09 Q01–Q08, AM04, M05, AP-11 representative coverage, Algebra, deployment, security, economic calibration and operational obligations remain unchanged. Brotli Host, Stylus Host, independent L1 finality, complete witness acquisition and independent Nitro replay were suspended. No production authorization was granted.

The scoped code review confirmed the new observation path returns no executable plan, does not install a signer or submitter, and fails closed on identity and coverage mismatches. The planner and reference inputs are trusted local integration boundaries. Their provenance and any injected I/O must be independently qualified before use. The offline helpers do not replace independent security review.

Additional blockchain RPC items 0. Cumulative use 236 of 294, with 58 remaining. Additional expenditure USD 0. No deployment, transaction signing, broadcasting, production execution, VPS or Nitro acquisition/build took place.

## Validation

Windows amd64, Go 1.26.4 and existing LLVM MinGW. `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`, `CGO_ENABLED=1`. The baseline is the SHA above plus the scoped changes in this commit. Production source was unchanged after the full run. A final stop/restart test was added afterward and passed the focused race and vet runs.

| Command from `go/` | Result | Wall time |
| --- | --- | --- |
| `go build ./...` | PASS | 18.53 s |
| `go test -count=1 -timeout 4m -skip $skip ./...` | PASS | 112.32 s |
| `go test -race -count=1 -timeout 4m -skip $skip ./...` | PASS | 181.95 s |
| `go vet ./...` | PASS | 14.04 s |
| `go test -race -count=1 ./internal/shadow` | PASS after final stop/restart test | |
| `go vet ./internal/shadow` | PASS after final stop/restart test | |

`$skip` is the anchored alternation of `TestLifecycleUnknownRestartAndReorg`, `TestLifecycleFreshnessAndRisk`, `TestLifecycleExplicitSameHashRebroadcast`, `TestAuditHAmbiguousSubmissionRetainsNonce`, `TestAuditIInterruptedPendingIsUnknown`, `TestAuditJStopDuringValidation`, `TestAuditReceiptFailureRetainsReservation`, `TestAuditJournalCorruptionRejected`, `TestAuditAmbiguousOutcomesNeverRecycle`, `TestP09OfflineLifecycle`, `TestM05SyntheticRecoveryFixtures`, `TestM05RecoveryDaemonChild`, `TestAnvilRealPoolConditioningWithoutEstimate` and `TestAnvilImpersonatedERC20Funding`. These tests can exercise signing or fork sends. Opt-in external fixtures and endpoints were unset. No Solidity source changed, and no contract deployment or fork execution was performed. Validation logs remain outside Git in the local `titanarb-p10-validation` temporary directory.

## Rollback and next work

Revert this commit to remove the offline comparison and logging changes. Existing evidence and qualification history remain intact. Disable observation of the new summary by reverting the daemon change if needed. The next eligible qualification work requires separate owner authorization for the outstanding evidence and operational scope. P11 remains unapproved.

## Final qualification update

[AC10 remains BLOCKED](../FINAL-QUALIFICATION.md). The existing AC03 equivalent
route is documented in [ADR-010](../../../adr/ADR-010-conditional-ac03-equivalent-evidence.md)
for owner approval. No representative seven-day shadow, independent reference
qualification or operational recovery approval was established.

## BlockReq and Willow qualification update

The [signed anchor and parent proof](../AC09/WILLOW_BLOCKREQ_MANIFEST.json)
strengthen the pinned input for the existing comparison path. They do not
establish independent L1 finality, transaction-index pre-state or representative
shadow and fork parity. [AC10 remains BLOCKED](../FINAL-QUALIFICATION.md).
