# P09 final integration and qualification

Baseline `a2f0e58fa8e1a7d725019a177797e1d85b412c87`, branch `feature/v2-p03-replay`. The commit containing this report is the integration revision. AC09 remains **BLOCKED**.

## Integration

The default daemon path now connects the canonical RPC state source, head observations, bounded factory topology discovery, immutable route publication, local discovery and sizing and V2 planning. Observation remains independent of the ingestion worker. An observed-head guard prevents a worker from consuming a newer head with an older universe. The worker coalesces wakeups, uses bounded deadlines and exits on cancellation. Factory discovery uses numeric-height topology hints with canonical checks before and after; state used for evaluation is subsequently hash-pinned. Numeric hints do not qualify deployment identity. Topology changes replace the graph; unchanged topology is reused.

Legacy observation is available only through `TITANARB_LEGACY_OBSERVATION=true`. Neither daemon path constructs the legacy execution pipeline, even when legacy execution or broadcast flags are set. Read-only configuration no longer requires a private key. The V2 session bridge uses the existing durable lifecycle, exact simulation, signer, submitter and receipt interfaces; the daemon never calls its execution method. An optional qualified recovery service can reconcile bounded batches without signing or sending, retains unresolved reservations and closes its journal on shutdown. The default installation has no session, signer, submission authority or qualified economic source. The existing lifecycle supplies durable risk limits and stop semantics when a qualified session is installed. No environment flag enables V2 execution.

The integration accepts qualified economic and evidence services through an explicit boundary. The default service returns unknown economics and denies sizing and execution qualification. Consequently this host-independent code does not establish a production-qualified planning or execution path. Production policy, price, funding, calibrated cost and deployment authorities, operator stop wiring and a reviewed recovery service remain required. A frame cannot be inferred from addresses or from a successful local quote.

## Deployment and fork evidence

The daemon checks the configured chain and validates nonzero deployment addresses and distinct executor/adapter identities. The configured Aave, Uniswap and Camelot addresses are checked for syntax. Existing P06.3-Q evidence corroborates protocol addresses against official source lists. Neither check proves deployed runtime identity, associations or current configuration. The pre-existing startup RPC chain check remains in place and was not exercised against a live endpoint here.

Local Foundry build artifacts, Solidity 0.8.19 with the repository's optimizer and via-IR settings, gave these SHA-256 digests of the **runtime templates**, including metadata and unfilled immutable locations. They are not deployed code hashes.

| Template | Bytes | SHA-256 |
|---|---:|---|
| FlashArbitrageExecutor | 8115 | 8188b30a7307aef42cb90b6a09e2df356095658f3dee370ad098b5c967205ef0 |
| UniswapV3Adapter | 1703 | a0322b864123fb603b66bd2ef84ef6ad3d1e39ea3758f1ed5950c777accc3e2f |
| CamelotV3Adapter | 1504 | 5a56fc1ca63959bce8b7333120417a54002ab7c34d622db3e3821c2cf9659ae5 |

Offline executor tests cover callback binding, balance deltas, repayment, profit, minimum output, allowances and emergency stop. Pinned fork, deployed Quoter parity, actual bytecode with immutable substitution, Aave/DEX associations, fee calibration and independent security review remain unverified. No live RPC or paid operation was authorized or performed.

## Validation

Windows amd64, local Go 1.26.4 and LLVM MinGW, `GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off CGO_ENABLED=1`. From `go/`, `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, and `go vet ./...` passed. The earlier full JSON test run counted 504 passes and 14 skips including subtests. Focused new tests exercise observed-head supersession, topology reuse, missing authority, disabled sessions and receipt recovery with existing mock authorities. A first build caught unused imports; corrected before final validation.

Forge 1.7.1 `forge test --offline --summary` passed 42, failed 0, skipped 2. `ArbitrumForkTest` and `IntegrationTest` skipped with their RPC variables unset. The pinned Quoter witness and Go fork tests were also excluded by missing local prerequisites. No deployed or pinned fork parity was established. `git diff --check` passed.

## Remaining qualification

Obtain approved canonical deployment and state witnesses, pinned fork and Quoter comparisons, verified Aave funding and price sources, calibrated gas/L1 fee and receipt loss valuation, independent contract/adapter review, and explicit production risk and ordering policy. Exercise real crash durability, receipt/reorg reconciliation and signer isolation in a separately authorized environment. The default daemon cannot recover an existing signer journal without qualified recovery configuration; do not activate execution. Preserve AC00–AC08 and AC09 as blocked pending their own evidence. P10 remains unstarted.

Rollback by reverting the integration commit without rewriting history. Preserve and independently reconcile any execution journal and unresolved nonce reservations before changing runtime or policy. Live RPC requests 0; expenditure USD 0; no signing, deployment or broadcast.

**Subsequent AC09 qualification preparation:** [Q01-Q08 checkpoint](../AC09/REPORT.md) inventories the remaining independent deployment, economic, recovery and operational evidence. No live qualification was performed; AC09 remains BLOCKED. Historical results above are unchanged.
