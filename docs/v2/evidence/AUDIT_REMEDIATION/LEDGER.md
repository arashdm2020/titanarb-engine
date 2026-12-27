# Existing audit remediation ledger

Baseline `f2ed398014ea6c66c7746899a298dc2db0101a66`. Scope is the owner-listed A–L and contract/runtime findings. The supplied work order identifies failure classes but does not include the original A–L reproduction procedures or witness artifacts. The repository technical audit uses A01–A13, and the recorded Claude report uses F1–F14. These are not assumed to be the same finding set. Original A–L closure therefore remains unverified. Do not treat passing regression suites as proof of the original witnesses.

| Finding | Status | Current evidence and remaining verification |
|---|---|---|
| H | FIXED_UNVERIFIED | `execution/lifecycle.go:399,508,612`: unknown sends retain nonce and loss; `TestAuditHAmbiguousSubmissionRetainsNonce` exercises timeout and restart. Original transport witness unavailable. |
| I | FIXED_UNVERIFIED | `lifecycle.go:190–270,450–480`: journal lock, checksums, sync, pending recovery. `TestAuditIInterruptedPendingIsUnknown` simulates interrupted pending state. Power-loss behavior and Windows directory durability not independently established. |
| J | FIXED_UNVERIFIED | `lifecycle.go:485–600`, `runtimev2/engine.go:306`: checks after simulation and before signing/submission. `TestAuditJStopDuringValidation`, `TestLifecycleFreshnessAndRisk`, and runtime same-height replacement test. Real policy authority remains external. |
| K | FIXED_UNVERIFIED | `lifecycle.go:692`, `execution/receipt_verifier.go`: canonical receipt, commitment, event and cost checks; `TestLifecycleUnknownRestartAndReorg` uses a mock verifier. Real receipt RPC and loss valuer need independent qualification. |
| Contract | FIXED_UNVERIFIED | `contracts/FlashArbitrageExecutor.sol:221–350`: callback binding, balance deltas, repayment floor and approval cleanup. Offline executor tests include malicious output and pre-existing balances. Deployment and independent review remain blocked. |
| G | FIXED_UNVERIFIED | `execution/builder.go:Request.Validate`, `market/execution_quote.go:51` reject zero minima. `TestAuditGZeroHopMinimumRejected` checks nil, zero and negative. |
| L | FIXED_UNVERIFIED | `pricing/units.go:41`, `fees/route.go:67` reject future updated timestamps. Existing pricing unit tests cover future timestamps. Original feed witness unavailable. |
| A | FIXED_UNVERIFIED | `pools/pinned_ticks.go:14`, `market/canonical_source.go:130` acquire bounded hash-pinned Uniswap ticks. `TestP05RPCPinnedSourceCanonicalCommitments` covers pinned calls with empty bitmap; nonempty real deployment and Algebra remain unqualified. |
| B | FIXED_UNVERIFIED | `pools/tick_state.go:59,126`: bitmap and interval validation. `TestP05TickCoverageAndConcurrentSnapshotOwnership` exercises local witnesses. Bounded coverage does not imply full domain. |
| C | FIXED_UNVERIFIED | `pools/pinned_ticks.go:14`, `tick_state.go:126`: contiguous word reads and liquidity transitions. Original discontinuity witness and independent chain evidence remain missing. |
| D | FIXED_UNVERIFIED | `market/canonical_state.go:247`: canonical resynchronization quarantines failed recovery and marks discontinuity. `TestP09GapResynchronizationIsExplicit` covers a 199-block gap. |
| E | FIXED_UNVERIFIED | `canonical_state.go:211`, `incremental_discovery.go:469`: generation-aware acknowledgment after indexed work drains. `TestP05CoalescedHeadsBackfillAndGenerationAck` and incremental supersession tests cover mutations. |
| F | FIXED_UNVERIFIED | `incremental_discovery.go:469,607`: pending and incomplete enumeration remain explicit. `TestP073SeededFullIncrementalParity`, `TestIncrementalDiscoveryExplorationAndCapacity` cover bounded synthetic parity. Representative qualified-state evidence remains unavailable. |
| Runtime | BLOCKED | `runtimev2/engine.go:Run` is a headless injected library; `cmd/titanarb` remains legacy observation. The legacy send path is disabled. Production publication, qualification authority, receipt valuation and signer isolation need separately reviewed wiring. No activation authorized. |

Paths in the table are relative to `go/internal` unless stated otherwise. AC09 remains BLOCKED. No live RPC, expenditure or deployment. Obtain the original A–L witness package before claiming closure. Preserve the existing gates and no-send boundary.

## Validation

From `go/`, Go 1.26.4 with local toolchain and network-disabled module resolution
(`GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off`, CGO enabled with cached MinGW):

- `go test -count=1 ./internal/execution` passed, including new H/I/J/G regressions.
- `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, `go vet ./...` passed.
- Cached Forge 1.7.1: `forge test --offline --no-match-path test/ArbitrumFork.t.sol --summary` passed 42, failed 0, skipped 1 (IntegrationTest setup). Fork suite excluded. No live RPC.
- Original witness replay remains blocked pending the original A–L artifacts. The synthetic and existing tests establish only the scopes described above.
