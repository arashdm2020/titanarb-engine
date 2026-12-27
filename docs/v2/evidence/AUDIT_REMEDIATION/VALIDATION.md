# Audit remediation final validation

See [LEDGER](LEDGER.md) for per-finding status and witness provenance. Baseline 87822653461a162bc98a6998911032e18dc67e1c; historical comparison 91944040b6e8f33d6f7442652f074b62a3cf032e. Final commit is the revision containing this report.

## Witness results

The witness manifest embeds the original bytes as base64 with SHA-256; the adjacent readable copies normalize line endings and trailing blank lines. Reconstruct the original bytes from the manifest for exact replay.

Recovered eight original overlay files from the specified temporary audit directory. Original tests assert vulnerable behavior and pass at the historical baseline. Before the new fixes, the P09 checkpoint still accepted zero-hop sizing, unresolved discovery as complete, a stale post-simulation legacy candidate, future oracle data and unsafe legacy nonce reuse. After the fixes those original assertions fail for the intended reasons. The budget witness now reports selected=0, evaluated=0, skipped=1, dirty_after=1. The original source and stale-witness assertions also fail against the P09 implementation because the old conditions no longer hold. The gap witness still observes explicit Advance failure beyond the limit; the separately tested resynchronization is the recovery path.

Reconstructed tests cover tick word boundaries and bounded acquisition, 127–130 block gaps, generation-aware acknowledgment, unknown discovery, dust, ambiguous submission, journal corruption, receipt error retention and timestamp boundaries. Historical equivalents for I and K were unavailable. Real process termination, power loss, deployed receipt verification and independent contract review remain outstanding.

## Validation

Windows amd64, Go 1.26.4, local LLVM MinGW, GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off CGO_ENABLED=1.

- `go build ./...` exit 0.
- `go test -json -count=1 ./...` exit 0. JSON counted 500 passing, 0 failing, 14 skipped tests including subtests in the final run.
- `go test -race -count=1 ./...` exit 0.
- `go vet ./...` exit 0.
- Forge 1.7.1, Solidity 0.8.19, `forge test --offline --summary` exit 0 with 42 passed, 0 failed, 2 skipped.
- `ArbitrumForkTest.setUp()` skipped because ARBITRUM_RPC_URL was unset. `IntegrationTest.setUp()` skipped because POLYGON_RPC_URL was unset. Both exercise deployed fork mechanics, which remain unqualified. They require authorized pinned fork evidence; no live RPC was issued.
- `git diff --check` and staged diff check passed.

## Outcome

A–L: 10 CLOSED within the documented offline scope, 0 OPEN, 2 FIXED_UNVERIFIED, 0 BLOCKED. Contract FIXED_UNVERIFIED. Production daemon integration BLOCKED. AC09 BLOCKED. P10 not started. Live RPC 0. Additional expenditure USD 0.

Rollback by reverting the remediation commit without rewriting history. Preserve any execution journal and unresolved nonce reservations. Do not enable execution to recover a test failure.
