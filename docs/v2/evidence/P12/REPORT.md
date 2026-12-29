# P12 conditional expansion and V2 status

**V2 Implementation Roadmap: COMPLETE — OFFLINE**

**V2 Production Qualification: BLOCKED**

Baseline `d1f2bd6561fcde3ffca25b11c1d5e5cba7063224` on
`feature/v2-modular-architecture`. The owner authorized offline P12 implementation
and consolidated reporting. This does not authorize expansion, production use,
or acceptance of any deferred gate.

## R-14 implementation

Release A is retained. No specific provider, venue or funding change has
qualified measured evidence and separate policy approval. The existing
registry, adapter, economic, execution and rollback boundaries remain intact.
No new protocol, infrastructure or funding mechanism was activated.

`go/internal/expansion` compares exactly one proposed component addition or
replacement against A on the same chain, build and policy. It matches block
and workload identities, rejects duplicate or incomplete samples, calculates
nearest-rank p95 intervals and conservatively estimates monthly fixed and
variable costs in integer USD micros. It uses supplied policy limits and
preserves uncertainty. The local evidence checks bind replay, affected-gate
and rollback references to the comparison. Venue and funding changes also
require differential, security, fork and allowlist evidence references.

`go/cmd/titanarb-expansion` reads local files only. It checks content hashes
and evidence scope and emits an advisory report. A candidate for review still
requires independent owner approval and the existing acceptance process.
The tool cannot authenticate a reviewer's assertions, change configuration,
or access a signer or sender. Synthetic tests validate arithmetic, scope,
single-change enforcement, incomplete evidence and local artifact integrity.
See [ADR-009](../../../adr/ADR-009-conditional-expansion.md) for the cost and
latency decision, limitations, procedure and rollback.

No measured production benefit or marginal cost can be established from the
retained synthetic M05 timings. Actual costs and benefits remain unknown.
No live comparison or external qualification was initiated. A future change
must preserve unresolved exposure, use existing scoped invalidation and
rollback, rerun affected gates and obtain separate policy approval.

## Consolidated implementation and acceptance

The implementation column records the authorized offline scope. Acceptance
uses the original gate definitions. An offline pass applies only to its
recorded fixture scope. The limitations and remaining work in the gate tables
also apply to the corresponding implementation rows.

### Roadmap milestones

| Item | Implementation | Acceptance | Evidence and remaining work |
|---|---|---|---|
| P00 | Complete inventory | AC00 BLOCKED | [Baseline](../P00/BASELINE.md) · effective deployment/config identity remains unverified. |
| P01 | Complete offline economics | AC01 BLOCKED | [P01](../P01/REPORT.md) · calibrated costs and pinned execution receipts missing. |
| P02 | Complete offline attribution | AC02 BLOCKED | [P02](../P02/REPORT.md) · representative head-to-decision accounting remains missing. |
| P03 | Replay foundation complete, acquisition provisional | AC03 BLOCKED | [P03-A](../P03-A/REPORT.md), [B2.2](../P03-B2.2/REPORT.md), [R1](../P03-R1/REPORT.md) · complete causal reference and owner decision missing. |
| P04 | Complete offline RPC controls | AC04 BLOCKED | [P04](../P04/REPORT.md) · intended provider quotas and load unverified. |
| P05 | Complete offline state handling | AC05 BLOCKED | [P05](../P05/REPORT.md) · continuous canonical reconciliation missing. |
| P06 | Complete bounded local math | AC06 BLOCKED | [P06](../P06/REPORT.md), [P06.3](../P06.3/REPORT.md) · deployed Quoter, complete ticks and Algebra parity missing. |
| P07 | Complete bounded discovery | AC07 BLOCKED | [P07.3](../P07.3/REPORT.md) · representative full/incremental parity missing. |
| P08 | Complete bounded sizing | AC08 BLOCKED | [P08](../P08/REPORT.md) · representative recall and qualified state missing. |
| P09 | Offline execution integration complete | AC09 BLOCKED | [P09](../P09-FINAL/REPORT.md), [AC09](../AC09/REPORT.md) · independent execution and security evidence missing. |
| P10 | Offline shadow implementation complete | AC10 BLOCKED | [P10](../P10/REPORT.md) · representative continuous shadow and independent comparison missing. |
| P11 | Offline release controls complete | AC11 BLOCKED | [P11](../P11/REPORT.md) · separate live authority, qualified canary and review missing. |
| P12 | Offline conditional review complete | AC12 BLOCKED | [ADR-009](../../../adr/ADR-009-conditional-expansion.md) · A retained, measured case and separate approval missing. |

### Original acceptance gates

| Gate | Implementation / offline validation | Acceptance | Evidence and outstanding qualification |
|---|---|---|---|
| AC00 | Baseline inventory recorded | BLOCKED | [P00](../P00/BASELINE.md) · redacted effective deployment and policy identity. |
| AC01 | Typed arithmetic and rounding tested | BLOCKED | [P01](../P01/REPORT.md) · pinned calldata/receipt cost calibration. |
| AC02 | Bounded trace attribution tested | BLOCKED | [P02](../P02/REPORT.md) · representative timing, head/state lag and residuals. |
| AC03 | Causal replay foundation and provisional captures | BLOCKED | [P03-B2.2](../P03-B2.2/REPORT.md), [R1](../P03-R1/REPORT.md) · complete days, independent pre-state, reference and owner GO/NO-GO or approved equivalent route. |
| AC04 | Local RPC fault controls tested | BLOCKED | [P04](../P04/REPORT.md) · intended provider load, independence and quotas. |
| AC05 | Snapshot/reorg fixtures tested | BLOCKED | [P05](../P05/REPORT.md) · seven-day reconciliation and pinned state. |
| AC06 | Local integer quote checks | BLOCKED | [P06](../P06/REPORT.md) · full deployed differential and Algebra witnesses. |
| AC07 | Bounded full/incremental comparisons | BLOCKED | [P07.3](../P07.3/REPORT.md) · qualified workload and policy parity. |
| AC08 | Bounded sizing comparisons | BLOCKED | [P08](../P08/REPORT.md) · representative recall and feasible reference coverage. |
| AC09 | Offline execution hardening | BLOCKED | [AC09](../AC09/REPORT.md) · Nitro replay, witnesses, finality, deployment, independent security and operational qualification. |
| AC10 | Signer-free comparison and observation | BLOCKED | [P10](../P10/REPORT.md) · prior gates, representative shadow, fork parity and drills. |
| AC11 | Signed policy and durable canary controls | BLOCKED | [P11](../P11/REPORT.md) · AC10, CP07, separate approval, deployed hashes, canary and verified receipts. |
| AC12 | Offline comparison and evidence review | BLOCKED | [ADR-009](../../../adr/ADR-009-conditional-expansion.md) · AC11, measured marginal case, applicable review and owner approval. |

### Market independence milestones and gates

| Item | Implementation | Acceptance | Evidence and outstanding qualification |
|---|---|---|---|
| M01 | Scoped chain/runtime configuration complete | AM01 PASS offline | [M01](../M01/REPORT.md) · real provider independence remains unverified. |
| M02 | Asset, deployment and pool registries complete | AM02 PASS offline | [M02](../M02/REPORT.md) · deployed Algebra tick/fee witnesses missing. |
| M03 | Route/funding separation complete | AM03 PASS offline | [M03](../M03/REPORT.md) · new funding mechanics require independent contract qualification. |
| M04 | Isolated orchestration and economics complete offline | AM04 BLOCKED | [M04](../M04/REPORT.md) · combined representative portability and AP-11/AP-12 proof. |
| M05 | C01/C03 offline witnesses complete, C02 synthetic measurements complete | BLOCKED | [M05](../M05/REPORT.md) · representative qualified-market comparison remains missing. |
| AM01 | Same-binary chain and RPC isolation fixtures | PASS offline | [M01](../M01/REPORT.md) · no production provider qualification. |
| AM02 | Registry and synthetic deployment fixtures | PASS offline | [M02](../M02/REPORT.md) · deployment and Algebra qualification outstanding. |
| AM03 | Bounded route and funding capability fixtures | PASS offline | [M03](../M03/REPORT.md) · independent funding security and deployed parity outstanding. |
| AM04 | Offline orchestration and partial portability proof | BLOCKED | [M04](../M04/REPORT.md), [M05](../M05/REPORT.md) · representative AP-11 and complete AP-12 evidence missing. |

### Existing AC09 Q01–Q08 requirements

| Item | Offline implementation / evidence | Acceptance | Remaining qualification |
|---|---|---|---|
| Q01 | Inventory complete | COMPLETE inventory | [AC09](../AC09/REPORT.md) · satisfy the inventoried gates. |
| Q02 | Six local replay samples and boundary witnesses | BLOCKED | [AC09](../AC09/REPORT.md) · representative matched replay and transaction-index state. |
| Q03 | Bounded code, receipt and quote checks | BLOCKED | [AC09](../AC09/REPORT.md) · independent roots, deployed code, pinned Quoter and Algebra transitions. |
| Q04 | Offline executor/funding tests and retained observations | BLOCKED | [AC09](../AC09/REPORT.md) · deployed identity, pinned adversarial fork and independent security review. |
| Q05 | Arithmetic and historical cost observations | BLOCKED | [AC09](../AC09/REPORT.md) · fresh valuations and exact candidate cost calibration. |
| Q06 | M05 synthetic recovery and lifecycle checks | BLOCKED | [AC09](../AC09/REPORT.md) · independent receipts, exposure records and host durability. |
| Q07 | Resource observations and conditional plan | PREPARED / BLOCKED | [AC09](../AC09/REPORT.md) · production capacity, account limits, backup and restore. |
| Q08 | No-send shadow boundary and offline preparation | PREPARED / BLOCKED | [AC09](../AC09/REPORT.md) · separately authorized representative shadow and qualified evidence. |

## Qualification and operating status

Offline implementation and local validation are complete within the approved
scope. Independent qualification and operational readiness remain blocked.
AC09–AC11, AM04 and M05 remain blocked, along with the earlier acceptance
dependencies and AC12. Q01–Q08 and all other acceptance criteria are unchanged.
No independent Nitro replay, host implementation, witness acquisition,
finality verification, representative performance work or security review
was resumed. Production execution remains disabled. No subsequent phase is
defined or authorized.

## Validation and resources

Windows amd64, existing Go 1.26.4 and LLVM MinGW. The environment used
`GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off CGO_ENABLED=1`. External
TitanArb environment settings were unset. The tested Go Git subtree is
`f2ea35650005f0b6f1ec280a221a9cb88abd9c3a`. Focused race tests for the comparator
and CLI passed. The first focused run failed in
`TestCompareConservativeBounds`, `TestRetainAAndCostBenefit` and
`TestVenueRequiresSpecificEvidence` because fixture hashes were 16 bytes
instead of 32. The fixture was corrected and the tests passed.

| Command from `go/` | Result | Wall time |
|---|---|---|
| `go build ./...` | PASS | 16.29 s |
| `go test -json -count=1 -timeout 4m -skip $skip ./...` | PASS | 91.16 s |
| `go test -race -json -count=1 -timeout 4m -skip $skip ./...` | PASS | 158.55 s |
| `go vet ./...` | PASS | 2.34 s |

Each test run recorded 551 passing test/subtest results, 18 skipped tests and
zero failures. Full JSON logs remain outside Git in the local
`titanarb-p12-validation` temporary directory. The explicit `$skip` list
excludes tests that can exercise transaction signing or fork sends
under the current restrictions.

| Excluded tests | Reason |
|---|---|
| `TestLifecycleUnknownRestartAndReorg`, `TestLifecycleFreshnessAndRisk`, `TestLifecycleExplicitSameHashRebroadcast` | Transaction signing fixture prohibited. |
| `TestAuditHAmbiguousSubmissionRetainsNonce`, `TestAuditIInterruptedPendingIsUnknown`, `TestAuditJStopDuringValidation`, `TestAuditReceiptFailureRetainsReservation`, `TestAuditJournalCorruptionRejected`, `TestAuditAmbiguousOutcomesNeverRecycle` | Transaction signing fixture prohibited. |
| `TestP09OfflineLifecycle`, `TestM05SyntheticRecoveryFixtures`, `TestM05RecoveryDaemonChild` | Prior lifecycle/recovery fixtures excluded to avoid signing or fork execution. |
| `TestAnvilRealPoolConditioningWithoutEstimate`, `TestAnvilImpersonatedERC20Funding` | Fork execution and sends prohibited. |

| Conditional skips in both runs | Reason |
|---|---|
| `TestDaemonSameBinaryPortability`, `TestM05StageMeasurements`, `TestP073Crossover`, `TestOrchestrationStabilityMeasurement` | Opt-in portability/performance workloads not repeated. |
| `TestAlgebraIndependentPinnedRuntime`, `TestAlgebraV19ObservationReference`, `TestAlgebraV19ObservationIndexWrapReference`, `TestAlgebraV19SolidityReference`, `TestAlgebraV19PoolReference` | Independent Algebra runtime fixtures not supplied. |
| `TestV3SolidityReference`, `TestLocalV3PoolReference`, `TestBoundedV3PoolReferences` | Compiled upstream reference fixtures not supplied. |
| `TestAC09PublicAlgebraRuntimeCapture`, `TestAC09PublicQuoteCapture`, `TestAC09PublicBlockCapture`, `TestCapturedParentWitness` | Qualified capture/witness files not supplied. |
| `TestPinnedDeployedQuoterWitness` | Qualified pinned Quoter fixture not supplied. |
| `TestPythonCalldataParity` | Python reference environment unavailable. |

Solidity and fork suites were not rerun because no contract changed and
external qualification and deployment are deferred. The RPC benchmark was
not run. No representative workload, live provider, new venue or funding
qualification was performed.

Additional blockchain RPC items 0. Cumulative 236/294, with 58 remaining.
Additional expenditure USD 0. No new dependencies, infrastructure, deployment,
transaction signing, broadcasting, live swaps, flash loans or production
execution. Existing evidence and journals were preserved.

## Rollback and next work

Revert the P12 implementation commit to remove the local comparator and CLI.
No runtime configuration was changed. Preserve existing journals, qualification
records and stops. Any future qualification must remain under its original
requirements and receive the necessary owner authorization.

## Final qualification update

[Consolidated final qualification](../FINAL-QUALIFICATION.md) preserves the
original matrix and outstanding gates. Release A remains in place. AC12 remains
BLOCKED pending a measured applicable decision and its existing approvals.

## BlockReq and Willow qualification update

The [consolidated report](../FINAL-QUALIFICATION.md) incorporates the signed
anchor and parent proof. No measured expansion case is established. Release A
is retained and AC12 remains BLOCKED.
